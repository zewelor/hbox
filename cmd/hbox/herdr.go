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

func (gw gateway) machine(name string, remove bool) error {
	alias := "hbox-" + name
	// Gateway and sandbox names have already been checked for shell safety.
	old := strings.Join(gw.remote(context.Background(), name, "/bin/sh", "-c").Args, " ")
	via := proxyEnv + old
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
		legacy := m.Target == old || m.Target == "env -u OPENSHELL_GATEWAY_ENDPOINT "+old
		if !m.Temporary || !m.Via || (!legacy && m.Target != via) {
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
	Name, State string
	Argv        []string
	PID         int
	Foreground  *struct {
		PID  int
		Argv []string
	}
}

// hc ls reports a string or null. herdr-core get has a separate, structured status.
type listedTerminal struct {
	Name, Status, State, Address string
	ExitCode                     *int `json:"exit_code"`
}

func (gw gateway) terminals(ctx context.Context, name string, flags ...string) (map[string]listedTerminal, error) {
	var list struct{ Terminals []listedTerminal }
	// An implicit start by hc ls loses OpenShell's CA settings. Start explicitly
	// without passing provider credentials to every terminal. A running core
	// keeps its environment and terminals.
	cmd := gw.remote(ctx, name, "bash", "-ec", `
vars=()
for key in HOME PATH SHELL CODEX_HOME SQLITE_TMPDIR \
    NODE_EXTRA_CA_CERTS DENO_CERT SSL_CERT_FILE REQUESTS_CA_BUNDLE CURL_CA_BUNDLE GIT_SSL_CAINFO; do
    if [[ -v $key ]]; then vars+=("$key=${!key}"); fi
done
env -i "${vars[@]}" hc server start >/dev/null
exec "$@"
`, "hbox", "hc", "ls", "--json")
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

func (gw gateway) connect(name, id string, spawn *spawnOptions) error {
	init := gw.remote(context.Background(), name, "mkdir", "-p", "/sandbox/work")
	var prompt string
	if spawn != nil {
		prompt = spawn.prompt
		// Only the gateway handle belongs in the sandbox. Never use local Codex credentials.
		init = gw.remote(context.Background(), name, "bash", "-c", `set -eu
export HOME=/sandbox
mkdir -p /sandbox/work "$CODEX_HOME"
if [[ ! -e "$CODEX_HOME/config.toml" ]]; then
    printf '%s\n' '[projects."/sandbox/work"]' 'trust_level = "trusted"' > "$CODEX_HOME/config.toml"
fi
if [[ -s "$CODEX_HOME/auth.json" ]]; then exit 0; fi
[[ $CODEX_AUTH_ACCESS_TOKEN == openshell:resolve:* ]]
unset CODEX_AUTH_ID_TOKEN CODEX_AUTH_REFRESH_TOKEN
`+prepareAuth)
	}
	if err := execute(init); err != nil {
		return err
	}
	var flags []string
	if prompt != "" {
		flags = append(flags, "--all")
	}
	live, err := gw.terminals(context.Background(), name, flags...)
	if err != nil {
		return err
	}
	// Registering a machine can itself start the remote core.
	if err := gw.machine(name, false); err != nil {
		return err
	}
	start := func(program string, args ...string) error {
		cmd := command("herdr-core", "run", "--bg", "--no-parent", "--on", "hbox-"+name, "--cwd", "/sandbox/work", "--name", program, "--")
		cmd.Args = append(cmd.Args, args...)
		_, err := output(cmd)
		return err
	}
	if prompt != "" && len(live) != 0 {
		return fmt.Errorf("%s already has terminal history. Message withheld. Check hbox status %s", name, name)
	}
	if spawn != nil && len(spawn.inputs) > 0 {
		// Herdr setup can outlive the sandbox that received the inputs.
		if err := gw.checkSandbox(context.Background(), name, id); err != nil {
			return fmt.Errorf("before starting Codex on %s (ID %s): %w", name, id, err)
		}
	}
	if _, ok := live["codex"]; spawn != nil && !ok {
		fmt.Fprintf(os.Stderr, "Starting a new Codex process on %s.\n", name)
		args := []string{"codex", "--no-daemon", "--approve-for-me"}
		if prompt != "" {
			args = append(args, "--", prompt)
		}
		if err := start("codex", args...); err != nil {
			if prompt != "" {
				return fmt.Errorf("%w. Message delivery uncertain. Check hbox status %s before resending", err, name)
			}
			return err
		}
	}
	if _, ok := live["shell"]; !ok {
		if err := start("shell", "bash", "-i"); err != nil {
			if spawn == nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Warning: could not start Bash: %v. Retry with hbox shell %s.\n", err, name)
		}
	}
	return nil
}
