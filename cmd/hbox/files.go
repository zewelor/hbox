package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func readFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to edit a symlink: %s", path)
	}
	return os.ReadFile(path)
}

// nil means absent, distinct from an existing empty file.
func unchanged(path string, before []byte) error {
	current, err := readFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, before) || (current == nil) != (before == nil) {
		return fmt.Errorf("%s changed concurrently. Retry", path)
	}
	return nil
}

func writeFile(path string, before, after []byte) error {
	if bytes.Equal(before, after) && (before == nil) == (after == nil) {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".hbox-*")
	if err != nil {
		return err
	}
	defer func() { reportCleanup(os.Remove(f.Name())) }()
	_, err = f.Write(after)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if before == nil {
		return os.Link(f.Name(), path)
	}
	if err := unchanged(path, before); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
