package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	if err := gui(context.Background(), &windows, "window", "list"); err != nil {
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

func (t terminal) attached() bool {
	if t.Foreground == nil {
		return false
	}
	args := t.Foreground.Argv
	return len(args) == 3 && filepath.Base(args[0]) == "hc" && args[1] == "attach" && args[2] == "codex"
}

func info(ctx context.Context, address string) (terminal, error) {
	var term terminal
	err := data(commandContext(ctx, "herdr-core", "get", address), &term)
	return term, err
}

func (w window) openDevice(gw gateway, name, uid string) error {
	ctx := context.Background()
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
		if term.attached() {
			return w.call(ctx, nil, "tab", "focus", string(t.ID))
		}
	}
	return w.createSpace(ctx, gw, name, host, alias)
}

func (w window) createSpace(ctx context.Context, gw gateway, name, host, alias string) error {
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
		return fmt.Errorf("the active Sheprd host changed. Retry hbox attach %s", name)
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
	if _, err := output(command("herdr-core", "send", address, "hc attach codex")); err != nil {
		return err
	}
	err = waitFor("Could not confirm Codex attachment. Check hbox status "+name+".", func(ctx context.Context) (bool, error) {
		term, err := info(ctx, address)
		if err != nil || !term.attached() {
			return false, err
		}
		live, err := gw.terminals(ctx, name)
		_, ok := live["codex"]
		return ok, err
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
