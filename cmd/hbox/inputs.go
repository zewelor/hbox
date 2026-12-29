package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"
)

const (
	inputDir      = "/sandbox/inputs"
	pendingInputs = "/sandbox/.hbox-inputs"
)

type inputFile struct {
	name, digest string
}

func prepareInputs(ctx context.Context, dir string, paths []string) ([]inputFile, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	inputs := make([]inputFile, 0, len(paths))
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		base := filepath.Base(path)
		if !utf8.ValidString(base) {
			return nil, fmt.Errorf("--input %q: filename must be valid UTF-8", path)
		}
		digest, err := stageInput(ctx, path, filepath.Join(dir, base))
		if err != nil {
			return nil, fmt.Errorf("--input %q: %w", path, err)
		}
		inputs = append(inputs, inputFile{name: base, digest: digest})
	}
	return inputs, nil
}

// OpenShell also accepts directories. Give it only private copies, even if a
// caller's path changes while the project is packed or the sandbox starts.
func stageInput(ctx context.Context, path, dest string) (string, error) {
	src, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer func() { reportCleanup(src.Close()) }()
	info, err := src.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("expected a regular file")
	}
	dst, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("duplicate filename %q", filepath.Base(dest))
	}
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	err = copyInput(ctx, io.MultiWriter(dst, hash), src, info.Size())
	if err := errors.Join(err, dst.Close()); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Check cancellation between reads, including while staging a single large file.
type inputReader struct {
	ctx context.Context
	src io.Reader
}

func (r inputReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func copyInput(ctx context.Context, dst io.Writer, src io.Reader, size int64) error {
	// One extra byte detects growth without following an actively written file.
	r := inputReader{ctx: ctx, src: io.LimitReader(src, size+1)}
	n, err := io.Copy(dst, r)
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("file size changed while copying")
	}
	return nil
}

func (gw gateway) uploadInputs(ctx context.Context, name, id, dir string, inputs []inputFile) error {
	if err := gw.checkSandbox(ctx, name, id); err != nil {
		return err
	}
	// Reserve a private destination. Never merge with files from the image.
	if err := execute(gw.remote(ctx, name, "bash", "-ec", `
if [[ -e $1 || -L $1 ]]; then
    echo "$1 already exists" >&2
    exit 1
fi
mkdir -m 700 "$2"
`, "prepare-inputs", inputDir, pendingInputs)); err != nil {
		return err
	}
	if err := gw.checkSandbox(ctx, name, id); err != nil {
		return err
	}
	for _, file := range inputs {
		fmt.Printf("Sending input to %q.\n", inputDir+"/"+file.name)
	}
	if err := execute(gw.sandbox(ctx, "upload", "--no-git-ignore", name, dir, pendingInputs)); err != nil {
		return err
	}
	if err := gw.checkSandbox(ctx, name, id); err != nil {
		return err
	}

	// OpenShell nests the source directory under the existing destination.
	// GNU mv -n may succeed without moving anything when the target appears.
	verify := gw.remote(ctx, name, "bash", "-ec", `
target=$1
pending=$2
shift 2
cd "$pending/inputs"
shopt -s dotglob nullglob
files=(*)
expected=$(( $# / 2 ))
while (( $# )); do
    if [[ ! -f $1 || -L $1 ]]; then
        printf 'missing or invalid input %q\n' "$1" >&2
        exit 1
    fi
    sum=$(sha256sum < "$1")
    if [[ ${sum%% *} != "$2" ]]; then
        printf 'checksum mismatch for %q\n' "$1" >&2
        exit 1
    fi
    shift 2
done
if (( ${#files[@]} != expected )); then
    echo "unexpected files in input directory" >&2
    exit 1
fi
chmod 700 .
cd "$pending"
mv -Tn inputs "$target"
if [[ -e inputs ]]; then
    echo "$target already exists" >&2
    exit 1
fi
rmdir "$pending"
`, "verify-inputs", inputDir, pendingInputs)
	for _, file := range inputs {
		verify.Args = append(verify.Args, file.name, file.digest)
	}
	if err := execute(verify); err != nil {
		return err
	}
	return gw.checkSandbox(ctx, name, id)
}
