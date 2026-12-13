package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the actual CLI in a child so exec, stdin, exit codes and locks are observable.
func TestMain(m *testing.M) {
	if os.Getenv("HBOX_TEST_CLI") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func tool(t *testing.T, name, script string) {
	t.Helper()
	path := filepath.Join(os.Getenv("HOME"), name)
	put(t, path, "#!/bin/bash\nset -eu\necho \""+name+" $*\" >> \"$CALLS\"\n"+script)
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
}

const managedBox = `{"id":"one","phase":"Ready","labels":{"managed-by":"hbox"}}`

func setup(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home+"/state")
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("PATH", home+":/usr/bin:/bin")
	t.Setenv("CALLS", home+"/calls")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("OPENSHELL_GATEWAY_ENDPOINT", "https://other.invalid")
	t.Setenv("CODEX_ACCOUNT_ID", "00000000-0000-4000-8000-000000000000")
	t.Setenv("BOX", managedBox)
	put(t, "calls", "")
	tool(t, "openshell", `
test -z "${OPENSHELL_GATEWAY_ENDPOINT+x}"
case "$2" in
 get) echo "$BOX";;
 list) echo demo;;
 delete) ;;
 *) exit 99;;
esac`)
	tool(t, "herdr-core", `if [[ "$*" == "machine ls" ]]; then echo '{"machines":[]}'; else exit 97; fi`)
	tool(t, "sheprd", `echo '[{"active":true,"id":1}]'`)
	tool(t, "skopeo", "echo sha256:"+strings.Repeat("a", 64))
	return home
}

func cli(t *testing.T, answer string, code int, args ...string) (string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "HBOX_TEST_CLI=1")
	cmd.Stdin = strings.NewReader(answer)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err = cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
		t.Fatalf("%v: want exit %d, got %v\n%s%s", args, code, err, out.String(), stderr.String())
	}
	return out.String(), stderr.String()
}

func check(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func contains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in %q", s, got)
		}
	}
}

func excludes(t *testing.T, got string, unexpected ...string) {
	t.Helper()
	for _, s := range unexpected {
		if strings.Contains(got, s) {
			t.Fatalf("unexpected %q in %q", s, got)
		}
	}
}

func TestArguments(t *testing.T) {
	setup(t)
	for _, name := range []string{"--all", "a;id", "../demo", "$(id)", "two words", "A", "a-", "", strings.Repeat("a", 28)} {
		cli(t, "", 2, "destroy", name)
	}
	cli(t, "", 2, "attach")
	cli(t, "", 2, "spawn", "--names")
	cli(t, "", 2, "list", "demo")
	out, _ := cli(t, "", 0, "spawn", "--help")
	contains(t, out, "--empty")
	check(t, read(t, "calls"), "")
}

func TestList(t *testing.T) {
	setup(t)
	out, _ := cli(t, "", 0, "list", "--names")
	check(t, out, "demo\n")
	check(t, read(t, "calls"), "openshell sandbox list -g pilot --workspace default --selector managed-by=hbox --names\n")
}

func TestOptionPrefixes(t *testing.T) {
	setup(t)
	out, _ := cli(t, "", 0, "list", "--nam")
	check(t, out, "demo\n")
	cli(t, "", 1, "spawn", "--emp", "demo")
	contains(t, read(t, "calls"), "--names", "sandbox create")
}

func TestStatus(t *testing.T) {
	setup(t)
	tool(t, "openshell", `case "$*" in
 *"sandbox get"*) echo "$BOX";;
 *"hc ls"*) echo "$LIVE";;
 *) exit 99;;
esac`)
	for _, tc := range []struct{ live, want string }{
		{`{"terminals":[{"name":"codex","status":"done","state":"live"},{"name":"shell","state":"live"},{"address":"t3","agent":"codex","state":"live"}]}`, "codex done\nshell live"},
		{`{"terminals":[{"name":"shell","status":"","state":"live"}]}`, "codex missing\nshell live"},
	} {
		t.Setenv("LIVE", tc.live)
		out, _ := cli(t, "", 0, "status", "demo")
		check(t, out, "demo Ready\n"+tc.want+"\n")
	}
	t.Run("missing phase", func(t *testing.T) {
		t.Setenv("BOX", `{"labels":{"managed-by":"hbox"}}`)
		_, stderr := cli(t, "", 1, "status", "demo")
		contains(t, stderr, "phase")
	})
	t.Run("empty terminal state", func(t *testing.T) {
		t.Setenv("LIVE", `{"terminals":[{"name":"codex","status":"","state":""}]}`)
		_, stderr := cli(t, "", 1, "status", "demo")
		contains(t, stderr, "codex", "state")
	})
}

func TestProcessErrors(t *testing.T) {
	setup(t)
	tool(t, "openshell", "echo 'connect error: transport error' >&2; exit 7")
	_, stderr := cli(t, "", 1, "list")
	contains(t, stderr, "transport error", "port-forward", "openshell status -g pilot", "openshell sandbox failed (7)")
	tool(t, "openshell", "echo invalid")
	_, stderr = cli(t, "", 1, "status", "demo")
	contains(t, stderr, "openshell")
	tool(t, "sheprd", `echo '{"error":{"message":"No active client"}}'; exit 2`)
	_, stderr = cli(t, "", 1, "spawn", "--empty", "demo")
	contains(t, stderr, "No active client")
}

func TestFailedCreate(t *testing.T) {
	setup(t)
	cli(t, "", 1, "spawn", "demo", "--empty")
	calls := read(t, "calls")
	contains(t, calls, "docker://ghcr.io/zewelor/codex:latest", "--from ghcr.io/zewelor/codex@sha256:"+strings.Repeat("a", 64), "sandbox create", "--env-from CODEX_ACCOUNT_ID")
	excludes(t, calls, "sandbox exec", "machine add", "upload", os.Getenv("CODEX_ACCOUNT_ID"))
}

func TestDestroy(t *testing.T) {
	for _, tc := range []struct{ name, answer, box, want string }{
		{"unmanaged", "demo\n", `{"labels":{}}`, "not managed"},
		{"cancel", "other\n", managedBox, "cancelled"},
		{"eof", "", managedBox, "EOF"},
		{"confirmed", "demo\n", managedBox, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t)
			t.Setenv("BOX", tc.box)
			if tc.want != "" {
				_, stderr := cli(t, tc.answer, 1, "destroy", "demo")
				contains(t, stderr, tc.want)
				excludes(t, read(t, "calls"), "delete", "machine rm")
				return
			}
			cli(t, tc.answer, 0, "destroy", "demo")
			calls := read(t, "calls")
			if strings.Count(calls, "sandbox get") != 3 || !strings.HasSuffix(calls, "openshell sandbox delete -g pilot --workspace default demo\n") {
				t.Fatal(calls)
			}
		})
	}
}

func TestDestroyRegisteredDevice(t *testing.T) {
	setupDevice(t)
	addDevice(t)
	setupMachine(t)
	t.Setenv("BOX", strings.Replace(managedBox, "one", uid, 1))
	tool(t, "openshell", `case "$2" in
 get) echo "$BOX";;
 delete)
    [[ -f removed && ! -e .ssh/config.d/hbox-openshell-demo ]]
    [[ -f state/herdr/client/endpoints.json ]]
    ! grep -q hbox-demo state/herdr/client/endpoints.json || exit 98;;
 *) exit 99;;
esac`)
	cli(t, "demo\n", 0, "destroy", "demo")
	contains(t, read(t, "calls"), "sandbox delete")
	check(t, read(t, config), originalSSH)
}

func TestReplacedSandbox(t *testing.T) {
	setup(t)
	for _, count := range []string{"2", "3"} {
		put(t, "calls", "")
		t.Setenv("CHANGE", count)
		tool(t, "openshell", `if [[ $(grep -c 'sandbox get' calls) == "$CHANGE" ]]; then echo "${BOX/one/two}"; else echo "$BOX"; fi`)
		_, stderr := cli(t, "demo\n", 1, "destroy", "demo")
		contains(t, stderr, "Sandbox changed")
		excludes(t, read(t, "calls"), "delete")
	}
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no %s, got %v", path, err)
	}
}
