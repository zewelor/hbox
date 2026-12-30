package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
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
	repo, image, variant, size, prompt string
	inputs                             []string
	root, key, gitDir                  string
	empty, dirty                       bool
}

var sizes = map[string]struct{ cpu, memory string }{
	"S": {cpu: "500m", memory: "1Gi"},
	"M": {cpu: "1", memory: "2Gi"},
	"L": {cpu: "2", memory: "8Gi"},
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
		if s.dirty {
			return fmt.Errorf("--dirty requires a local Git worktree. To start without files use hbox spawn --empty NAME: %w", err)
		}
		return fmt.Errorf("open a local Git worktree or use hbox spawn REPO NAME: %w", err)
	}
	root, dir, ok := strings.Cut(strings.TrimSuffix(string(paths), "\n"), "\n")
	if !ok || strings.Contains(dir, "\n") {
		return errors.New("cannot identify the Git worktree")
	}
	s.root = root
	if s.dirty {
		// Keep temporary files outside the paths visited by git add -A.
		s.gitDir = dir
		if err := command("git", "rev-parse", "--verify", "--quiet", "HEAD^{commit}").Run(); err != nil {
			return fmt.Errorf("--dirty needs a valid HEAD. In a new repository, make your first commit before starting: %w", err)
		}
	}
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

// Setup removes the uploaded bundle only after checkout and configuration.
// Pin the checkout so Git cannot discover a parent repository instead.
const verifyCheckout = `
if [[ -e /sandbox/project.bundle ]]; then
    echo "Sandbox setup is incomplete." >&2
    exit 1
fi
cd -P /sandbox/work
export GIT_DIR="$PWD/.git" GIT_WORK_TREE="$PWD" GIT_NO_REPLACE_OBJECTS=1
if ! head=$(git rev-parse --verify 'HEAD^{commit}') || ! git cat-file -e "$1^{commit}"; then
    echo "Cannot verify sandbox checkout. Check HEAD and the uploaded base." >&2
    exit 1
fi
`

func (gw gateway) verifyProject(action, name string, box sandboxInfo, key string) error {
	if box.ID == "" || box.Phase != "Ready" {
		return errors.New("sandbox is not ready or has no ID")
	}
	base := box.Labels["hbox-base"]
	if box.Labels["hbox-project"] != key || !commitID.MatchString(base) {
		return errors.New("cannot verify sandbox project")
	}
	// Collect runs the same check in the transfer's single remote command.
	if action == "collect" {
		return nil
	}
	cmd := gw.remote(context.Background(), name, "bash", "-ec", verifyCheckout, "verify", base)
	if err := execute(cmd); err != nil {
		return fmt.Errorf("cannot verify sandbox checkout: %w", err)
	}
	return nil
}

// Seed from the live index so add -A respects ignored files removed with
// git rm --cached. Git scans the whole worktree even from a subdirectory.
func prepareSnapshot(ctx context.Context, opts spawnOptions, tmp string) (string, error) {
	git := func(args ...string) *exec.Cmd { return commandContext(ctx, "git", args...) }
	// Outside the sparse selection add -A can retain staged data even
	// when the file has since been replaced on disk.
	sparse, err := output(git("config", "--bool", "--default=false", "core.sparseCheckout"))
	if err != nil {
		return "", err
	}
	if sparse == "true" {
		return "", errors.New("--dirty requires a full worktree. A sparse checkout can hide changes on disk")
	}
	common, err := output(git("rev-parse", "--path-format=absolute", "--git-common-dir"))
	if err != nil {
		return "", err
	}
	// Git skips .git, but separate metadata inside the worktree can be
	// staged as ordinary files, including config, logs and loose objects.
	for _, dir := range []string{opts.gitDir, common} {
		rel, err := filepath.Rel(opts.root, dir)
		if err != nil {
			return "", err
		}
		if filepath.IsLocal(rel) && rel != ".git" && !strings.HasPrefix(rel, ".git/") {
			return "", fmt.Errorf("--dirty would include Git metadata inside the worktree at %q", dir)
		}
	}
	head, err := output(git("rev-parse", "--verify", "HEAD"))
	if err != nil {
		return "", err
	}
	// Import only entries, never cached stat data or assume-unchanged flags
	// that could substitute staged contents for the files on disk.
	entries, err := git("--no-literal-pathspecs", "ls-files", "--stage", "--full-name", "-z", "--", ":/").Output()
	if err != nil {
		return "", fmt.Errorf("read Git index: %w", err)
	}
	indexed := func(args ...string) *exec.Cmd {
		cmd := git(args...)
		cmd.Env = append(cmd.Environ(), "GIT_INDEX_FILE="+filepath.Join(tmp, "index"))
		return cmd
	}
	seed := indexed("-c", "core.ignoreStat=false", "update-index", "-z", "--index-info")
	seed.Stdin = bytes.NewReader(entries)
	if err := execute(seed); err != nil {
		return "", err
	}
	if err := execute(indexed("add", "-A")); err != nil {
		return "", err
	}
	tree, err := output(indexed("write-tree"))
	if err != nil {
		return "", err
	}
	original, err := output(git("rev-parse", head+"^{tree}"))
	if err != nil || tree == original {
		return "", err
	}
	commit := git("commit-tree", tree, "-p", head, "-m", "hbox worktree snapshot")
	commit.Env = append(commit.Environ(),
		"GIT_AUTHOR_NAME=hbox", "GIT_AUTHOR_EMAIL=hbox@hbox.invalid",
		"GIT_COMMITTER_NAME=hbox", "GIT_COMMITTER_EMAIL=hbox@hbox.invalid",
	)
	return output(commit)
}

func deleteSnapshot(ref, base string) error {
	return execute(command("git", "update-ref", "--no-deref", "-d", ref, base))
}

// Report upstream warnings and remember changes until the upload base is known.
func checkLocalStatus(ctx context.Context) bool {
	cmd := commandContext(ctx, "git", "--no-optional-locks", "-c", "core.fsmonitor=false",
		"status", "--porcelain=v2", "--branch", "--ahead-behind", "--untracked-files=normal")
	cmd.Env = append(cmd.Environ(), "GIT_NO_LAZY_FETCH=1")
	cmd.Stderr = nil // Git and clean filters can print excluded filenames.
	status, err := output(cmd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Warning: local changes and upstream status unknown. Check git status locally.")
		return false
	}
	var upstream, counts string
	changed := false
	for line := range strings.SplitSeq(status, "\n") {
		if !strings.HasPrefix(line, "# ") {
			changed = true
			break
		}
		if value, ok := strings.CutPrefix(line, "# branch.upstream "); ok {
			upstream = value
		}
		if value, ok := strings.CutPrefix(line, "# branch.ab "); ok {
			counts = value
		}
	}
	if upstream == "" {
		return changed
	}
	ahead, behind, ok := strings.Cut(counts, " -")
	if !ok {
		fmt.Fprintf(os.Stderr, "Cannot compare HEAD with cached upstream %q.\n", upstream)
	} else if behind != "0" {
		fmt.Fprintf(os.Stderr, "Warning: HEAD vs cached upstream %q: ahead %s, behind %s. No fetch performed.\n",
			upstream, strings.TrimPrefix(ahead, "+"), behind)
	}
	return changed
}

func (gw gateway) spawn(ctx context.Context, name string, opts spawnOptions) (sandboxInfo, error) {
	var box sandboxInfo
	var image string
	if opts.variant != "" {
		var err error
		image, err = variantImage(ctx, opts.variant)
		if err != nil {
			return box, err
		}
	}
	changed := !opts.empty && opts.repo == "" && checkLocalStatus(ctx)
	tmp, err := os.MkdirTemp(opts.gitDir, "hbox-*")
	if err != nil {
		return box, err
	}
	defer func() { reportCleanup(os.RemoveAll(tmp)) }()
	inputsDir := filepath.Join(tmp, "inputs")
	inputs, err := prepareInputs(ctx, inputsDir, opts.inputs)
	if err != nil {
		return box, err
	}
	bundle := filepath.Join(tmp, "project.bundle")
	args := []string{"--name", name, "--label", label}
	// A name can be reused between create and the first lookup by name.
	var launch string
	if len(inputs) > 0 {
		launch = rand.Text()
		args = append(args, "--label", "hbox-launch="+launch)
	}
	source := "HEAD"
	var base, snapshot string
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

		if opts.dirty {
			snapshot, err = prepareSnapshot(ctx, opts, tmp)
			if err != nil {
				return box, err
			}
		}
		// Use the pinned ref as the bundle source. A raw commit ID cannot
		// advertise a ref, and a hand-written HEAD fails with reftable.
		if snapshot != "" {
			source = "refs/hbox-base/" + name
			if err := execute(command("git", "update-ref", "--no-deref", source, snapshot, "")); err != nil {
				return box, fmt.Errorf("cannot reserve %s. Check hbox status %s before retrying or choose another name: %w",
					source, name, err)
			}
			defer func() {
				if snapshot != "" {
					reportCleanup(deleteSnapshot(source, snapshot))
				}
			}()
		}
		if err := execute(git("bundle", "create", bundle, source, "--")); err != nil {
			return box, err
		}
		base, err = bundleRef(git("bundle", "list-heads", bundle), source)
		if err != nil {
			return box, err
		}
		if snapshot != "" {
			if base != snapshot {
				return box, errors.New("bundle tip does not match snapshot")
			}
			args = append(args, "--label", "hbox-dirty=true")
			fmt.Printf("Sending snapshot %s of the entire worktree %q and its reachable history to %s on %s. Changes from HEAD:\n", base, opts.root, name, gw)
			if err := execute(git("diff-tree", "--no-relative", "--no-commit-id", "-r", "--name-status", base+"^", base)); err != nil {
				return box, err
			}
			fmt.Fprintln(os.Stderr, "Local changes include non-ignored new files. Files and history may contain secrets.")
		} else if changed {
			fmt.Fprintln(os.Stderr, "Sending HEAD without local changes (staged, unstaged and untracked).")
			if !opts.dirty {
				fmt.Fprintln(os.Stderr, "Use --dirty to send files as they are on disk.")
				fmt.Fprintln(os.Stderr, "Staged versions may differ.")
			}
		}
		if opts.repo == "" {
			if snapshot == "" {
				fmt.Printf("Sending %q HEAD %s and all reachable history (including deleted files) to %s on %s.\n",
					opts.root, base, name, gw)
			}
			if opts.key != "" {
				args = append(args, "--label", "hbox-project="+opts.key)
			} else {
				fmt.Fprintln(os.Stderr, "Git directory creation time unavailable. Use explicit sandbox names to return.")
			}
		} else {
			fmt.Printf("Sending committed history through %s to %s on %s\n", base, name, gw)
		}
		bundleInfo, err := os.Stat(bundle)
		if err != nil {
			return box, err
		}
		fmt.Printf("Git bundle: %d bytes.\n", bundleInfo.Size())
		args = append(args, "--label", "hbox-base="+base)
	}
	id, err := accountID()
	if err != nil {
		return box, err
	}
	if opts.variant == "" {
		ref := cmp.Or(opts.image, defaultImage)
		image, err = output(commandContext(ctx, "skopeo", "inspect", "--no-tags",
			"--format", "{{.Name}}@{{.Digest}}", "docker://"+ref))
		if err != nil {
			return box, err
		}
	}
	path := filepath.Join(tmp, "policy.yaml")
	if err := os.WriteFile(path, policy, 0600); err != nil {
		return box, err
	}
	sizeName := cmp.Or(opts.size, "M")
	size := sizes[sizeName]
	fmt.Printf("Requesting %s (CPU %s, memory %s) with image %s.\n", sizeName, size.cpu, size.memory, image)
	args = append(args, "--from", image, "--cpu", size.cpu, "--memory", size.memory, "--detach",
		"--no-auto-providers", "--provider", "codex-chatgpt", "--env", "CODEX_HOME=/sandbox/.codex",
		"--env", "SQLITE_TMPDIR=/tmp", "--env-from", "CODEX_ACCOUNT_ID", "--policy", path, "--", "/usr/bin/sleep", "infinity")
	cmd := gw.sandbox(ctx, "create", args...)
	cmd.Env = append(os.Environ(), "CODEX_ACCOUNT_ID="+id)
	err = execute(cmd)
	// A failed create may still have reached the gateway.
	if snapshot != "" && cmd.Process != nil {
		if err != nil && ctx.Err() == nil {
			// A different base under this name confirms a collision.
			existing, lookupErr := gw.managed(ctx, name)
			if lookupErr == nil && (existing.Labels["hbox-base"] != snapshot ||
				(opts.key != "" && existing.Labels["hbox-project"] != "" && existing.Labels["hbox-project"] != opts.key)) {
				return box, err
			}
			err = fmt.Errorf("creation uncertain. Check hbox status %s before retrying: %w", name, err)
		}
		fmt.Printf("Keeping snapshot %s at %s until destroy.\n", snapshot, source)
		snapshot = "" // Cancel the deferred rollback.
	}
	if err != nil {
		return box, err
	}
	box, err = gw.managed(ctx, name)
	if err != nil {
		return box, err
	}
	if box.ID == "" {
		return box, fmt.Errorf("%s: missing sandbox ID", name)
	}
	if len(inputs) > 0 {
		if box.Labels["hbox-launch"] != launch {
			return box, fmt.Errorf("%s: Sandbox changed before transfer. Upload cancelled", name)
		}
		// Interrupts preserve the signal exit code without printing a transfer error.
		fmt.Printf("Transfer target: %s on %s (ID %s).\n", name, gw, box.ID)
	}
	if !opts.empty {
		if box.Labels["hbox-base"] != base || box.Labels["hbox-project"] != opts.key {
			return box, fmt.Errorf("%s: sandbox base does not match the project bundle, upload cancelled", name)
		}
		if len(inputs) == 0 {
			fmt.Printf("If setup fails, inspect with hbox shell %s before retrying.\n", name)
		}
		if err := gw.uploadProject(ctx, name, bundle, source); err != nil {
			return box, err
		}
	}
	if len(inputs) > 0 {
		if err := gw.uploadInputs(ctx, name, box.ID, inputsDir, inputs); err != nil {
			return box, fmt.Errorf("input transfer to %s (ID %s) failed: %w", name, box.ID, err)
		}
	}
	return box, nil
}

func (gw gateway) uploadProject(ctx context.Context, name, bundle, source string) error {
	if err := execute(gw.sandbox(ctx, "upload", "--no-git-ignore", name, bundle, "/sandbox/project.bundle")); err != nil {
		return err
	}
	return execute(gw.remote(ctx, name, "bash", "-ec", `
export GIT_NO_REPLACE_OBJECTS=1
git init -q -b work /sandbox/work
cd /sandbox/work
git fetch -q /sandbox/project.bundle "$1"
git checkout -q -B work FETCH_HEAD
git config user.name Codex
git config user.email codex@hbox.invalid
rm /sandbox/project.bundle
`, "setup", source))
}

func bundleRef(cmd *exec.Cmd, ref string) (string, error) {
	cmd.Args = append(cmd.Args, ref)
	line, err := output(cmd)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[1] != ref || !commitID.MatchString(fields[0]) {
		return "", fmt.Errorf("expected a single %s in the bundle", ref)
	}
	return fields[0], nil
}

func collectCollision(dir, name string, project bool) error {
	if !project {
		return fmt.Errorf("%s already exists. Use --into with a new directory for the archive", dir)
	}
	return fmt.Errorf("%s already exists. If this is your earlier copy, run hbox collect %s inside it. "+
		"Otherwise use --into with a new directory", dir, name)
}

// A missing base is expected for --empty. A damaged Git launch must never
// silently expand the transfer to ignored files and Git metadata.
func (box sandboxInfo) validateCollection() error {
	base, project := box.Labels["hbox-base"]
	if !project {
		_, local := box.Labels["hbox-project"]
		_, dirty := box.Labels["hbox-dirty"]
		if local || dirty {
			return errors.New("missing sandbox base commit for project")
		}
	} else if !commitID.MatchString(base) {
		return errors.New("invalid sandbox base commit")
	}
	if box.ID == "" {
		return errors.New("missing sandbox ID")
	}
	return nil
}

func (gw gateway) collect(ctx context.Context, name string, box sandboxInfo, into string, overrides []string) error {
	base, project := box.Labels["hbox-base"]
	if into == "" {
		outside, err := outsideRepository(ctx)
		if err != nil {
			return err
		}
		if outside {
			into = name
		} else if !project {
			return fmt.Errorf("inside Git, use hbox collect %s --into NEW-DIR for work.tar", name)
		}
	}
	var dir string
	create := into != ""
	var collision error
	if create {
		into = filepath.Clean(into)
		collision = collectCollision(into, name, project)
		if _, err := os.Lstat(into); err == nil {
			return collision
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		var err error
		dir, err = os.MkdirTemp(filepath.Dir(into), ".hbox-*")
		if err != nil {
			return err
		}
		defer func() { reportCleanup(os.RemoveAll(dir)) }()
		if !project {
			if err := gw.collectArchive(ctx, name, box.ID, dir); err != nil {
				return err
			}
			if err := publishCollection(ctx, dir, into, collision); err != nil {
				return err
			}
			fmt.Println("Saved archive:", filepath.Join(into, "work.tar"))
			return nil
		}
	} else {
		if err := execute(commandContext(ctx, "git", "cat-file", "-e", base+"^{commit}")); err != nil {
			hint := "Try hbox collect " + name + " --into ./review with a new directory"
			return fmt.Errorf("cannot verify base %s in this repository: %w. %s", base, err, hint)
		}
	}
	f, err := os.CreateTemp("", "hbox-*.bundle")
	if err != nil {
		return err
	}
	defer func() { reportCleanup(os.Remove(f.Name())) }()
	cmd := gw.remote(ctx, name, "bash", "-ec", verifyCheckout+`
set -o pipefail
worktrees=$(git worktree list --porcelain)
if [[ $worktrees == *$'\nworktree '* ]]; then
    echo "Collect skips other worktrees. Run git worktree list in /sandbox/work and save required files before deletion." >&2
fi
sparse=$(git config --bool --default=false core.sparseCheckout)
if [[ $sparse == true ]]; then
    echo "Cannot collect from a sparse checkout." >&2
    exit 1
fi
original=$(git rev-parse "$head^{tree}")
gitdir=$(git rev-parse --absolute-git-dir)
common=$(git rev-parse --path-format=absolute --git-common-dir)
# Like --dirty, never let add -A stage Git metadata as project files.
for dir in "$gitdir" "$common"; do
    case "$dir" in
        "$PWD/.git"|"$PWD/.git/"*) ;;
        "$PWD"|"$PWD/"*)
            echo "Cannot collect Git metadata inside the worktree outside .git." >&2
            exit 1;;
    esac
done
tmp=$(mktemp -d "$common/hbox-XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT

# As for --dirty, preserve tracked paths without trusting cached file data.
git ls-files --stage -z | GIT_INDEX_FILE="$tmp/index" git -c core.ignoreStat=false update-index -z --index-info
export GIT_INDEX_FILE="$tmp/index"
staged=$(git write-tree)
git add -A
tree=$(git write-tree)
if [[ $staged != "$original" && $staged != "$tree" ]]; then
    echo "Collect uses files on disk. Check staged changes in the sandbox before deleting it." >&2
fi
baseTree=$(git rev-parse "$1^{tree}")
if [[ $tree == "$baseTree" ]]; then
    if ! git merge-base --is-ancestor "$1" "$head"; then
        echo "git merge-base failed to verify sandbox history." >&2
        exit 1
    fi
    echo "No changes to collect." >&2
    exit 1
fi
if [[ $tree != "$original" ]]; then
    # Stable identity and date make retries of the same snapshot reuse its ref.
    date=$(git log -1 --format=%ct "$head")
    export GIT_AUTHOR_DATE="@$date +0000" GIT_COMMITTER_DATE="@$date +0000"
    export GIT_AUTHOR_NAME=hbox GIT_COMMITTER_NAME=hbox
    export GIT_AUTHOR_EMAIL=hbox@hbox.invalid GIT_COMMITTER_EMAIL=hbox@hbox.invalid
    head=$(git commit-tree "$tree" -p "$head" -m "hbox worktree snapshot")
fi
# Ask Git to store HEAD privately, sharing only the object database.
objects=$(git rev-parse --path-format=absolute --git-path objects)
unset GIT_WORK_TREE GIT_COMMON_DIR
export GIT_DIR="$tmp/pack.git"
git init -q --bare --template= --object-format=sha1
export GIT_OBJECT_DIRECTORY="$objects"
git update-ref --no-deref HEAD "$head"
if [[ "$2" == true ]]; then
    git bundle create - HEAD
else
    git bundle create - HEAD "^$1"
fi
`, "collect", base, fmt.Sprint(create))
	cmd.Stdout = f
	err = execute(cmd)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	// Exec targets a name. Confirm the session before importing its bundle.
	if err := gw.checkSandbox(ctx, name, box.ID); err != nil {
		return err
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
	if create {
		if err := execute(git("init", "-q", "--object-format=sha1")); err != nil {
			return err
		}
	}
	// Never check out the agent's changes or accept remote ref names.
	tip, err := bundleRef(git("bundle", "unbundle", bundle), "HEAD")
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
	gitPrefix := "git"
	if create {
		// The bundle contains LFS pointers, without a remote or external objects.
		checkout := git("switch", "-q", "--detach", base)
		checkout.Env = append(checkout.Environ(), "GIT_LFS_SKIP_SMUDGE=1")
		if err := execute(checkout); err != nil {
			return err
		}
		if err := publishCollection(ctx, dir, into, collision); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Saved review copy in", into)
		// The user's shell still exports the original repository overrides.
		var prefix string
		if len(overrides) != 0 {
			prefix = "env -u " + strings.Join(overrides, " -u ") + " "
		}
		gitPrefix = prefix + "git -C '" + strings.ReplaceAll(into, "'", "'\\''") + "'"
	}
	fmt.Printf("Review with: %s --no-replace-objects diff %s %s\n", gitPrefix, base, review)
	return nil
}

func publishCollection(ctx context.Context, dir, into string, collision error) error {
	// os.Rename can replace an empty directory created after its last check.
	// Publish without replacing the destination or moving inside it.
	if err := execute(commandContext(ctx, "mv", "-nT", "--", dir, into)); err != nil {
		if _, statErr := os.Lstat(into); statErr == nil {
			return collision
		}
		return err
	}
	// GNU mv -n can report success when it skipped the move.
	if _, err := os.Lstat(dir); err == nil {
		return collision
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
