package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"regexp"
	"syscall"
)

// Adapted from the ai-openshell/openshell v0.1.12 helper. See prepare-auth.sh.LICENSE.
//
//go:embed prepare-auth.sh
var prepareAuth string

// hc ls reports a string or null. herdr-core get has a separate, structured status.
type listedTerminal struct {
	Name, Status, State, Address string
	ExitCode                     *int `json:"exit_code"`
}

func (gw gateway) terminals(ctx context.Context, name string, flags ...string) (map[string]listedTerminal, error) {
	var list struct{ Terminals []listedTerminal }
	// An implicit start by hc ls loses OpenShell's environment. An already
	// running server keeps its environment and terminals.
	cmd := gw.remote(ctx, name, "sh", "-c",
		`hc server start >/dev/null && exec "$@"`, "hbox", "hc", "ls", "--json")
	cmd.Args = append(cmd.Args, flags...)
	if err := data(cmd, &list); err != nil {
		return nil, err
	}
	if list.Terminals == nil {
		return nil, errors.New("missing Herdr terminal list")
	}
	named := make(map[string]listedTerminal)
	for _, term := range list.Terminals {
		// Names are unique only among live terminals.
		// Keep unnamed terminals too. A new task needs an empty history.
		if previous, ok := named[term.Name]; ok && term.State == "finished" {
			if previous.State == "live" {
				continue
			}
			if term.Name == "codex" {
				// A reused name does not identify a unique past task.
				term = listedTerminal{Name: "codex", State: "ambiguous"}
			}
		}
		named[term.Name] = term
	}
	return named, nil
}

func (gw gateway) connect(name, id string, flags ...string) (map[string]listedTerminal, error) {
	// Machine registration can itself start the remote core. Start it with
	// OpenShell's environment first, then recheck the sandbox after setup.
	terms, err := gw.terminals(context.Background(), name, flags...)
	if err != nil {
		return nil, err
	}
	if err := gw.machine(name, id, false); err != nil {
		return nil, err
	}
	if err := gw.checkSandbox(context.Background(), name, id); err != nil {
		return nil, fmt.Errorf("connecting to %s (ID %s): %w", name, id, err)
	}
	return terms, nil
}

func (gw gateway) startCodex(name, id, prompt string) error {
	// Only the gateway handle belongs in the sandbox. Never use local Codex credentials.
	init := gw.remote(context.Background(), name, "bash", "-c", `set -eu
export HOME=/sandbox
mkdir -p /sandbox/work "$CODEX_HOME"
if [[ ! -e "$CODEX_HOME/config.toml" ]]; then
    printf '%s\n' '[projects."/sandbox/work"]' 'trust_level = "trusted"' > "$CODEX_HOME/config.toml"
    if [[ -e /usr/local/bin/codex-setup ]] && ! /usr/local/bin/codex-setup; then
        echo "codex-setup failed. Codex did not start. Inspect with hbox shell $1." >&2
        echo 'Attach cannot retry setup. After fixing the cause, use hbox spawn with a new name.' >&2
        exit 1
    fi
fi
if [[ -s "$CODEX_HOME/auth.json" ]]; then exit 0; fi
[[ $CODEX_AUTH_ACCESS_TOKEN == openshell:resolve:* ]]
unset CODEX_AUTH_ID_TOKEN CODEX_AUTH_REFRESH_TOKEN
`+prepareAuth, "setup", name)
	if err := execute(init); err != nil {
		return err
	}
	fmt.Println("Reconnect with: hbox attach", name)
	var flags []string
	if prompt != "" {
		flags = append(flags, "--all")
	}
	live, err := gw.connect(name, id, flags...)
	if err != nil {
		return err
	}
	if prompt != "" && len(live) != 0 {
		return fmt.Errorf("%s already has terminal history. Message withheld. Check hbox status %s", name, name)
	}
	if _, ok := live["codex"]; !ok {
		fmt.Fprintf(os.Stderr, "Starting a new Codex process on %s.\n", name)
		// OpenShell blocks the user namespaces required by Codex's workspace sandbox.
		args := []string{
			"codex", "--no-daemon", "--sandbox", "danger-full-access",
			"--ask-for-approval", "on-request", "-c", "approvals_reviewer=auto_review",
		}
		if prompt != "" {
			args = append(args, "--", prompt)
		}
		if err := runTerminal(name, "codex", args...); err != nil {
			if prompt != "" {
				return fmt.Errorf("%w. Message delivery uncertain. Check hbox status %s before resending", err, name)
			}
			return err
		}
	}
	return nil
}

func runTerminal(name, program string, args ...string) error {
	cmd := command("herdr-core", "run", "--bg", "--no-parent", "--on", "hbox-"+name, "--cwd", "/sandbox/work", "--name", program, "--")
	cmd.Args = append(cmd.Args, args...)
	_, err := output(cmd)
	return err
}

func (gw gateway) shell(name, id string, lock *os.File) error {
	if err := execute(gw.remote(context.Background(), name, "mkdir", "-p", "/sandbox/work")); err != nil {
		return err
	}
	live, err := gw.connect(name, id)
	if err != nil {
		return err
	}
	if _, ok := live["shell"]; !ok {
		if err := runTerminal(name, "shell", "bash", "-i"); err != nil {
			return err
		}
	}
	return attachTerminal(lock, "hbox-"+name+"/shell")
}

var terminalAddress = regexp.MustCompile(`^t[0-9a-z]+$`)

func showCodex(name string, term listedTerminal, lock *os.File) error {
	if !terminalAddress.MatchString(term.Address) || (term.State != "live" && term.State != "finished") {
		return fmt.Errorf("missing or ambiguous Codex terminal history. Check hbox status %s or hbox shell %s", name, name)
	}
	target := "hbox-" + name + "/" + term.Address
	if term.State == "live" {
		err := attachTerminal(lock, "--history", "1000", target)
		if err == nil {
			return nil
		}
		// Codex can exit between ls and attach. Check the same terminal ID,
		// since another session could already have reused the name.
		var result struct {
			State    string
			ExitCode *int `json:"exit_code"`
		}
		if data(command("herdr-core", "get", target), &result) != nil || result.State != "finished" {
			return err
		}
		term.ExitCode = result.ExitCode
	}
	if err := execute(command("herdr-core", "read", target, "--lines", "1000")); err != nil {
		return err
	}
	code := "unknown"
	if term.ExitCode != nil {
		code = fmt.Sprint(*term.ExitCode)
	}
	fmt.Printf("\nCodex finished (exit %s)\n", code)
	return nil
}

// Other hbox operations must be possible throughout an interactive session.
func attachTerminal(lock *os.File, args ...string) error {
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		return err
	}
	cmd := command("herdr-core", append([]string{"attach"}, args...)...)
	cmd.Stdout = os.Stdout
	return cmd.Run()
}
