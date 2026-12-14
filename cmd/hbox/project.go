package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed policy.yaml
var policy []byte

const defaultImage = "ghcr.io/zewelor/codex:latest"

type spawnOptions struct {
	repo, image, size, task string
	root, key               string
	empty, detach           bool
}

var sizes = map[string]struct{ cpu, memory string }{
	"S":  {cpu: "500m", memory: "512Mi"},
	"M":  {cpu: "1", memory: "2Gi"},
	"L":  {cpu: "2", memory: "4Gi"},
	"XL": {cpu: "4", memory: "8Gi"},
}

var commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
var uuidHex = regexp.MustCompile(`^[0-9a-f]{32}$`)

var githubRepo = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_.-]+$`)
var remoteRepo = regexp.MustCompile(`^(https://[a-zA-Z0-9.-]+(:[0-9]+)?/|git@[a-zA-Z0-9.-]+:)[a-zA-Z0-9_./-]+$`)

func repositoryURL(arg string) string {
	arg = strings.TrimSuffix(arg, "/")
	if githubRepo.MatchString(arg) {
		return "https://github.com/" + strings.TrimSuffix(arg, ".git") + ".git"
	}
	if remoteRepo.MatchString(arg) {
		return arg
	}
	return ""
}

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
			return "", fmt.Errorf("set CODEX_ACCOUNT_ID or put your account UUID in %s", path)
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

// Git resolves subdirectories and symlinks to the same worktree.
func (s *spawnOptions) local() error {
	paths, err := command("git", "rev-parse", "--show-toplevel", "--absolute-git-dir").Output()
	if err != nil {
		return fmt.Errorf("open a local Git worktree or use hbox spawn REPO NAME: %w", err)
	}
	root, dir, ok := strings.Cut(strings.TrimSuffix(string(paths), "\n"), "\n")
	if !ok || strings.Contains(dir, "\n") {
		return errors.New("cannot identify the Git worktree")
	}
	s.root = root
	if s.empty {
		return nil
	}
	// Inodes can be reused after a fresh clone. Linux stat exposes the
	// directory birth time with subsecond precision when available.
	stat := command("stat", "-Lc", "%i:%w", "--", dir)
	stat.Env = append(os.Environ(), "TZ=UTC0", "LC_ALL=C")
	stamp, err := output(stat)
	if err != nil {
		return err
	}
	_, birth, ok := strings.Cut(stamp, ":")
	if !ok || birth == "" || birth == "-" {
		return nil // Explicit spawn can still transfer without an identity label.
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	identity := strings.Join([]string{host, root, dir, stamp}, "\x00")
	sum := sha256.Sum256([]byte(identity))
	s.key = fmt.Sprintf("%x", sum[:16])
	return nil
}

func (gw gateway) projectName(key string) (string, error) {
	// Two hits are enough to prove ambiguity, even on a paginated gateway.
	cmd := gw.sandbox(context.Background(), "list", "--selector", "hbox-project="+key, "--page-size", "2", "--names")
	names, err := output(cmd)
	if err != nil {
		return "", err
	}
	if names != "" && !validName(names) {
		return "", errors.New("cannot select a unique session for this worktree. Check hbox list and specify a name")
	}
	return names, nil
}

func (gw gateway) verifyProject(name string, box sandboxInfo, key string) error {
	if box.ID == "" || box.Phase != "Ready" {
		return errors.New("sandbox is not ready or has no ID")
	}
	base := box.Labels["hbox-base"]
	if box.Labels["hbox-project"] != key || !commitID.MatchString(base) {
		return errors.New("cannot verify sandbox project")
	}
	// Setup removes the uploaded bundle only after checkout and configuration.
	cmd := gw.remote(context.Background(), name, "bash", "-ec", `
test ! -e /sandbox/project.bundle
export GIT_DIR=/sandbox/work/.git
git cat-file -e "$1^{commit}"
git cat-file -e 'HEAD^{commit}'
`, "verify", base)
	if err := execute(cmd); err != nil {
		return fmt.Errorf("cannot verify sandbox checkout: %w", err)
	}
	return nil
}

func (gw gateway) spawn(ctx context.Context, name string, opts spawnOptions) (sandboxInfo, error) {
	var box sandboxInfo
	tmp, err := os.MkdirTemp("", "hbox-*")
	if err != nil {
		return box, err
	}
	defer func() { reportCleanup(os.RemoveAll(tmp)) }()
	bundle := filepath.Join(tmp, "project.bundle")
	args := []string{"--name", name, "--label", label}
	var base string
	if !opts.empty {
		var bare string
		if opts.repo != "" {
			bare = filepath.Join(tmp, "source.git")
			clone := commandContext(ctx, "git", "clone", "--bare", "--single-branch", "--no-tags", "--", opts.repo, bare)
			if err := execute(clone); err != nil {
				return box, err
			}
		}
		git := func(args ...string) *exec.Cmd {
			// Honor safe.bareRepository=explicit and keep paths relative to the caller.
			if bare != "" {
				args = append([]string{"--git-dir", bare}, args...)
			}
			return commandContext(ctx, "git", args...)
		}
		info, err := output(git("rev-parse", "--show-object-format", "--is-shallow-repository"))
		if err != nil {
			return box, err
		}
		format, shallow, _ := strings.Cut(info, "\n")
		if format != "sha1" {
			return box, errors.New("project transfer requires a SHA-1 repository")
		}
		if shallow != "false" {
			return box, errors.New("shallow clones are unsupported. Project transfer requires a full SHA-1 repository")
		}
		if err := execute(git("bundle", "create", bundle, "HEAD")); err != nil {
			return box, err
		}
		base, err = bundleHead(git("bundle", "list-heads", bundle, "HEAD"))
		if err != nil {
			return box, err
		}
		if opts.repo == "" {
			fmt.Printf("Sending %q HEAD %s and all reachable history (including deleted files) to %s on %s.\n",
				opts.root, base, name, gw)
			fmt.Fprintln(os.Stderr, "Upload excludes local changes (staged, unstaged and untracked).")
			if opts.key != "" {
				args = append(args, "--label", "hbox-project="+opts.key)
			} else {
				fmt.Fprintln(os.Stderr, "Git directory creation time unavailable. Use explicit sandbox names to return.")
			}
		} else {
			fmt.Printf("Sending committed history through %s to %s on %s\n", base, name, gw)
		}
		args = append(args, "--label", "hbox-base="+base)
	}
	id, err := accountID()
	if err != nil {
		return box, err
	}
	ref := cmp.Or(opts.image, defaultImage)
	image, err := output(commandContext(ctx, "skopeo", "inspect", "--no-tags",
		"--format", "{{.Name}}@{{.Digest}}", "docker://"+ref))
	if err != nil {
		return box, err
	}
	path := filepath.Join(tmp, "policy.yaml")
	if err := os.WriteFile(path, policy, 0600); err != nil {
		return box, err
	}
	size := sizes[cmp.Or(opts.size, "S")]
	args = append(args, "--from", image, "--cpu", size.cpu, "--memory", size.memory, "--detach",
		"--no-auto-providers", "--provider", "codex-chatgpt", "--env", "CODEX_HOME=/sandbox/.codex",
		"--env", "SQLITE_TMPDIR=/tmp", "--env-from", "CODEX_ACCOUNT_ID", "--policy", path, "--", "/usr/bin/sleep", "infinity")
	cmd := gw.sandbox(ctx, "create", args...)
	cmd.Env = append(os.Environ(), "CODEX_ACCOUNT_ID="+id)
	if err := execute(cmd); err != nil {
		return box, err
	}
	box, err = gw.managed(ctx, name)
	if err != nil {
		return box, err
	}
	if box.ID == "" {
		return box, fmt.Errorf("%s: missing sandbox ID", name)
	}
	if opts.empty {
		return box, nil
	}
	if box.Labels["hbox-base"] != base || box.Labels["hbox-project"] != opts.key {
		return box, fmt.Errorf("%s: sandbox base does not match the project bundle, upload cancelled", name)
	}
	fmt.Printf("If setup fails, inspect with hbox shell %s before retrying.\n", name)
	if err := execute(gw.sandbox(ctx, "upload", "--no-git-ignore", name, bundle, "/sandbox/project.bundle")); err != nil {
		return box, err
	}
	return box, execute(gw.remote(ctx, name, "bash", "-ec", `
git init -q -b work /sandbox/work
cd /sandbox/work
git fetch -q /sandbox/project.bundle HEAD
git checkout -q -B work FETCH_HEAD
git config user.name Codex
git config user.email codex@hbox.invalid
rm /sandbox/project.bundle
`))
}

func bundleHead(cmd *exec.Cmd) (string, error) {
	line, err := output(cmd)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[1] != "HEAD" || !commitID.MatchString(fields[0]) {
		return "", errors.New("expected a single HEAD in the result bundle")
	}
	return fields[0], nil
}

func (gw gateway) collect(ctx context.Context, name, base, into string, overrides []string) error {
	if base == "" {
		return errors.New("no project was sent to this sandbox")
	}
	if !commitID.MatchString(base) {
		return errors.New("invalid sandbox base commit")
	}
	var dir string
	if into != "" {
		var err error
		into = filepath.Clean(into)
		dir, err = os.MkdirTemp(filepath.Dir(into), ".hbox-*")
		if err != nil {
			return err
		}
		defer func() { reportCleanup(os.RemoveAll(dir)) }()
	} else {
		if err := execute(commandContext(ctx, "git", "cat-file", "-e", base+"^{commit}")); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp("", "hbox-*.bundle")
	if err != nil {
		return err
	}
	defer func() { reportCleanup(os.Remove(f.Name())) }()
	cmd := gw.remote(ctx, name, "bash", "-ec", `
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
if [[ "$2" == true ]]; then
    git bundle create - HEAD
else
    git bundle create - HEAD "^$1"
fi
`, "collect", base, fmt.Sprint(into != ""))
	cmd.Stdout = f
	err = execute(cmd)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	bundle, err := filepath.Abs(f.Name())
	if err != nil {
		return err
	}
	git := func(args ...string) *exec.Cmd {
		cmd := commandContext(ctx, "git", args...)
		cmd.Dir = dir
		return cmd
	}
	if into != "" {
		if err := execute(git("init", "-q", "--object-format=sha1")); err != nil {
			return err
		}
	}
	// Never check out the agent's changes or accept remote ref names.
	tip, err := bundleHead(git("bundle", "unbundle", bundle, "HEAD"))
	if err != nil {
		return err
	}
	if err := execute(git("merge-base", "--is-ancestor", base, tip)); err != nil {
		return err
	}
	review := "refs/hbox/" + name + "/" + tip
	if err := execute(git("update-ref", "--no-deref", review, tip)); err != nil {
		return err
	}
	if into != "" {
		// The bundle contains LFS pointers, without a remote or external objects.
		checkout := git("switch", "-q", "--detach", base)
		checkout.Env = append(checkout.Environ(), "GIT_LFS_SKIP_SMUDGE=1")
		if err := execute(checkout); err != nil {
			return err
		}
		if err := os.Rename(dir, into); err != nil {
			return err
		}
		// The user's shell still exports the original repository overrides.
		var prefix string
		if len(overrides) != 0 {
			prefix = "env -u " + strings.Join(overrides, " -u ") + " "
		}
		fmt.Printf("Review with: %sgit -C '%s' diff %s %s\n", prefix, strings.ReplaceAll(into, "'", "'\\''"), base, review)
	} else {
		fmt.Printf("Review with: git diff %s %s\n", base, review)
	}
	return nil
}
