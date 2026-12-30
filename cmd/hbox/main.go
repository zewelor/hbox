// Command hbox manages isolated Codex sessions on the active OpenShell gateway.
package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const newSessionHelp = `New session options for hbox and hbox spawn:
  PROMPT           Send one initial message and keep chatting in Sheprd.
                   Use -- before a prompt starting with a dash or matching a command.
  --dirty          Send the whole local Git worktree including non-ignored new files. Check files and history for secrets.
  --size SIZE      S (0.5 CPU, 1 GiB), M (1 CPU, 2 GiB, default), L (2 CPU, 8 GiB).
  --variant NAME   Use a pinned image from hbox images (default: ` + defaultVariant + `).
  --image REF      Use a custom registry image by tag or digest. Requires skopeo.
                   Choose one of --variant and --image.

Uploads include the original history even when git replace hides commits locally.`

const usage = `usage: hbox [options] [PROMPT] | hbox COMMAND [options]

In a local Git worktree, run hbox to send HEAD and open Codex in Sheprd.
Run hbox again without options to reconnect without uploading. By default only committed
history is sent, including deleted files. Staged, unstaged and untracked changes stay local.

` + newSessionHelp + `

  images [--refresh] [--json]        List available image variants
  list [--names]                     List managed sandboxes
  spawn [options] [--empty | repo] [name [PROMPT]]
                                     Start a separate interactive session
  collect [name] [--into dir]        Review Git changes or save work.tar for --empty
  attach name                        Show live work or saved output in Sheprd
  shell name                         Attach to persistent Bash
  status name                        Show sandbox and terminal state
  destroy [name]                     Confirm by name to delete sandbox, device and disk

Omit the name for collect or destroy when this worktree has one session.
Sandbox commands require exactly one registered OpenShell gateway with HTTPS and mTLS.
Activate it with openshell gateway select NAME. hbox ignores gateway overrides.
New sessions trust /sandbox/work inside the sandbox and try to open Sheprd.
Only trust projects you are willing to run. Use hbox status NAME to check the session.
Switch devices in Sheprd to detach.
Use hbox attach NAME to return. The GUI opens its own Bash in /sandbox/work.
Detach from the separate persistent hbox shell with Ctrl+backslash.
Avoid editing SSH config or Sheprd devices during spawn, attach and destroy.`

// OpenShell 0.1.15's MAX_ROUTABLE_NAME_LEN for one DNS label.
const maxNameLen = 63

// Keep generated fallback names stable across upgrades.
const fallbackNameLen = 19

var namePattern = regexp.MustCompile(`^[a-z]([a-z0-9-]*[a-z0-9])?$`)

func validName(name string) bool {
	return len(name) <= maxNameLen && namePattern.MatchString(name)
}

var errTerminated = errors.New("terminated")

func main() {
	// OPENSHELL_GATEWAY also changes which profile gateway list marks active.
	for _, key := range []string{"OPENSHELL_GATEWAY", "OPENSHELL_GATEWAY_ENDPOINT", "OPENSHELL_GATEWAY_INSECURE"} {
		if err := os.Unsetenv(key); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, errTerminated) {
			os.Exit(143)
		}
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		if _, ok := errors.AsType[gatewayError](err); ok {
			fmt.Fprintln(os.Stderr, "For connection errors check the port-forward and run:",
				proxyEnv+"openshell status")
		}
		fmt.Fprintln(os.Stderr, "hbox:", err)
		os.Exit(1)
	}
}

func usageError(message string) {
	fmt.Fprintln(os.Stderr, strings.SplitN(usage, "\n", 2)[0])
	fmt.Fprintln(os.Stderr, "hbox: error:", message)
	os.Exit(2)
}

// Preserve the original parser's unambiguous long-option abbreviations.
func option(arg, full string) bool {
	return len(arg) > 2 && strings.HasPrefix(full, arg)
}

func run(args []string) error {
	var action string
	if len(args) > 0 {
		switch args[0] {
		case "images", "list", "spawn", "collect", "attach", "shell", "status", "destroy":
			action, args = args[0], args[1:]
		}
	}
	canStart := action == "" || action == "spawn"
	var names, refresh, asJSON, hasName, end bool
	var name, into string
	var spawn spawnOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		flag, inline, hasValue := strings.Cut(arg, "=")
		value := func(previous string) string {
			if previous != "" {
				usageError("duplicate option: " + flag)
			}
			if !hasValue && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				inline = args[i]
			}
			if inline == "" || (flag != "--input" && strings.TrimSpace(inline) == "") {
				usageError(flag + " requires a value")
			}
			return inline
		}
		switch {
		case !end && arg == "--":
			end = true
		case !end && (option(arg, "--help") || arg == "-h"):
			switch action {
			case "":
				fmt.Println(usage)
			case "spawn":
				fmt.Println(`usage: hbox spawn [options] [--empty | repo] [name [PROMPT]]

Send HEAD from the current Git worktree, or specify owner/repo for GitHub,
an HTTPS URL or git@host:path.
name defaults to the repository name or local Git root name.
Specify a name before the first message.

--empty       Start without a project. Collect saves work.tar.
--input FILE  Copy one local regular file to /sandbox/inputs/ before Codex starts.
              Repeat for more files. Use distinct filenames and check for secrets.
              The directory must be new. Mention the input paths in your prompt.

` + newSessionHelp + `

  hbox spawn demo "Review the failing tests."
  hbox spawn --size M owner/repo demo "Fix the tests."`)
			case "collect":
				fmt.Println(`usage: hbox collect [name] [--into dir]

Collect commits and uncommitted work from disk, including deletions and
non-ignored new files. Review against the uploaded base. Wait for edits to finish.
Collection and the printed review command ignore Git replacement refs.
Omit name for this worktree's only session. Outside Git, hbox collect demo
creates ./demo. If it already exists, repeat the command inside your earlier
copy or choose a new directory with --into.
--into  Use a new directory. For Git, check out the uploaded base there.

For --empty, collect NAME saves ./NAME/work.tar without extracting it.
Inside Git, specify --into with a new directory, preferably outside the repo.
The archive includes hidden and ignored files, Git metadata and possible secrets.
Inspect it before extracting anything. Stop all writes before collecting.`)
			case "destroy":
				fmt.Println(`usage: hbox destroy [name]

Omit name for this worktree's only session. Type its name to confirm deletion.`)
			case "images":
				fmt.Println(`usage: hbox images [--refresh] [--json]

List sandbox images for hbox --variant NAME or hbox spawn --variant NAME.
--refresh  Fetch the latest catalog even if a cached copy exists.
--json     Print variant names and descriptions as a JSON array.`)
			case "list":
				fmt.Println("usage: hbox list [-h] [--names]")
			default:
				fmt.Printf("usage: hbox %s [-h] name\n", action)
			}
			return nil
		case !end && action == "images" && arg == "--refresh":
			refresh = true
		case !end && action == "images" && arg == "--json":
			asJSON = true
		case !end && action == "list" && option(arg, "--names"):
			names = true
		case !end && action == "spawn" && option(arg, "--empty"):
			spawn.empty = true
		case !end && action == "spawn" && flag == "--input":
			spawn.inputs = append(spawn.inputs, value(""))
		case !end && canStart && arg == "--dirty":
			spawn.dirty = true
		case !end && canStart && flag == "--variant":
			spawn.variant = value(spawn.variant)
		case !end && canStart && flag == "--image":
			spawn.image = value(spawn.image)
		case !end && canStart && flag == "--size":
			spawn.size = strings.ToUpper(value(spawn.size))
			if _, ok := sizes[spawn.size]; !ok {
				usageError("--size must be S, M or L")
			}
		case !end && action == "collect" && flag == "--into":
			into = value(into)
		case !end && strings.HasPrefix(arg, "-"):
			switch flag {
			case "-m", "--task", "--exec", "-d", "--detach":
				usageError(flag + " was removed. Use hbox [PROMPT] or hbox spawn NAME [PROMPT] for interactive Codex")
			}
			usageError("unexpected option: " + flag + ". See hbox --help")
		case action == "" || (action == "spawn" && hasName):
			if spawn.prompt != "" || strings.TrimSpace(arg) == "" {
				usageError("pass one non-empty PROMPT as a single quoted argument")
			}
			spawn.prompt = arg
		case action == "spawn" && spawn.repo == "" && strings.ContainsAny(arg, "/:"):
			spawn.repo = repositoryURL(arg)
			if spawn.repo == "" {
				usageError("expected owner/repo, https://host/path or git@host:path")
			}
		case action == "list" || action == "images" || hasName:
			usageError("unexpected argument: " + arg)
		default:
			name = arg
			hasName = true
		}
	}
	if action == "images" {
		return listImages(context.Background(), refresh, asJSON)
	}
	if action == "list" {
		gw, err := activeGateway()
		if err != nil {
			return err
		}
		cmd := gw.sandbox(context.Background(), "list", "--selector", label)
		if names {
			cmd.Args = append(cmd.Args, "--names")
		}
		return execute(cmd)
	}
	if spawn.variant != "" && spawn.image != "" {
		usageError("--variant cannot be combined with --image")
	}
	if spawn.dirty && (spawn.empty || spawn.repo != "") {
		usageError("--dirty requires a local project")
	}
	if repo := spawn.repo; repo != "" {
		if spawn.empty {
			usageError("--empty cannot be combined with a repository")
		}
		if !hasName {
			name = strings.ToLower(strings.TrimSuffix(filepath.Base(repo[strings.LastIndex(repo, ":")+1:]), ".git"))
			hasName = true
		}
	}
	infer := !hasName && (action == "" || action == "collect" || action == "destroy")
	if !hasName && !infer && action != "spawn" {
		usageError("a sandbox name is required")
	}
	if hasName && !validName(name) {
		usageError(fmt.Sprintf("Use 1–%d lowercase letters, digits or hyphens, starting with a letter and ending alphanumeric.", maxNameLen))
	}
	if infer || (action == "spawn" && spawn.repo == "" && (!spawn.empty || !hasName)) {
		if err := spawn.local(); err != nil {
			return err
		}
		if infer && spawn.key == "" {
			return errors.New("unknown Git directory creation time. Use hbox spawn NAME or hbox list and an explicit name")
		}
		if !hasName {
			name = strings.ToLower(filepath.Base(spawn.root))
			if !validName(name) {
				if spawn.key == "" {
					usageError("specify a valid sandbox name with hbox spawn NAME")
				}
				name = ("project-" + spawn.key)[:fallbackNameLen]
			}
		}
	}
	var lockFile *os.File
	if action != "status" {
		// Serialize local updates. The descriptor closes on exec into herdr-core.
		var err error
		lockFile, err = acquireOperationLock()
		if err != nil {
			return err
		}
		defer func() { reportCleanup(lockFile.Close()) }()
	}
	gw, err := activeGateway()
	if err != nil {
		return err
	}
	if infer {
		match, err := gw.projectName(spawn.key)
		if err != nil {
			return err
		}
		switch {
		case match == "" && action != "":
			return fmt.Errorf("no session for this worktree. Check hbox list and use hbox %s NAME", action)
		case match == "":
			action = "spawn"
		case action == "" && spawn.dirty:
			return fmt.Errorf("%s already exists. Nothing uploaded. Run hbox to return or hbox spawn NEW-NAME --dirty for a new session", match)
		case action == "" && len(args) > 0:
			return fmt.Errorf("%s already exists. A prompt, --size, --variant and --image require a new session. "+
				"Run hbox to return or hbox spawn NEW-NAME to start another", match)
		default:
			name = match
			if action == "" {
				action = "attach"
			}
		}
	}
	var box sandboxInfo
	var w window
	var windowErr error
	if action != "spawn" {
		box, err = gw.managed(context.Background(), name)
		if err != nil {
			return err
		}
		if infer {
			if err := gw.verifyProject(action, name, box, spawn.key); err != nil {
				return fmt.Errorf("%s: %w. Inspect with hbox status %s or hbox shell %s", name, err, name, name)
			}
		}
	}
	if action == "spawn" || action == "attach" {
		// Remember the user's window before the upload. A missing GUI must
		// not prevent remote work from starting.
		w, windowErr = windowArgs()
	}
	if action == "spawn" || action == "collect" {
		box, err = gw.transfer(action, name, box, spawn, into)
		if err != nil || action == "collect" {
			return err
		}
		fmt.Println("Check with: hbox status", name)
		fmt.Println("Reconnect with: hbox attach", name)
	}
	switch action {
	case "status":
		if box.Phase == "" {
			return fmt.Errorf("missing sandbox phase for %s", name)
		}
		fmt.Println(name, box.Phase)
		if box.Phase == "Error" {
			box.printFailure()
		}
		if box.Phase != "Ready" {
			return nil
		}
		terms, err := gw.terminals(context.Background(), name, "--all")
		if err != nil {
			return err
		}
		for _, key := range []string{"codex", "shell"} {
			state := "missing"
			if term, ok := terms[key]; ok {
				state = cmp.Or(term.Status, term.State)
				if term.State == "finished" {
					state = term.State
					if term.ExitCode != nil {
						state = fmt.Sprintf("finished (exit %d)", *term.ExitCode)
					}
				}
				if state == "" {
					return fmt.Errorf("missing terminal state for %s", key)
				}
			}
			fmt.Println(key, state)
		}
		return nil
	case "destroy":
		return gw.destroy(name, box, lockFile)
	case "shell":
		if err := gw.connect(name, box.ID, nil); err != nil {
			return err
		}
		path, err := exec.LookPath("herdr-core")
		if err != nil {
			return err
		}
		return syscall.Exec(path, []string{"herdr-core", "attach", "hbox-" + name + "/shell"}, os.Environ())
	}
	if action == "spawn" {
		if err := gw.connect(name, box.ID, &spawn); err != nil {
			return err
		}
		fmt.Println("Codex started on", name)
	}
	if windowErr == nil {
		windowErr = w.openDevice(gw, name, box.ID, action == "attach")
	}
	if windowErr != nil {
		err := fmt.Errorf("cannot open Herdr: %w. Check hbox status %s or hbox shell %s", windowErr, name, name)
		if action == "attach" {
			return err
		}
		fmt.Fprintf(os.Stderr, "Warning: %v. Retry hbox attach %s. Do not repeat spawn.\n", err, name)
	}
	return nil
}

func (box sandboxInfo) printFailure() {
	if box.ExitCode != nil {
		fmt.Println("exit_code", *box.ExitCode)
	}
	var failure, termination sandboxCondition
	for _, c := range box.Conditions {
		if c.Type == "Ready" && strings.EqualFold(c.Status, "False") {
			failure = c
		}
		if c.Type == "LastTermination" && strings.EqualFold(c.Status, "True") {
			termination = c
		}
	}
	// A failed restart can retain the previous exit code and LastTermination.
	// Only refine a generic process failure or fill in missing details.
	if box.ExitCode != nil && (failure.Reason == "MainProcessFailed" || (failure.Reason == "" && failure.Message == "")) {
		failure.Reason = cmp.Or(termination.Reason, failure.Reason)
		failure.Message = cmp.Or(termination.Message, failure.Message)
	}
	if failure.Reason != "" {
		fmt.Printf("reason %q\n", failure.Reason)
	}
	message := []rune(strings.Join(strings.Fields(failure.Message), " "))
	if len(message) > 160 {
		message = append(message[:160], '…')
	}
	if len(message) > 0 {
		fmt.Printf("message %q\n", string(message))
	}
}

// Defer exit only while a transfer owns temporary files. Separate signal
// contexts preserve the shell exit code without parsing signal descriptions.
func (gw gateway) transfer(action, name string, box sandboxInfo, spawn spawnOptions, into string) (sandboxInfo, error) {
	term, stopTerm := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stopTerm()
	ctx, stop := signal.NotifyContext(term, os.Interrupt)
	defer stop()

	if action == "collect" {
		if err := box.validateCollection(); err != nil {
			return box, err
		}
	}

	// Git's own list covers repository-local overrides, including the index
	// and object store. Keep them only for operations on the caller's checkout.
	var overrides []string
	_, hasBase := box.Labels["hbox-base"]
	if spawn.repo != "" || (into != "" && hasBase) {
		keys, err := output(commandContext(ctx, "git", "rev-parse", "--local-env-vars"))
		if err != nil {
			return box, err
		}
		for key := range strings.FieldsSeq(keys) {
			if _, set := os.LookupEnv(key); !set {
				continue
			}
			overrides = append(overrides, key)
			if err := os.Unsetenv(key); err != nil {
				return box, err
			}
		}
	}
	var err error
	if action == "spawn" {
		box, err = gw.spawn(ctx, name, spawn)
	} else {
		err = gw.collect(ctx, name, box, into, overrides)
		if err == nil && box.Labels["hbox-dirty"] == "true" {
			fmt.Fprintln(os.Stderr, "A merge can include your local snapshot. To integrate only agent work, select commits after the snapshot.")
		}
	}
	if term.Err() != nil {
		return box, errTerminated
	}
	if ctx.Err() != nil {
		return box, ctx.Err()
	}
	// A child may receive a group signal before hbox does.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		switch exit.Sys().(syscall.WaitStatus).Signal() {
		case syscall.SIGINT:
			return box, context.Canceled
		case syscall.SIGTERM:
			return box, errTerminated
		}
	}
	return box, err
}

func (gw gateway) checkSandbox(ctx context.Context, name, id string) error {
	box, err := gw.managed(ctx, name)
	if err != nil {
		return err
	}
	if id == "" || box.ID != id {
		return fmt.Errorf("%s: Sandbox changed. Aborting", name)
	}
	return nil
}

func acquireOperationLock() (*os.File, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// All processes sharing ~/.ssh/config need the same lock regardless of XDG_STATE_HOME.
	lockPath := filepath.Join(home, ".local", "state", "hbox", "lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		reportCleanup(f.Close())
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another hbox operation is in progress. Retry when it finishes")
		}
		return nil, err
	}
	return f, nil
}

func (gw gateway) destroy(name string, target sandboxInfo, lockFile *os.File) error {
	id := target.ID
	dirty := target.Labels["hbox-dirty"] == "true"
	if dirty {
		fmt.Println("Run destroy from the original repository to remove its local snapshot ref. Review refs will remain.")
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN); err != nil {
		return err
	}
	fmt.Printf("Delete %s on %s and its entire disk? Type %s to confirm: ", name, gw, name)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && answer == "" {
		return err
	}
	if strings.TrimSuffix(strings.TrimSuffix(answer, "\r\n"), "\n") != name {
		return errors.New("cancelled")
	}
	// The lock path may point to a different file after the prompt.
	currentLock, err := acquireOperationLock()
	if err != nil {
		return err
	}
	defer func() { reportCleanup(currentLock.Close()) }()
	if err := gw.checkSandbox(context.Background(), name, id); err != nil {
		return err
	}
	// Keep the sandbox available for recovery if local cleanup fails.
	if _, err := gw.device(name, id, true); err != nil {
		return err
	}
	if err := gw.machine(name, true); err != nil {
		return err
	}
	if err := gw.checkSandbox(context.Background(), name, id); err != nil {
		return err
	}
	if err := execute(gw.sandbox(context.Background(), "delete", name)); err != nil {
		return err
	}
	if dirty {
		base := target.Labels["hbox-base"]
		if !commitID.MatchString(base) {
			return errors.New("sandbox deleted but invalid snapshot ID prevents ref cleanup")
		}
		ref := "refs/hbox-base/" + name
		var local spawnOptions
		err := local.local()
		if err == nil && target.Labels["hbox-project"] != "" && local.key != target.Labels["hbox-project"] {
			err = errors.New("different worktree")
		}
		if err == nil {
			err = deleteSnapshot(ref, base)
		}
		if err != nil {
			return fmt.Errorf("sandbox deleted. In the original repository check the snapshot ref and run git update-ref --no-deref -d %s %s: %w", ref, base, err)
		}
	}
	return nil
}

func reportCleanup(err error) {
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "hbox: cleanup:", err)
	}
}
