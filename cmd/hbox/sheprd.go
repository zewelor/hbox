package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func gui(ctx context.Context, dst any, args ...string) error {
	cmd := commandContext(ctx, "sheprd", append(args, "--json")...)
	// Stale caller IDs can override the explicitly selected window.
	for _, env := range os.Environ() {
		key, _, _ := strings.Cut(env, "=")
		switch key {
		case "HC_TERMINAL_ID", "HERDR_WORKSPACE_ID", "HERDR_TAB_ID", "HERDR_PANE_ID":
			continue
		}
		cmd.Env = append(cmd.Env, env)
	}
	if dst == nil {
		dst = new(any)
	}
	return data(cmd, dst)
}

// Sheprd returns both strings and integer IDs. Passing integers through
// float64 can round them or turn the window argument into scientific notation.
type identifier string

func (id *identifier) UnmarshalJSON(raw []byte) error {
	if raw[0] == '"' {
		return json.Unmarshal(raw, (*string)(id))
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return err
	}
	*id = identifier(number)
	return nil
}

type window identifier

func windowArgs() (window, error) {
	var windows []struct {
		Active bool
		ID     identifier
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := gui(ctx, &windows, "window", "list"); err != nil {
		if ctx.Err() != nil {
			return "", errors.New("window lookup in Sheprd timed out")
		}
		return "", err
	}
	for _, w := range windows {
		if w.ID != "" && (w.Active || len(windows) == 1) {
			return window(w.ID), nil
		}
	}
	return "", errors.New("focus a Sheprd window and retry")
}

func (w window) call(ctx context.Context, dst any, args ...string) error {
	return gui(ctx, dst, append(args, "--window", string(w))...)
}

// Sheprd discovers catalog changes and terminal tabs asynchronously.
func waitFor(message string, ready func(context.Context) (bool, error)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for {
		ok, err := ready(ctx)
		if ctx.Err() != nil {
			return errors.New(message)
		}
		if ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.New(message)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

type tab struct {
	ID, Workspace        identifier
	Host, Kind, Location string
}

func (w window) tabs(ctx context.Context, host string) ([]tab, error) {
	var tabs []tab
	if err := w.call(ctx, &tabs, "tab", "list"); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(tabs, func(t tab) bool { return t.Host != host || t.Kind != "core_terminal" }), nil
}

//go:embed view.sh
var viewScript string

var terminalAddress = regexp.MustCompile(`^t[0-9a-z]+$`)

func (t terminal) attached(target string) bool {
	if t.Foreground == nil {
		return false
	}
	args := t.Foreground.Argv
	// Recognize tabs opened by older launchers too.
	if len(args) == 3 && filepath.Base(args[0]) == "hc" && args[1] == "attach" && args[2] == "codex" {
		return true
	}
	return len(args) == 5 && filepath.Base(args[0]) == "bash" && args[1] == "-c" &&
		args[3] == "hbox-view" && args[4] == target
}

func info(ctx context.Context, address string) (terminal, error) {
	var term terminal
	err := data(commandContext(ctx, "herdr-core", "get", address), &term)
	return term, err
}

func (w window) openDevice(gw gateway, name, uid string, register bool) error {
	ctx := context.Background()
	terms, err := gw.terminals(ctx, name, "--all")
	if err != nil {
		return err
	}
	if register {
		if err := gw.machine(name, false); err != nil {
			return err
		}
	}
	target := terms["codex"].Address
	if !terminalAddress.MatchString(target) {
		return errors.New("missing or ambiguous Codex terminal history")
	}
	host, err := gw.device(name, uid, false)
	if err != nil {
		return err
	}
	alias := "hbox-" + name
	err = waitFor(fmt.Sprintf("%s is offline. Check SSH and retry hbox attach %s.", alias, name), func(ctx context.Context) (bool, error) {
		var hosts []struct{ ID, Status string }
		if err := w.call(ctx, &hosts, "host", "list"); err != nil {
			return false, err
		}
		for _, h := range hosts {
			if h.ID == host && h.Status == "online" {
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	if err := w.call(ctx, nil, "host", "select", host); err != nil {
		return err
	}
	tabs, err := w.tabs(ctx, host)
	if err != nil {
		return err
	}
	for _, t := range tabs {
		term, err := info(ctx, alias+"/"+t.Location)
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				return err
			}
			current, listErr := w.tabs(ctx, host)
			if listErr != nil {
				return listErr
			}
			if slices.ContainsFunc(current, func(other tab) bool { return t.ID == other.ID }) {
				return err
			}
			continue
		}
		if term.attached(target) {
			return w.call(ctx, nil, "tab", "focus", string(t.ID))
		}
	}
	return w.createSpace(ctx, host, alias, target)
}

func (w window) createSpace(ctx context.Context, host, alias, target string) error {
	// Only space create identifies the intended terminal. Other shells may
	// appear concurrently, so never send text to a guessed tab.
	var space struct {
		Host, Pane string
		Workspace  identifier
	}
	// Focusing Bash before the send could submit the user's unfinished input.
	if err := w.call(ctx, &space, "space", "create", "/sandbox/work", "--backend", "herdr-core", "--label", alias, "--no-focus"); err != nil {
		return err
	}
	if space.Host != host {
		return fmt.Errorf("the active Sheprd host changed while opening %s", alias)
	}
	first := space.Pane[strings.LastIndex(space.Pane, ":")+1:]
	if first == "" || space.Workspace == "" {
		return errors.New("missing Sheprd workspace or pane")
	}
	inSpace := func(ctx context.Context) ([]tab, error) {
		tabs, err := w.tabs(ctx, host)
		return slices.DeleteFunc(tabs, func(t tab) bool { return t.Workspace != space.Workspace }), err
	}
	var id string
	err := waitFor("No new terminal on "+alias+".", func(ctx context.Context) (bool, error) {
		tabs, err := inSpace(ctx)
		if err != nil {
			return false, err
		}
		for _, t := range tabs {
			if t.Location == first && t.ID != "" {
				id = string(t.ID)
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	address := alias + "/" + first
	term, err := info(ctx, address)
	if err != nil {
		return err
	}
	if !slices.Equal(term.Argv, []string{"/bin/bash"}) || term.State != "live" || term.Name != "" ||
		(term.Foreground != nil && (term.PID <= 0 || term.Foreground.PID != term.PID)) {
		return fmt.Errorf("expected a fresh remote Bash on %s", alias)
	}
	view := "bash -c '" + strings.ReplaceAll(viewScript, "'", "'\\''") + "' hbox-view " + target
	if _, err := output(command("herdr-core", "send", address, view)); err != nil {
		return err
	}
	err = waitFor("Could not confirm Codex view on "+alias+".", func(ctx context.Context) (bool, error) {
		term, err := info(ctx, address)
		return term.attached(target), err
	})
	if err != nil {
		return err
	}
	if err := w.call(ctx, nil, "tab", "focus", id); err != nil {
		return err
	}
	if err := w.call(ctx, nil, "run", "new_core_terminal"); err != nil {
		return err
	}
	err = waitFor("No Bash tab opened on "+alias+".", func(ctx context.Context) (bool, error) {
		tabs, err := inSpace(ctx)
		return len(tabs) >= 2, err
	})
	if err != nil {
		return err
	}
	return w.call(ctx, nil, "tab", "focus", id)
}
