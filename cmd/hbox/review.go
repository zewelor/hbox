package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Git also exits 128 for broken repositories and access errors. Accept only
// its ordinary discovery failure, and check for metadata Git silently skipped.
func outsideRepository(ctx context.Context) (bool, error) {
	cmd := commandContext(ctx, "git", "rev-parse", "--git-dir")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_, err := output(cmd)
	if err == nil {
		return false, nil
	}
	exit, ok := errors.AsType[*exec.ExitError](err)
	msg := strings.TrimSpace(stderr.String())
	missing := msg == "fatal: not a git repository (or any of the parent directories): .git" ||
		strings.HasPrefix(msg, "fatal: not a git repository (or any parent up to mount point ") &&
			strings.HasSuffix(msg, ")\nStopping at filesystem boundary (GIT_DISCOVERY_ACROSS_FILESYSTEM not set).")
	if !ok || exit.ExitCode() != 128 || !missing {
		return false, fmt.Errorf("%w: %s", err, msg)
	}
	keys, err := output(commandContext(ctx, "git", "rev-parse", "--local-env-vars"))
	if err != nil {
		return false, err
	}
	for key := range strings.FieldsSeq(keys) {
		// hbox forces this setting for Git. It cannot redirect discovery.
		if key == "GIT_NO_REPLACE_OBJECTS" {
			continue
		}
		if _, set := os.LookupEnv(key); set {
			return false, fmt.Errorf("cannot locate repository with %s set", key)
		}
	}
	// Use the physical path, as Git does even when PWD names a symlink.
	cwd, err := syscall.Getwd()
	if err != nil {
		return false, err
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, ".git")
		info, err := os.Lstat(path)
		if err == nil {
			if dir == cwd || !info.IsDir() {
				return false, fmt.Errorf("cannot verify repository at %s", path)
			}
			// An empty ancestor placeholder contains no Git metadata.
			entries, err := os.ReadDir(path)
			if err != nil {
				return false, err
			}
			if len(entries) > 0 {
				return false, fmt.Errorf("cannot verify repository at %s", path)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return true, nil
}
