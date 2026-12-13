package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Unmodified ai-openshell/openshell v0.1.12 helper. See prepare-auth.sh.LICENSE.
//
//go:embed prepare-auth.sh
var prepareAuth string

func machine(name string, remove bool) error {
	alias := "hbox-" + name
	// Sandbox names are restricted to lowercase letters, digits and hyphens.
	old := strings.Join(remote(context.Background(), name, "/bin/sh", "-c").Args, " ")
	via := pilotEnv + old
	var list struct {
		Machines []struct {
			Name, Target   string
			Temporary, Via bool
		}
	}
	if err := data(command("herdr-core", "machine", "ls"), &list); err != nil {
		return err
	}
	if list.Machines == nil {
		return errors.New("missing Herdr machine list")
	}
	for _, m := range list.Machines {
		if m.Name != alias {
			continue
		}
		if !m.Temporary || !m.Via || (m.Target != old && m.Target != via) {
			return fmt.Errorf("unrelated Herdr machine already uses %s", alias)
		}
		if !remove && m.Target == via {
			return nil
		}
		// Refresh the old temporary connection without stopping remote terminals.
		if _, err := output(command("herdr-core", "machine", "rm", alias)); err != nil {
			return err
		}
		break
	}
	if remove {
		return nil
	}
	_, err := output(command("herdr-core", "machine", "add", "--temp", "--name", alias, "--via", via))
	return err
}

type terminal struct {
	Name, Status, State string
	Argv                []string
	PID                 int
	Foreground          *struct {
		PID  int
		Argv []string
	}
}

func terminals(ctx context.Context, name string) (map[string]terminal, error) {
	var live struct{ Terminals []terminal }
	if err := data(remote(ctx, name, "hc", "ls", "--json"), &live); err != nil {
		return nil, err
	}
	if live.Terminals == nil {
		return nil, errors.New("missing Herdr terminal list")
	}
	named := make(map[string]terminal)
	for _, term := range live.Terminals {
		if term.Name != "" {
			named[term.Name] = term
		}
	}
	return named, nil
}

func connect(name string, codex bool) error {
	init := remote(context.Background(), name, "mkdir", "-p", "/sandbox/work")
	if codex {
		// Only the gateway handle belongs in the sandbox. Never use local Codex credentials.
		init = remote(context.Background(), name, "bash", "-c", `set -eu
export HOME=/sandbox
mkdir -p /sandbox/work
if [[ -s "$CODEX_HOME/auth.json" ]]; then exit 0; fi
[[ $CODEX_AUTH_ACCESS_TOKEN == openshell:resolve:* ]]
unset CODEX_AUTH_ID_TOKEN CODEX_AUTH_REFRESH_TOKEN
`+prepareAuth)
	}
	if err := execute(init); err != nil {
		return err
	}
	if err := machine(name, false); err != nil {
		return err
	}
	live, err := terminals(context.Background(), name)
	if err != nil {
		return err
	}
	start := func(program string, args ...string) error {
		cmd := command("herdr-core", "run", "--bg", "--no-parent", "--on", "hbox-"+name, "--cwd", "/sandbox/work", "--name", program, "--")
		cmd.Args = append(cmd.Args, args...)
		_, err := output(cmd)
		return err
	}
	if _, ok := live["codex"]; codex && !ok {
		fmt.Fprintf(os.Stderr, "Starting a new Codex process on %s. No running Codex terminal found.\n", name)
		if err := start("codex", "env", "SSL_CERT_FILE=/run/openshell-supervisor-ca/material/ca-bundle.crt", "SQLITE_TMPDIR=/tmp", "codex", "--no-daemon"); err != nil {
			return err
		}
	}
	if _, ok := live["shell"]; !ok {
		return start("shell", "bash", "-i")
	}
	return nil
}
