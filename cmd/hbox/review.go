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

func reviewPath(name, key string) (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	if !filepath.IsAbs(data) {
		return "", errors.New("expected an absolute home directory")
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		return "", err
	}
	data, err := filepath.EvalSymlinks(data)
	if err != nil {
		return "", err
	}
	for _, part := range []string{"hbox", "reviews"} {
		data = filepath.Join(data, part)
		if err := os.Mkdir(data, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		info, err := os.Lstat(data)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("expected a directory at %s", data)
		}
	}
	return filepath.Join(data, name+"-"+key), nil
}

func verifyReview(ctx context.Context, dir, name, marker string) error {
	// Git follows directory symlinks when writing packs, loose refs and reflogs.
	for _, part := range []string{"", ".git", ".git/objects", ".git/objects/pack", ".git/refs",
		".git/refs/hbox", ".git/refs/hbox/" + name,
		".git/logs", ".git/logs/refs", ".git/logs/refs/hbox", ".git/logs/refs/hbox/" + name} {
		path := filepath.Join(dir, part)
		info, err := os.Lstat(path)
		// Reflogs and loose ref directories may be absent.
		if errors.Is(err, os.ErrNotExist) && (strings.HasPrefix(part, ".git/refs/hbox") || strings.HasPrefix(part, ".git/logs")) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || part == "" && info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("unsafe review directory %s", path)
		}
	}
	config, err := os.Lstat(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return err
	}
	if !config.Mode().IsRegular() {
		return errors.New("expected a regular review config file")
	}
	paths, err := output(commandContext(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir"))
	if err != nil {
		return err
	}
	if paths != dir+"\n"+dir+"/.git" {
		return errors.New("unexpected review repository paths")
	}
	value, err := output(commandContext(ctx, "git", "-C", dir, "config", "--local", "--no-includes", "--get-all", "hbox.review"))
	if err != nil {
		return fmt.Errorf("cannot read review identity: %w", err)
	}
	if value != marker {
		return errors.New("review belongs to a different session or base")
	}
	return nil
}
