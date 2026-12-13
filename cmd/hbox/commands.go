package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	label = "managed-by=hbox"
	// SSH and Herdr run these saved commands outside hbox's environment.
	pilotEnv = "env -u OPENSHELL_GATEWAY_ENDPOINT "
)

func command(tool string, args ...string) *exec.Cmd {
	return commandContext(context.Background(), tool, args...)
}

func commandContext(ctx context.Context, tool string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, tool, args...)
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

func sandbox(ctx context.Context, action string, args ...string) *exec.Cmd {
	return commandContext(ctx, "openshell", append([]string{"sandbox", action, "-g", "pilot", "--workspace", "default"}, args...)...)
}

func remote(ctx context.Context, name string, args ...string) *exec.Cmd {
	return sandbox(ctx, "exec", append([]string{"-n", name, "--no-tty", "--no-login-shell", "--"}, args...)...)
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
	if cmd.Args[0] == "openshell" && cmd.Args[2] != "exec" {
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
	ID, Phase string
	Labels    map[string]string
}

func managed(ctx context.Context, name string) (sandboxInfo, error) {
	var box sandboxInfo
	if err := data(sandbox(ctx, "get", name, "-o", "json"), &box); err != nil {
		return box, err
	}
	if box.Labels["managed-by"] != "hbox" {
		return box, fmt.Errorf("%s is not managed by hbox", name)
	}
	return box, nil
}
