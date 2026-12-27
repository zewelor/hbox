package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const (
	label = "managed-by=hbox"
	// SSH and Herdr run these saved commands outside hbox's environment.
	proxyEnv = "env -u OPENSHELL_GATEWAY -u OPENSHELL_GATEWAY_ENDPOINT -u OPENSHELL_GATEWAY_INSECURE "
)

func command(tool string, args ...string) *exec.Cmd {
	return commandContext(context.Background(), tool, args...)
}

func commandContext(ctx context.Context, tool string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, tool, args...)
	// Git packs the original objects, regardless of local replacement refs.
	if tool == "git" {
		cmd.Env = append(os.Environ(), "GIT_NO_REPLACE_OBJECTS=1")
	}
	if ctx.Done() != nil {
		// Stop timed probes immediately. Give interrupted transfers time to clean up.
		if _, timed := ctx.Deadline(); !timed {
			cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		}
		cmd.WaitDelay = 2 * time.Second
	}
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	return cmd
}

type gateway string

// Herdr saves a shell command, so only accept names safe as a single argument.
var gatewayName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func activeGateway() (gateway, error) {
	var profiles []struct {
		Name, Endpoint, Auth string
		Active               bool
	}
	if err := data(command("openshell", "gateway", "list", "-o", "json"), &profiles); err != nil {
		return "", err
	}
	if len(profiles) != 1 {
		return "", fmt.Errorf("expected exactly one registered OpenShell gateway, found %d. Check openshell gateway list", len(profiles))
	}
	p := profiles[0]
	if !p.Active {
		return "", errors.New("no active OpenShell gateway. Run openshell gateway select NAME")
	}
	if !gatewayName.MatchString(p.Name) {
		return "", fmt.Errorf("invalid OpenShell gateway name %q", p.Name)
	}
	endpoint, err := url.Parse(p.Endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || p.Auth != "mtls" {
		return "", errors.New("OpenShell gateway must use HTTPS with mutual TLS (mTLS)")
	}
	return gateway(p.Name), nil
}

func (gw gateway) sandbox(ctx context.Context, action string, args ...string) *exec.Cmd {
	base := []string{"sandbox", action, "-g", string(gw), "--workspace", "default"}
	return commandContext(ctx, "openshell", append(base, args...)...)
}

func (gw gateway) remote(ctx context.Context, name string, args ...string) *exec.Cmd {
	return gw.sandbox(ctx, "exec", append([]string{"-n", name, "--no-tty", "--no-login-shell", "--"}, args...)...)
}

// Delay the connection hint until the caller has ruled out Ctrl+C.
type gatewayError struct{ error }

func (e gatewayError) Unwrap() error { return e.error }

func execute(cmd *exec.Cmd) error {
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	code := exit.ExitCode()
	if code < 0 {
		code = -int(exit.Sys().(syscall.WaitStatus).Signal())
	}
	err = fmt.Errorf("%s %s failed (%d). %w", cmd.Args[0], cmd.Args[1], code, exit)
	if cmd.Args[0] == "openshell" && cmd.Args[1] == "sandbox" && cmd.Args[2] != "exec" {
		return gatewayError{err}
	}
	return err
}

func output(cmd *exec.Cmd) (string, error) {
	var buf bytes.Buffer
	cmd.Stdout = &buf
	err := execute(cmd)
	return strings.TrimSpace(buf.String()), err
}

func data(cmd *exec.Cmd, dst any) error {
	raw, err := output(cmd)
	if err != nil {
		var payload struct{ Error struct{ Message string } }
		if cmd.Args[0] == "sheprd" && json.Unmarshal([]byte(raw), &payload) == nil && payload.Error.Message != "" {
			return errors.New(payload.Error.Message)
		}
		return err
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return fmt.Errorf("%s %s: %w", cmd.Args[0], cmd.Args[1], err)
	}
	return nil
}

type sandboxInfo struct {
	ID, Phase  string
	Labels     map[string]string
	ExitCode   *int32 `json:"exit_code"`
	Conditions []sandboxCondition
}

type sandboxCondition struct {
	Type, Status, Reason, Message string
}

func (gw gateway) managed(ctx context.Context, name string) (sandboxInfo, error) {
	var box sandboxInfo
	if err := data(gw.sandbox(ctx, "get", name, "-o", "json"), &box); err != nil {
		return box, err
	}
	if box.Labels["managed-by"] != "hbox" {
		return box, fmt.Errorf("%s is not managed by hbox", name)
	}
	return box, nil
}
