package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

const oldTarget = "openshell sandbox exec -g dev-west --workspace default -n demo --no-tty --no-login-shell -- /bin/sh -c"
const previousTarget = "env -u OPENSHELL_GATEWAY_ENDPOINT " + oldTarget
const viaTarget = "env -u OPENSHELL_GATEWAY -u OPENSHELL_GATEWAY_ENDPOINT -u OPENSHELL_GATEWAY_INSECURE " + oldTarget

func setupMachine(t *fixture) {
	t.Helper()
	t.env["TARGET"] = viaTarget
	tool(t, "herdr-core", `case "$*" in
 "machine ls") printf '{"machines":[{"name":"hbox-demo","temporary":true,"via":true,"target":"%s"}]}' "$TARGET";;
 "machine rm hbox-demo") touch removed;;
 "machine add "*) ;;
 *) exit 99;;
esac`)
}

func TestMachine(test *testing.T) {
	t := setup(test)
	setupMachine(t)
	t.useProcess()
	for _, target := range []string{oldTarget, previousTarget, viaTarget, strings.Replace(viaTarget, "dev-west", "other", 1)} {
		t.Setenv("TARGET", target)
		put(t, "calls", "")
		err := testGateway.machine("demo", false)
		calls := read(t, "calls")
		if target == oldTarget || target == previousTarget {
			if err != nil {
				t.Fatal(err)
			}
			contains(t, calls, "machine rm hbox-demo\nherdr-core machine add --temp --name hbox-demo --via "+viaTarget)
		} else {
			check(t, calls, "herdr-core machine ls\n")
			if (err == nil) != (target == viaTarget) {
				t.Fatalf("%s: %v", target, err)
			}
		}
	}
}

func TestShellExec(test *testing.T) {
	test.Parallel()
	t := setup(test)
	tool(t, "openshell", `case "$*" in
 *"sandbox get"*) echo "$BOX";;
 *"mkdir -p /sandbox/work"*) ;;
 *"hc ls"*) echo '{"terminals":[]}';;
 *) exit 99;;
esac`)
	tool(t, "herdr-core", `case "$*" in
 "machine ls") echo '{"machines":[]}';;
 "machine add"*|run*) ;;
 "attach hbox-demo/shell") flock -n "$HOME/.local/state/hbox/lock" true; echo attached; exit 23;;
 *) exit 97;;
esac`)
	out, _ := cli(t, "", 23, "shell", "demo")
	check(t, out, "attached\n")
	calls := read(t, "calls")
	contains(t, calls, "--via "+viaTarget, "--name shell -- bash -i\n")
	excludes(t, calls, "CODEX_AUTH_ACCESS_TOKEN", "sheprd", "--name codex")
}

func TestOperationLock(test *testing.T) {
	test.Parallel()
	t := setup(test)

	// Locking $HOME must not block hbox.
	homeDir, err := os.Open(t.home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := homeDir.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := syscall.Flock(int(homeDir.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	cli(t, "demo\n", 0, "destroy", "demo")
	put(t, "calls", "")

	// Locking the dedicated state lockfile blocks mutating operations.
	lockPath := filepath.Join(t.home, ".local", "state", "hbox", "lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		t.Fatal(err)
	}
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lockFile.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	// Processes sharing ~/.ssh/config must contend even with different XDG settings.
	for _, state := range []string{t.env["XDG_STATE_HOME"], "", filepath.Join(t.home, "other")} {
		t.env["XDG_STATE_HOME"] = state
		_, stderr := cli(t, "demo\n", 1, "destroy", "demo")
		contains(t, stderr, "in progress")
	}
	check(t, read(t, "calls"), "")
	t.env["BOX"] = strings.Replace(managedBox, "Ready", "Starting", 1)
	out, _ := cli(t, "", 0, "status", "demo")
	check(t, out, "demo Starting\n")
}

func TestDestroyReleasesLockWhileWaitingForConfirmation(test *testing.T) {
	test.Parallel()
	test.Run("original lock", func(t *testing.T) { checkDestroyContention(t, false) })
	test.Run("replaced lock", func(t *testing.T) { checkDestroyContention(t, true) })
}

func checkDestroyContention(test *testing.T, replace bool) {
	test.Helper()
	t := setup(test)
	cmd := cliCommand(t, "destroy", "demo")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		_ = stdin.Close()
		if !waited {
			_ = cmd.Wait()
		}
	}()

	// Wait until the confirmation prompt has been printed.
	buf := make([]byte, 256)
	var prompted string
	for !strings.Contains(prompted, "to confirm:") {
		n, err := stdout.Read(buf)
		if n > 0 {
			prompted += string(buf[:n])
		}
		if err != nil {
			t.Fatalf("read prompt (%q): %v", prompted, err)
		}
	}

	// A state directory cleanup may remove the lock while the prompt is open.
	lockPath := filepath.Join(t.home, ".local", "state", "hbox", "lock")
	if replace {
		if err := os.Remove(lockPath); err != nil {
			t.Fatal(err)
		}
	}
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lockFile.Close() }()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lock held while waiting for destroy confirmation: %v", err)
	}

	if _, err := stdin.Write([]byte("demo\n")); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	waited = true
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected destroy to fail when lock was acquired during confirmation")
	}
	contains(t, stderr.String(), "in progress")
	excludes(t, read(t, "calls"), "delete")
}

func setupGUI(test *testing.T) *fixture {
	test.Helper()
	t := setup(test)
	t.env["HOST"] = "ssh:" + key
	t.env["BOX"] = strings.Replace(managedBox, "one", uid, 1)
	t.env["HC_TERMINAL_ID"] = "stale"
	t.env["HERDR_PANE_ID"] = "stale"
	t.env["MODE"] = "new"
	t.env["BASH_INFO"] = `{"argv":["/bin/bash"],"state":"live","pid":5}`
	tool(t, "openshell", `case "$*" in
 *"sandbox create"*) touch created;;
 *"sandbox get"*) echo "$BOX";;
 *"ssh-config"*) `+sshConfig+`;;
 *"mkdir -p /sandbox/work") ;;
 *"hc ls"*)
    if [[ ! -f "$HOME/codex.args" && ("$MODE" == new || "$MODE" == "host failed" || "$MODE" == "no window") ]]; then echo '{"terminals":[]}'
    elif [[ "$MODE" == finished && "$*" == *" --all" ]]; then echo '{"terminals":[{"name":"codex","address":"t7","state":"finished","exit_code":7}]}'
    elif [[ "$MODE" == finished ]]; then echo '{"terminals":[]}'
    elif [[ "$MODE" == unnamed ]]; then echo '{"terminals":[{"name":null,"state":"live"}]}'
    else echo '{"terminals":[{"name":"codex","address":"t7","state":"live"},{"name":"shell","state":"live"}]}'; fi;;
 *CODEX_AUTH_ACCESS_TOKEN*) ;;
 *) exit 99;;
esac`)
	tool(t, "herdr-core", `
agent() {
    printf '{"status":{"app":"codex","kind":"agent","state":"done"},"foreground":{"argv":["%s","attach","%s"]}}' "$1" "$2"
}
case "$*" in
 "machine ls") echo '{"machines":[]}';;
 "machine add"*) ;;
 run*)
   if [[ "$*" == *" --name codex -- "* ]]; then
     while [[ "$1" != codex || "$2" != --no-daemon ]]; do shift; done
     printf '%s\0' "$@" >> "$HOME/codex.args"
   elif [[ "$*" == *" --name shell -- "* ]]; then
     exit "${SHELL_EXIT:-0}"
   fi;;
 "get hbox-demo/t1") touch queried; exit 9;;
 "get hbox-demo/t2") agent /usr/bin/hc codex;;
 "get hbox-demo/t3")
    if [[ ! -f sent ]]; then echo "$BASH_INFO"
    elif [[ "$MODE" == unconfirmed ]]; then
      if [[ -f queried ]]; then exit 8; fi
      touch queried; agent hc shell
    else echo '{"foreground":{"argv":["bash","-c","script","hbox-view","t7"]}}'; fi;;
 "send hbox-demo/t3 bash -c "*" hbox-view t7")
    # Typing in the focused tab leaves Bash's foreground process unchanged.
    if [[ -f focused ]]; then echo "would submit: yw$3" >&2; exit 96; fi
    touch sent;;
 *) exit 97;;
esac`)
	tool(t, "sheprd", `
[[ -z "${HC_TERMINAL_ID+x}${HERDR_PANE_ID+x}" ]]
[[ "$*" == "window list --json" || "$*" == *" --window 1000000 --json" ]]
tab() { printf '{"host":"%s","kind":"core_terminal","location":"t%s","workspace":"%s","id":%s}' "$HOST" "$1" "$2" "900719925474099$1"; }
case "$1 $2" in
 "window list")
    if [[ -f created ]]; then echo '[{"active":true,"id":2}]'
    else echo '[{"active":false,"id":2},{"active":true,"id":1000000}]'; fi;;
 "host list") printf '[{"id":"%s","status":"online"}]' "$HOST";;
 "host select") [[ "$3" == "$HOST" ]]; echo null;;
 "tab list")
   echo '['
   if [[ "$MODE" == disappears || "$MODE" == stays ]]; then
     if [[ ! -f queried || "$MODE" == stays ]]; then tab 1 other; echo ,; fi
     tab 2 other
   elif [[ -f space ]]; then
     tab 3 mine
     if [[ -f second ]]; then echo ,; tab 4 mine; fi
   fi
   echo ']';;
 "space create")
    touch space
    if [[ "$*" != *" --no-focus "* ]]; then touch focused; fi
    printf '{"host":"%s","workspace":"mine","pane":"core@36:%s:t3"}' "$HOST" "$HOST";;
 "run new_core_terminal") [[ -f focused ]]; touch second; echo null;;
 "tab focus")
    if [[ "$3" == 9007199254740993 ]]; then touch focused; fi
    echo null;;
 *) exit 98;;
esac`)
	return t
}

func TestAttachExisting(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"disappears", "stays"} {
		t := setupGUI(test)
		t.env["MODE"] = mode
		if mode == "disappears" {
			_, stderr := cli(t, "", 0, "attach", "demo")
			excludes(t, stderr, "new Codex process")
			contains(t, read(t, "calls"), "sheprd tab focus 9007199254740992 --window 1000000")
		} else {
			_, stderr := cli(t, "", 1, "attach", "demo")
			contains(t, stderr, "herdr-core get failed (9)")
			excludes(t, read(t, "calls"), "tab focus")
		}
		excludes(t, read(t, "calls"), "herdr-core send", "herdr-core run", "space create")
	}
}

func TestSpawnKeepsWindow(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	_, stderr := cli(t, "", 0, "spawn", "--empty", "demo")
	contains(t, stderr, "new Codex process")
	calls := read(t, "calls")
	if strings.Count(calls, "openshell gateway list") != 1 {
		t.Fatal(calls)
	}
	contains(t, calls, "--via "+viaTarget, "sandbox ssh-config -g dev-west --workspace default demo")
	contains(t, read(t, entry), "ssh-proxy --gateway-name dev-west --name demo --workspace default")
	contains(t, calls, "--name codex -- codex --no-daemon --approve-for-me\n",
		"--name shell -- bash -i\n", "herdr-core send hbox-demo/t3 bash -c", "hbox-view t7", "sheprd run new_core_terminal")
	if strings.Count(calls, "herdr-core send") != 1 || !strings.HasSuffix(calls, "sheprd tab focus 9007199254740993 --window 1000000 --json\n") {
		t.Fatal(calls)
	}
}

func TestSpawnTask(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	task := "--help 'zrób' \"test\" $HOME $(touch unexpected)\nDrugi wiersz."
	out, stderr := cli(t, "", 0, "spawn", "--empty", "demo", "--", task)
	checkMessage(t, task)
	absent(t, "unexpected")
	excludes(t, out+stderr, task)
	contains(t, read(t, "calls"), "sheprd tab focus")
	// Refocus the original window before reconnecting.
	if err := os.Remove(t.path("created")); err != nil {
		t.Fatal(err)
	}
	put(t, "calls", "")
	t.env["MODE"] = "disappears"
	cli(t, "", 0, "attach", "demo")
	excludes(t, read(t, "calls"), "herdr-core run", task)
}

func TestNamedPrompt(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	const prompt = "Review src/foo.go: don't edit it."
	out, _ := cli(t, "", 0, "spawn", "--empty", "demo", prompt)
	contains(t, out, "hbox status demo", "hbox attach demo")
	checkMessage(t, prompt)
	contains(t, read(t, "calls"), "sheprd tab focus", "herdr-core send", "--name shell")
}

func TestShellFailureAfterPrompt(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	t.env["SHELL_EXIT"] = "7"
	out, msg := cli(t, "", 0, "spawn", "--empty", "demo", "review")
	checkMessage(t, "review")
	contains(t, out, "Codex started on demo")
	contains(t, msg, "herdr-core run failed (7)", "hbox shell demo")
	contains(t, read(t, "calls"), "sheprd tab focus")

	// Starting Bash explicitly still fails if the terminal cannot start.
	t = setupGUI(test)
	t.env["SHELL_EXIT"] = "7"
	_, msg = cli(t, "", 1, "shell", "demo")
	contains(t, msg, "herdr-core run failed (7)")
}

func TestUnresponsiveWindow(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	tool(t, "sheprd", "exec sleep 4")
	out, msg := cli(t, "", 0, "spawn", "--empty", "demo", "run once")
	contains(t, out, "Codex started on demo")
	contains(t, msg, "timed out", "hbox attach demo")
}

func TestOpenFailureKeepsTask(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"no window", "host failed"} {
		test.Run(mode, func(test *testing.T) {
			t := setupGUI(test)
			tool(t, "sheprd", `if [[ "$1" == window && "$MODE" == "host failed" ]]; then echo '[{"id":1}]'; exit; fi
echo '{"error":{"message":"No GUI"}}'; exit 3`)
			t.env["MODE"] = mode
			out, msg := cli(t, "", 0, "spawn", "--empty", "demo", "only once")
			contains(t, out, "hbox status demo", "hbox attach demo")
			contains(t, msg, "No GUI", "hbox shell demo")
			calls := read(t, "calls")
			if strings.Count(calls, "only once") != 1 {
				t.Fatal(calls)
			}
			excludes(t, calls, "sandbox delete")
		})
	}
}

func TestAttachMissing(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	_, msg := cli(t, "", 1, "attach", "demo")
	contains(t, msg, "hbox status demo", "hbox shell demo")
	excludes(t, read(t, "calls"), "herdr-core run", "herdr-core send", "space create", "CODEX_AUTH_ACCESS_TOKEN")
}

func TestAttachFinished(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	t.env["MODE"] = "finished"
	cli(t, "", 0, "attach", "demo")
	cli(t, "", 0, "attach", "demo")
	calls := read(t, "calls")
	contains(t, calls, "hc ls --json --all", "hbox-view t7", "sheprd tab focus")
	excludes(t, calls, "herdr-core run", "CODEX_AUTH_ACCESS_TOKEN")
	if strings.Count(calls, "space create") != 1 || strings.Count(calls, "herdr-core send") != 1 {
		t.Fatal(calls)
	}
}

func TestAttachBusy(test *testing.T) {
	test.Parallel()
	for _, info := range []string{
		`{"argv":["/bin/bash"],"state":"live","pid":5,"foreground":{"pid":6}}`,
		`{"argv":["/bin/bash"],"state":"live","foreground":{"argv":["vim","draft.txt"]}}`,
	} {
		t := setupGUI(test)
		t.env["MODE"] = "busy"
		t.env["BASH_INFO"] = info
		_, stderr := cli(t, "", 1, "attach", "demo")
		contains(t, stderr, "fresh remote Bash")
		excludes(t, read(t, "calls"), "herdr-core send")
	}
}

func TestAttachUnconfirmed(test *testing.T) {
	test.Parallel()
	t := setupGUI(test)
	t.env["MODE"] = "unconfirmed"
	_, stderr := cli(t, "", 1, "attach", "demo")
	contains(t, stderr, "herdr-core get failed (8)")
	calls := read(t, "calls")
	excludes(t, calls, "tab focus", "run new_core_terminal")
	if strings.Count(calls, "herdr-core send") != 1 {
		t.Fatal("expected one send")
	}
}

func TestAttachmentTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bash := terminal{Argv: []string{"/bin/bash"}, State: "live", PID: 5}
		start := time.Now()
		err := waitFor("Codex attachment timed out", func(context.Context) (bool, error) {
			return bash.attached("t7"), nil
		})
		if err == nil || err.Error() != "Codex attachment timed out" || time.Since(start) < 20*time.Second {
			t.Fatalf("unattached Bash after %s: %v", time.Since(start), err)
		}
	})
}

func TestLateAttachment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		err := waitFor("too late", func(context.Context) (bool, error) {
			time.Sleep(21 * time.Second)
			return true, nil
		})
		if err == nil || err.Error() != "too late" {
			t.Fatalf("accepted late attachment: %v", err)
		}
	})
}

func TestExpiredReadinessProbes(test *testing.T) {
	t := setupGUI(test)
	t.useProcess()
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()

	w := window("1000000")
	host := "ssh:" + key
	hostErr := w.call(ctx, nil, "host", "list")
	_, tabsErr := w.tabs(ctx, host)
	_, infoErr := info(ctx, "hbox-demo/t2")
	_, terminalsErr := testGateway.terminals(ctx, "demo")
	for _, err := range []error{hostErr, tabsErr, infoErr, terminalsErr} {
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected expired probe, got %v", err)
		}
	}
	check(t, read(t, "calls"), "")
}

func checkMessage(t *fixture, task string) {
	t.Helper()
	check(t, read(t, t.home+"/codex.args"), "codex\x00--no-daemon\x00--approve-for-me\x00--\x00"+task+"\x00")
}

func TestMessageWithExistingTerminal(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"stays", "unnamed", "finished"} {
		test.Run(mode, func(test *testing.T) {
			t := setupGUI(test)
			t.env["MODE"] = mode
			_, stderr := cli(t, "", 1, "spawn", "--empty", "demo", "private task")
			contains(t, stderr, "terminal")
			excludes(t, read(t, "calls"), "private task", "herdr-core run", "herdr-core send")
		})
	}
}

func TestViewResult(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"finished", "exits during attach", "detached", "history missing", "invalid state"} {
		test.Run(mode, func(test *testing.T) {
			t := setup(test)
			t.env["MODE"] = mode
			tool(t, "hc", `case "$*" in
 "get t7")
   if [[ "$MODE" == "invalid state" ]]; then echo '{}'
   elif [[ "$MODE" == detached || ( "$MODE" == "exits during attach" && ! -f ended ) ]]; then
     echo '{"state":"live"}'
   else echo '{"state":"finished","exit_code":7}'; fi;;
 "attach --history 1000 t7") touch ended; [[ "$MODE" == detached ]] || exit 11;;
 "read t7 --lines 1000")
   [[ "$MODE" != "history missing" ]] || exit 3
   echo 'saved task output';;
 *) exit 99;;
esac`)
			tool(t, "codex", `echo "continuing $*"`)
			cmd := t.command(".", "bash", "-c", viewScript, "hbox-view", "t7")
			cmd.Stdin = strings.NewReader("\n")
			out, err := cmd.CombinedOutput()
			if mode == "invalid state" {
				if err == nil {
					t.Fatal("invalid state treated as finished")
				}
				excludes(t, string(out), "Codex finished")
				return
			}
			if mode == "history missing" {
				if err == nil {
					t.Fatal("missing history reported as success")
				}
				contains(t, string(out), "history")
				excludes(t, read(t, "calls"), "codex ")
				return
			}
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if mode == "detached" {
				excludes(t, string(out), "finished", "saved task output")
				return
			}
			contains(t, string(out), "saved task output", "Codex finished (exit 7)")
			excludes(t, read(t, "calls"), "codex ")
		})
	}
}

func TestHerdrEnvironment(test *testing.T) {
	test.Parallel()
	for _, action := range []string{"status", "shell", "attach", "spawn"} {
		test.Run(action, func(test *testing.T) {
			t := setupGUI(test)
			// Run the actual remote command against a fresh hc. A first ls
			// without an explicit start loses the supervisor environment.
			tool(t, "openshell", `case "$2" in
 get) echo "$BOX";;
 create) ;;
 ssh-config) `+sshConfig+`;;
 exec)
   while [[ "$1" != -- ]]; do shift; done; shift
   case "$*" in
     *CODEX_AUTH_ACCESS_TOKEN*|*"mkdir -p /sandbox/work"*) exit 0;;
   esac
   export OPENSHELL_SANDBOX=1 NEW_RUNTIME_SETTING="value with spaces"
   export NODE_EXTRA_CA_CERTS="/custom CA/node"
   export SQLITE_TMPDIR=/tmp CODEX_HOME="$HOME/.codex"
   exec "$@";;
 *) exit 99;;
esac`)
			put(t, "hc", `#!/bin/bash
set -eu
case "$*" in
 "server start")
   [[ $OPENSHELL_SANDBOX == 1 && $NEW_RUNTIME_SETTING == "value with spaces" ]]
   [[ $NODE_EXTRA_CA_CERTS == "/custom CA/node" ]]
   [[ $SQLITE_TMPDIR == /tmp && $CODEX_HOME == "$HOME/.codex" ]]
   echo started
   touch "$HOME/started";;
 "ls --json"*)
   [[ -f "$HOME/started" ]] || { echo "implicit start" >&2; exit 31; }
   if [[ "$MODE" == new && ! -f "$HOME/codex.args" ]]; then echo '{"terminals":[]}'
   else echo '{"terminals":[{"name":"codex","address":"t7","state":"live"},{"name":"shell","state":"live"}]}'; fi;;
 *) exit 97;;
esac`)
			if err := os.Chmod(t.path("hc"), 0700); err != nil {
				t.Fatal(err)
			}
			args := []string{action, "demo"}
			if action == "spawn" {
				args = append(args, "--empty")
			} else {
				t.env["MODE"] = "existing"
			}
			if action == "shell" {
				tool(t, "herdr-core", `case "$*" in
 "machine ls") echo '{"machines":[]}';;
 "machine add"*|"attach hbox-demo/shell") ;;
 *) exit 99;;
esac`)
			}
			cli(t, "", 0, args...)
			calls := read(t, "calls")
			if before, _, found := strings.Cut(calls, "herdr-core machine add"); found && !strings.Contains(before, "hc server start") {
				t.Fatal("machine registration can start the core before it inherits CA settings")
			}
		})
	}
}

func TestPrepareAuthWithoutNode(test *testing.T) {
	test.Parallel()
	t := setup(test)
	tool(t, "node", "exit 127")
	t.env["CODEX_AUTH_ACCESS_TOKEN"] = "openshell:resolve:fixture"
	if out, err := t.command(".", "bash", "-eu", "-c", prepareAuth).CombinedOutput(); err != nil {
		t.Fatalf("prepare-auth: %v: %s", err, out)
	}
	info, err := os.Stat(t.path(".codex/auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("auth.json permissions: %v", info.Mode())
	}
	if err := t.command(".", "jq", "-e", `
		.auth_mode == "chatgpt" and
		.tokens.account_id == env.CODEX_ACCOUNT_ID and
		.tokens.access_token == env.CODEX_AUTH_ACCESS_TOKEN and
		(.tokens.id_token | split(".") | length == 3) and
		.tokens.refresh_token == "gateway-managed-refresh-token"
	`, ".codex/auth.json").Run(); err != nil {
		t.Fatalf("unexpected login file: %v", err)
	}
}
