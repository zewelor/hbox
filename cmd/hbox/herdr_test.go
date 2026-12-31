package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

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
	// Processes sharing hbox state must contend even with different XDG settings.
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

func setupSession(test *testing.T) *fixture {
	test.Helper()
	t := setup(test)
	t.env["BOX"] = strings.Replace(managedBox, "one", uid, 1)
	t.env["MODE"] = "new"
	tool(t, "openshell", withLaunchLabel+`case "$*" in
 *"sandbox create"*) [[ "$*" == *" --env CODEX_HOME=/sandbox/.codex "* ]];;
 *"sandbox get"*) echo "$BOX";;
 *"ssh-config"*) `+sshConfig+`;;
 *"mkdir -p /sandbox/work") ;;
 *"hc ls"*)
    if [[ "$MODE" == finished && "$*" == *" --all" ]]; then echo '{"terminals":[{"name":"codex","address":"t7","state":"finished","exit_code":7}]}'
    elif [[ "$MODE" == ambiguous ]]; then echo '{"terminals":[{"name":"codex","address":"t7","state":"finished"},{"name":"codex","address":"t9","state":"finished"}]}'
    elif [[ "$MODE" == unnamed ]]; then echo '{"terminals":[{"name":null,"state":"live"}]}'
    elif [[ "$MODE" == existing || "$MODE" == exiting || -f "$HOME/codex.args" ]]; then echo '{"terminals":[{"name":"codex","address":"t7","state":"live"}]}'
    elif [[ -f "$HOME/shell" ]]; then echo '{"terminals":[{"name":"shell","state":"live"}]}'
    else echo '{"terminals":[]}'; fi;;
 *CODEX_AUTH_ACCESS_TOKEN*)
    # Run the real profile setup and login helper with a fake gateway handle.
    export CODEX_HOME="$HOME/sandbox/.codex" CODEX_AUTH_ACCESS_TOKEN=openshell:resolve:fixture
    while [[ "$1" != -- ]]; do shift; done; shift
    set -- "${@//\/sandbox/"$HOME"/sandbox}"
    exec "${@//\/usr\/local\/bin\/codex-setup/"$HOME"/image/codex-setup}";;
 *) exit 99;;
esac`)
	tool(t, "herdr-core", `case "$*" in
 "machine ls") echo '{"machines":[]}';;
 "machine add"*) ;;
 run*" --name codex -- "*)
   while [[ "$1" != -- ]]; do shift; done; shift
   printf '%s\0' "$@" >> "$HOME/codex.args";;
 run*" --name shell -- bash -i")
   touch "$HOME/shell"
   exit "${SHELL_EXIT:-0}";;
 "attach hbox-demo/shell"|"attach --history 1000 hbox-"*"/t7")
   flock -n "$HOME/.local/state/hbox/lock" true
   echo attached
   exit "${ATTACH_EXIT:-0}";;
 "get hbox-demo/t7")
   if [[ "$MODE" == exiting ]]; then echo '{"state":"finished","exit_code":7,"status":{}}'
   else echo '{"state":"live","status":{}}'; fi;;
 "read hbox-demo/t7 --lines 1000") echo 'saved task output';;
 *) exit 97;;
esac`)
	return t
}

func TestShellExec(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	t.env["ATTACH_EXIT"] = "23"
	for range 2 {
		out, _ := cli(t, "", 23, "shell", "demo")
		check(t, out, "attached\n")
	}
	calls := read(t, "calls")
	contains(t, calls, "--name shell -- bash -i\n")
	if strings.Count(calls, "herdr-core run") != 1 {
		t.Fatal(calls)
	}
	excludes(t, calls, "CODEX_AUTH_ACCESS_TOKEN", "codex-setup", "sheprd", "--name codex")
}

func TestShellFailure(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	t.env["SHELL_EXIT"] = "7"
	_, msg := cli(t, "", 1, "shell", "demo")
	contains(t, msg, "herdr-core run failed (7)")
	excludes(t, read(t, "calls"), "herdr-core attach")
}

func TestAttachExisting(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	t.env["MODE"] = "existing"
	t.env["ATTACH_EXIT"] = "23"
	out, _ := cli(t, "", 23, "attach", "demo")
	check(t, out, "attached\n")
	calls := read(t, "calls")
	contains(t, calls, "herdr-core attach --history 1000 hbox-demo/t7\n")
	excludes(t, calls, "sheprd", "herdr-core run", "CODEX_AUTH_ACCESS_TOKEN", "codex-setup")
}

func TestAttachFinished(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	t.env["MODE"] = "finished"
	out, msg := cli(t, "", 0, "attach", "demo")
	contains(t, out, "saved task output")
	contains(t, out+msg, "Codex finished (exit 7)")
	calls := read(t, "calls")
	contains(t, calls, "hc ls --json --all", "herdr-core read hbox-demo/t7 --lines 1000")
	excludes(t, calls, "herdr-core attach", "herdr-core run", "CODEX_AUTH_ACCESS_TOKEN")
}

func TestCodexExitsDuringAttach(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	t.env["MODE"] = "exiting"
	t.env["ATTACH_EXIT"] = "11"
	out, _ := cli(t, "", 0, "attach", "demo")
	contains(t, out, "saved task output", "Codex finished (exit 7)")
	excludes(t, read(t, "calls"), "herdr-core run")
}

func TestAttachMissingOrAmbiguous(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"new", "ambiguous"} {
		test.Run(mode, func(test *testing.T) {
			t := setupSession(test)
			t.env["MODE"] = mode
			_, msg := cli(t, "", 1, "attach", "demo")
			contains(t, msg, "hbox status demo", "hbox shell demo")
			excludes(t, read(t, "calls"), "herdr-core run", "herdr-core attach", "herdr-core read", "CODEX_AUTH_ACCESS_TOKEN")
		})
	}
}

func TestSpawnCodexSetup(test *testing.T) {
	test.Parallel()
	const existing = "model = \"custom\"\n[plugins.\"custom@example\"]\nenabled = false\n"
	for _, tc := range []struct {
		name     string
		config   string
		auth     string
		hasSetup bool
		wantExit int
	}{
		{name: "fresh", hasSetup: true},
		{name: "existing config", hasSetup: true, config: existing},
		{name: "existing login", hasSetup: true, auth: "existing"},
		{name: "image without setup"},
		{name: "setup fails", hasSetup: true, wantExit: 1},
	} {
		test.Run(tc.name, func(test *testing.T) {
			t := setupSession(test)
			const config = "sandbox/.codex/config.toml"
			if tc.config != "" {
				put(t, config, tc.config)
			}
			if tc.auth != "" {
				put(t, "sandbox/.codex/auth.json", tc.auth)
			}
			if tc.hasSetup {
				tool(t, "image/codex-setup", `
[[ "$HOME" == "$PWD/sandbox" && "$CODEX_HOME" == "$HOME/.codex" ]]
[[ $# == 0 && ! -e codex.args ]]
cat "$CODEX_HOME/config.toml" >> setup.calls
if [[ -f fail ]]; then echo "image setup error" >&2; exit 42; fi`)
			}
			if tc.wantExit != 0 {
				put(t, "fail", "")
			}
			out, stderr := cli(t, "", tc.wantExit, "spawn", "--empty", "demo", "review")
			if tc.wantExit != 0 {
				contains(t, stderr, "image setup error", "codex-setup", "hbox shell demo", "hbox spawn")
				excludes(t, out, "hbox attach")
				absent(t, "codex.args")
				absent(t, "sandbox/.codex/auth.json")
			} else {
				checkMessage(t, "review")
			}
			absent(t, ".codex/config.toml")
			if tc.auth != "" {
				check(t, read(t, "sandbox/.codex/auth.json"), tc.auth)
			} else if tc.wantExit == 0 {
				contains(t, read(t, "sandbox/.codex/auth.json"), "openshell:resolve:fixture")
			}
			if tc.config != "" {
				check(t, read(t, config), tc.config)
				absent(t, "setup.calls")
				return
			}
			trust := "[projects.\"" + t.home + "/sandbox/work\"]\ntrust_level = \"trusted\"\n"
			check(t, read(t, config), trust)
			if tc.hasSetup {
				check(t, read(t, "setup.calls"), trust)
			}
		})
	}
}

func TestSpawnBackground(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	_, stderr := cli(t, "", 0, "spawn", "--empty", "demo")
	contains(t, stderr, "new Codex process")
	calls := read(t, "calls")
	if strings.Count(calls, "openshell gateway list") != 1 {
		t.Fatal(calls)
	}
	contains(t, calls, "sandbox ssh-config -g dev-west --workspace default demo")
	absent(t, entry)
	contains(t, calls, "herdr-core run --bg --no-parent --on hbox-demo --cwd /sandbox/work --name codex -- codex --no-daemon --sandbox danger-full-access --ask-for-approval on-request -c approvals_reviewer=auto_review\n")
	excludes(t, calls, "--name shell", "herdr-core attach", "sheprd")
}

func TestSpawnTask(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	task := "--help 'zrób' \"test\" $HOME $(touch unexpected)\nDrugi wiersz."
	out, stderr := cli(t, "", 0, "spawn", "--empty", "demo", "--", task)
	checkMessage(t, task)
	absent(t, "unexpected")
	excludes(t, out+stderr, task)
	excludes(t, read(t, "calls"), "sheprd", "herdr-core attach", "--name shell")
	put(t, "calls", "")
	cli(t, "", 0, "attach", "demo")
	excludes(t, read(t, "calls"), "herdr-core run", task)
}

func TestNamedPrompt(test *testing.T) {
	test.Parallel()
	t := setupSession(test)
	const prompt = "Review src/foo.go: don't edit it."
	out, _ := cli(t, "", 0, "spawn", "--empty", "demo", prompt)
	contains(t, out, "hbox status demo", "hbox attach demo")
	checkMessage(t, prompt)
	excludes(t, read(t, "calls"), "sheprd", "herdr-core attach", "--name shell")
}

func checkMessage(t *fixture, task string) {
	t.Helper()
	check(t, read(t, t.home+"/codex.args"), "codex\x00--no-daemon\x00--sandbox\x00danger-full-access\x00--ask-for-approval\x00on-request\x00-c\x00approvals_reviewer=auto_review\x00--\x00"+task+"\x00")
}

func TestMessageWithExistingTerminal(test *testing.T) {
	test.Parallel()
	for _, mode := range []string{"existing", "unnamed", "finished"} {
		test.Run(mode, func(test *testing.T) {
			t := setupSession(test)
			t.env["MODE"] = mode
			_, stderr := cli(t, "", 1, "spawn", "--empty", "demo", "private task")
			contains(t, stderr, "terminal")
			excludes(t, read(t, "calls"), "private task", "herdr-core run", "herdr-core send")
		})
	}
}

func TestHerdrEnvironment(test *testing.T) {
	test.Parallel()
	for _, action := range []string{"status", "shell", "attach", "spawn"} {
		test.Run(action, func(test *testing.T) {
			t := setupSession(test)
			// Run the actual remote command against a fresh hc. A first ls
			// without an explicit start loses the supervisor environment.
			tool(t, "openshell", withLaunchLabel+`case "$2" in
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
