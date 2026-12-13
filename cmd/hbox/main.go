// Command hbox manages isolated Codex sessions on the OpenShell pilot.
package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const usage = `usage: hbox [-h] {list,spawn,collect,attach,shell,status,destroy} ...

Manage isolated Codex sessions on the OpenShell pilot.

  list [--names]         List managed sandboxes
  spawn [--empty] [name] Send HEAD and its history, then open Codex and Bash in Sheprd
  collect name           Import committed sandbox work for local review
  attach name            Select the Sheprd device
  shell name             Attach to persistent Bash
  status name            Show sandbox and terminal state
  destroy name           Remove device, sandbox and disk

Requires a connected pilot gateway and Sheprd. Switch devices to detach.
Use hbox attach NAME to return. The GUI opens its own Bash in /sandbox/work.
Detach from the separate persistent hbox shell with Ctrl+backslash.
Avoid editing SSH config or Sheprd devices during spawn, attach and destroy.`

var validName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,25}[a-z0-9])?$`)

var errTerminated = errors.New("terminated")

func main() {
	if err := os.Unsetenv("OPENSHELL_GATEWAY_ENDPOINT"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, errTerminated) {
			os.Exit(143)
		}
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		if _, ok := errors.AsType[gatewayError](err); ok {
			fmt.Fprintln(os.Stderr, "For connection errors check the port-forward and run: openshell status -g pilot")
		}
		fmt.Fprintln(os.Stderr, "hbox:", err)
		os.Exit(1)
	}
}

func usageError(message string) {
	fmt.Fprintln(os.Stderr, strings.SplitN(usage, "\n", 2)[0])
	fmt.Fprintln(os.Stderr, "hbox: error:", message)
	os.Exit(2)
}

// Preserve the original parser's unambiguous long-option abbreviations.
func option(arg, full string) bool {
	return len(arg) > 2 && strings.HasPrefix(full, arg)
}

func run(args []string) error {
	if len(args) == 0 {
		usageError("a command is required")
	}
	action := args[0]
	if action == "-h" || option(action, "--help") {
		fmt.Println(usage)
		return nil
	}
	switch action {
	case "list", "spawn", "collect", "attach", "shell", "status", "destroy":
	default:
		usageError("unknown command: " + action)
	}
	var names, empty, hasName, end bool
	var name string
	for _, arg := range args[1:] {
		switch {
		case !end && arg == "--":
			end = true
		case !end && (option(arg, "--help") || arg == "-h"):
			switch action {
			case "spawn":
				fmt.Println("usage: hbox spawn [-h] [--empty] [name]\n\nname defaults to the Git root name.\n--empty  Skip uploading committed Git history.")
			case "list":
				fmt.Println("usage: hbox list [-h] [--names]")
			default:
				fmt.Printf("usage: hbox %s [-h] name\n", action)
			}
			return nil
		case !end && action == "list" && option(arg, "--names"):
			names = true
		case !end && action == "spawn" && option(arg, "--empty"):
			empty = true
		case action == "list" || hasName || (!end && strings.HasPrefix(arg, "-")):
			usageError("unexpected argument: " + arg)
		default:
			name = arg
			hasName = true
		}
	}
	if action == "list" {
		cmd := sandbox(context.Background(), "list", "--selector", label)
		if names {
			cmd.Args = append(cmd.Args, "--names")
		}
		return execute(cmd)
	}
	if !hasName {
		if action != "spawn" {
			usageError("a sandbox name is required")
		}
		root, err := output(command("git", "rev-parse", "--show-toplevel"))
		if err != nil {
			return err
		}
		name = strings.ToLower(filepath.Base(root))
	}
	if !validName.MatchString(name) {
		usageError("Use 1–27 lowercase letters, digits or hyphens, starting with a letter and ending alphanumeric.")
	}
	if action != "status" {
		// Serialize local updates. The descriptor closes on exec into herdr-core.
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir, err := os.Open(home)
		if err != nil {
			return err
		}
		defer func() { reportCleanup(dir.Close()) }()
		if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return errors.New("another hbox operation is in progress. Retry when it finishes")
			}
			return err
		}
	}
	var box sandboxInfo
	var w window
	var err error
	if action != "spawn" {
		box, err = managed(context.Background(), name)
		if err != nil {
			return err
		}
	}
	if action == "spawn" || action == "attach" {
		w, err = windowArgs()
		if err != nil {
			return err
		}
	}
	if action == "spawn" || action == "collect" {
		box, err = transfer(action, name, empty, box)
		if err != nil || action == "collect" {
			return err
		}
		fmt.Println("Reconnect with: hbox attach", name)
	}
	switch action {
	case "status":
		if box.Phase == "" {
			return fmt.Errorf("missing sandbox phase for %s", name)
		}
		fmt.Println(name, box.Phase)
		if box.Phase != "Ready" {
			return nil
		}
		live, err := terminals(context.Background(), name)
		if err != nil {
			return err
		}
		for _, key := range []string{"codex", "shell"} {
			state := "missing"
			if term, ok := live[key]; ok {
				state = cmp.Or(term.Status, term.State)
				if state == "" {
					return fmt.Errorf("missing terminal state for %s", key)
				}
			}
			fmt.Println(key, state)
		}
		return nil
	case "destroy":
		return destroy(name, box.ID)
	case "shell":
		if err := connect(name, false); err != nil {
			return err
		}
		path, err := exec.LookPath("herdr-core")
		if err != nil {
			return err
		}
		return syscall.Exec(path, []string{"herdr-core", "attach", "hbox-" + name + "/shell"}, os.Environ())
	default:
		return w.openDevice(name, box.ID)
	}
}

// Defer exit only while a transfer owns temporary files. Separate signal
// contexts preserve the shell exit code without parsing signal descriptions.
func transfer(action, name string, empty bool, box sandboxInfo) (sandboxInfo, error) {
	term, stopTerm := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stopTerm()
	ctx, stop := signal.NotifyContext(term, os.Interrupt)
	defer stop()

	var err error
	if action == "spawn" {
		box, err = spawn(ctx, name, empty)
	} else {
		err = collect(ctx, name, box.Labels["hbox-base"])
	}
	if term.Err() != nil {
		return box, errTerminated
	}
	if ctx.Err() != nil {
		return box, ctx.Err()
	}
	// A child may receive a group signal before hbox does.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		switch exit.Sys().(syscall.WaitStatus).Signal() {
		case syscall.SIGINT:
			return box, context.Canceled
		case syscall.SIGTERM:
			return box, errTerminated
		}
	}
	return box, err
}

func destroy(name, id string) error {
	fmt.Printf("Delete %s and its entire disk? Type %s to confirm: ", name, name)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && answer == "" {
		return err
	}
	if strings.TrimSuffix(answer, "\n") != name {
		return errors.New("cancelled")
	}
	check := func() error {
		box, err := managed(context.Background(), name)
		if err != nil {
			return err
		}
		if id == "" || box.ID != id {
			return fmt.Errorf("%s: Sandbox changed. Aborting", name)
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	// Keep the sandbox available for recovery if local cleanup fails.
	if _, err := device(name, id, true); err != nil {
		return err
	}
	if err := machine(name, true); err != nil {
		return err
	}
	if err := check(); err != nil {
		return err
	}
	return execute(sandbox(context.Background(), "delete", name))
}

func reportCleanup(err error) {
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "hbox: cleanup:", err)
	}
}
