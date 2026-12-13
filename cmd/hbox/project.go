package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed policy.yaml
var policy []byte

const image = "ghcr.io/zewelor/codex"

var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
var uuidHex = regexp.MustCompile(`^[0-9a-f]{32}$`)

func accountID() (string, error) {
	id := os.Getenv("CODEX_ACCOUNT_ID")
	if id == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		path := filepath.Join(config, "openshell/hbox-account-id")
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("set CODEX_ACCOUNT_ID or put the pilot account UUID in %s", path)
		}
		if err != nil {
			return "", err
		}
		id = strings.TrimSpace(string(b))
	}
	id = strings.TrimPrefix(strings.TrimPrefix(id, "urn:"), "uuid:")
	id = strings.ToLower(strings.ReplaceAll(strings.Trim(id, "{}"), "-", ""))
	if !uuidHex.MatchString(id) {
		return "", errors.New("badly formed hexadecimal UUID string")
	}
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:], nil
}

func spawn(ctx context.Context, name string, empty bool) (sandboxInfo, error) {
	var box sandboxInfo
	tmp, err := os.MkdirTemp("", "hbox-*")
	if err != nil {
		return box, err
	}
	defer func() { reportCleanup(os.RemoveAll(tmp)) }()
	bundle := filepath.Join(tmp, "project.bundle")
	args := []string{"--name", name, "--label", label}
	var base string
	if !empty {
		format, err := output(commandContext(ctx, "git", "rev-parse", "--show-object-format"))
		if err != nil {
			return box, err
		}
		if format != "sha1" {
			return box, errors.New("project transfer requires a SHA-1 repository")
		}
		if err := execute(commandContext(ctx, "git", "bundle", "create", bundle, "HEAD")); err != nil {
			return box, err
		}
		base, err = bundleHead(ctx, "list-heads", bundle)
		if err != nil {
			return box, err
		}
		fmt.Printf("Sending committed history through %s to %s\n", base, name)
		args = append(args, "--label", "hbox-base="+base)
	}
	id, err := accountID()
	if err != nil {
		return box, err
	}
	digest, err := output(commandContext(ctx, "skopeo", "inspect", "--no-tags", "--format", "{{.Digest}}", "docker://"+image+":latest"))
	if err != nil {
		return box, err
	}
	path := filepath.Join(tmp, "policy.yaml")
	if err := os.WriteFile(path, policy, 0600); err != nil {
		return box, err
	}
	args = append(args, "--from", image+"@"+digest, "--cpu", "500m", "--memory", "512Mi", "--detach",
		"--no-auto-providers", "--provider", "codex-chatgpt", "--env", "CODEX_HOME=/sandbox/.codex",
		"--env", "SQLITE_TMPDIR=/tmp", "--env-from", "CODEX_ACCOUNT_ID", "--policy", path, "--", "/usr/bin/sleep", "infinity")
	cmd := sandbox(ctx, "create", args...)
	cmd.Env = append(os.Environ(), "CODEX_ACCOUNT_ID="+id)
	if err := execute(cmd); err != nil {
		return box, err
	}
	box, err = managed(ctx, name)
	if err != nil {
		return box, err
	}
	if box.ID == "" {
		return box, fmt.Errorf("%s: missing sandbox ID", name)
	}
	if empty {
		return box, nil
	}
	if box.Labels["hbox-base"] != base {
		return box, fmt.Errorf("%s: sandbox base does not match the project bundle, upload cancelled", name)
	}
	fmt.Printf("If setup fails, inspect with hbox shell %s before retrying.\n", name)
	if err := execute(sandbox(ctx, "upload", "--no-git-ignore", name, bundle, "/sandbox/project.bundle")); err != nil {
		return box, err
	}
	return box, execute(remote(ctx, name, "bash", "-ec", `
git init -q -b work /sandbox/work
cd /sandbox/work
git fetch -q /sandbox/project.bundle HEAD
git checkout -q -B work FETCH_HEAD
git config user.name Codex
git config user.email codex@hbox.invalid
rm /sandbox/project.bundle
`))
}

func bundleHead(ctx context.Context, action, path string) (string, error) {
	line, err := output(commandContext(ctx, "git", "bundle", action, path, "HEAD"))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[1] != "HEAD" || !commitID.MatchString(fields[0]) {
		return "", errors.New("expected a single HEAD in the result bundle")
	}
	return fields[0], nil
}

func collect(ctx context.Context, name, base string) error {
	if base == "" {
		return errors.New("no project was sent to this sandbox")
	}
	if !commitID.MatchString(base) {
		return errors.New("invalid sandbox base commit")
	}
	if err := execute(commandContext(ctx, "git", "cat-file", "-e", base+"^{commit}")); err != nil {
		return err
	}
	f, err := os.CreateTemp("", "hbox-*.bundle")
	if err != nil {
		return err
	}
	defer func() { reportCleanup(os.Remove(f.Name())) }()
	cmd := remote(ctx, name, "bash", "-ec", `
cd /sandbox/work
changes=$(git status --porcelain --untracked-files=normal)
if [[ -n $changes ]]; then
    echo "Commit or clean the sandbox changes before collecting." >&2
    exit 1
fi
tip=$(git rev-parse HEAD)
if [[ $tip == "$1" ]]; then
    echo "No new commits to collect." >&2
    exit 1
fi
git bundle create - HEAD "^$1"
`, "collect", base)
	cmd.Stdout = f
	err = execute(cmd)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	// Import objects only. Never check out remote files or accept remote ref names.
	tip, err := bundleHead(ctx, "unbundle", f.Name())
	if err != nil {
		return err
	}
	if err := execute(commandContext(ctx, "git", "merge-base", "--is-ancestor", base, tip)); err != nil {
		return err
	}
	review := "refs/hbox/" + name + "/" + tip
	if err := execute(commandContext(ctx, "git", "update-ref", "--no-deref", review, tip)); err != nil {
		return err
	}
	fmt.Printf("Review with: git diff %s %s\n", base, review)
	return nil
}
