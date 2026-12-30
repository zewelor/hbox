package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Keep the sandbox's Git configuration, symlinks and other untrusted entries
// inside the archive. No local extraction or Git invocation is needed.
func (gw gateway) collectArchive(ctx context.Context, name, id, dir string) error {
	fmt.Fprintf(os.Stderr, "No Git base. Archiving %s:/sandbox/work including hidden and ignored files, Git metadata and possible secrets.\n", name)
	path := filepath.Join(dir, "work.tar")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	cmd := gw.remote(ctx, name, "bash", "-ec", `
cd /sandbox/
unset TAR_OPTIONS
if [[ ! -d work || -L work ]]; then
    echo "Expected a real directory at /sandbox/work" >&2
    exit 1
fi
exec tar -cf - work`)
	cmd.Stdout = f
	if err := errors.Join(execute(cmd), f.Close()); err != nil {
		return err
	}
	if err := checkArchive(ctx, path); err != nil {
		return fmt.Errorf("invalid work.tar: %w", err)
	}
	return gw.checkSandbox(ctx, name, id)
}

// archive/tar accepts physical EOF at a header boundary. Require the two
// end blocks written by tar so a transfer cut between files cannot pass.
type archiveFile struct{ *os.File }

func (f archiveFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func checkArchive(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { reportCleanup(f.Close()) }()
	r := tar.NewReader(archiveFile{f})
	root, err := r.Next()
	if err != nil {
		return err
	}
	if root.Name != "work/" || root.Typeflag != tar.TypeDir {
		return errors.New("expected work/ as the first entry")
	}
	// Next skips the previous entry and reports truncated data.
	for ctx.Err() == nil {
		_, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
