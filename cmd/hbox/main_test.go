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
	if name == "openshell" {
		script = `
if [[ "$*" == "gateway list -o json" ]]; then
    test -z "${OPENSHELL_GATEWAY_ENDPOINT+x}${OPENSHELL_GATEWAY+x}${OPENSHELL_GATEWAY_INSECURE+x}"
    echo "$GATEWAYS"
    exit 0
fi
[[ "$1" == sandbox && "$3" == -g && "$5 $6" == "--workspace default" ]]
` + script
	}
	path := filepath.Join(os.Getenv("HOME"), name)
	put(t, path, "#!/bin/bash\nset -eu\necho \""+name+" $*\" >> \"$CALLS\"\n"+script)
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
}

const testGateway gateway = "dev-west"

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
	t.Setenv("OPENSHELL_GATEWAY", "other")
	t.Setenv("OPENSHELL_GATEWAY_ENDPOINT", "https://other.invalid")
	t.Setenv("OPENSHELL_GATEWAY_INSECURE", "true")
	t.Setenv("GATEWAYS", `[{"name":"dev-west","active":true,"endpoint":"https://127.0.0.1:18080","auth":"mtls"}]`)
	t.Setenv("CODEX_ACCOUNT_ID", "00000000-0000-4000-8000-000000000000")
	t.Setenv("BOX", managedBox)
	put(t, "calls", "")
	tool(t, "openshell", `
test -z "${OPENSHELL_GATEWAY_ENDPOINT+x}${OPENSHELL_GATEWAY+x}${OPENSHELL_GATEWAY_INSECURE+x}"
case "$2" in
 get) echo "$BOX";;
 list) echo demo;;
 delete) ;;
 *) exit 99;;
esac`)
	tool(t, "herdr-core", `if [[ "$*" == "machine ls" ]]; then echo '{"machines":[]}'; else exit 97; fi`)
	tool(t, "sheprd", `echo '[{"active":true,"id":1}]'`)
	tool(t, "skopeo", `[[ "$*" == "inspect --no-tags --format {{.Name}}@{{.Digest}} docker://ghcr.io/zewelor/codex:latest" ]]
echo ghcr.io/zewelor/codex@sha256:`+strings.Repeat("a", 64))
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
	for _, name := range []string{"--all", "a;id", "../demo", "$(id)", "two words", "A", "a-", "", strings.Repeat("a", 20)} {
		cli(t, "", 2, "destroy", name)
	}
	cli(t, "", 2, "attach")
	cli(t, "", 2, "--task", "first", "-m", "again")
	cli(t, "", 2, "spawn", "-m", "first", "--task=again")
	cli(t, "", 2, "--detach")
	cli(t, "", 2, "--detach", "-m=-")
	cli(t, "", 2, "--size", "XXL")
	cli(t, "", 2, "--image", "--task", "text")
	cli(t, "", 2, "--empty")
	cli(t, "", 2, "-m")
	cli(t, "", 2, "-m", " ")
	cli(t, "", 2, "-m", "first", "-m", "second")
	cli(t, "", 2, "spawn", "demo", "-m")
	cli(t, "", 2, "attach", "demo", "-m", "task")
	cli(t, "", 2, "spawn", "--names")
	cli(t, "", 2, "spawn", "demo", "--size", "XL")
	cli(t, "", 2, "spawn", "demo", "--size", "S", "--size", "L")
	cli(t, "", 2, "spawn", "demo", "--image")
	cli(t, "", 2, "spawn", "demo", "--image", "--empty")
	cli(t, "", 2, "attach", "demo", "--image", "example.org/codex")
	cli(t, "", 2, "spawn", "demo", "--task", " \n")
	cli(t, "", 2, "spawn", "demo", "--task", "one", "--task", "two")
	cli(t, "", 2, "spawn", "demo", "--detach")
	cli(t, "", 2, "spawn", "demo", "--detach", "--task=-")
	cli(t, "", 2, "attach", "demo", "--task", "one")
	cli(t, "", 2, "attach", "demo", "--detach")
	cli(t, "", 2, "list", "demo")
	out, _ := cli(t, "", 0, "--help")
	contains(t, out, "exactly one", "mTLS", "openshell gateway select", "-m", "--task", "--detach", "--image", "--size")
	out, _ = cli(t, "", 0, "spawn", "--help")
	contains(t, out, "--empty", "-m", "--task", "--detach", "--image", "--size")
	for _, action := range []string{"collect", "destroy"} {
		out, _ = cli(t, "", 0, action, "--help")
		contains(t, out, "[name]", "worktree")
	}
	check(t, read(t, "calls"), "")
}

func TestNameLimit(t *testing.T) {
	setup(t)
	name := strings.Repeat("a", 19)
	cli(t, "", 2, "spawn", "--empty", name+"b")
	check(t, read(t, "calls"), "")
	cli(t, "", 1, "spawn", "--empty", name)
	contains(t, read(t, "calls"), "--name "+name+" ")
}

func TestList(t *testing.T) {
	setup(t)
	t.Setenv("GATEWAYS", `[{"name":"lab_2.eu","active":true,"endpoint":"https://lab.invalid","auth":"mtls"}]`)
	out, _ := cli(t, "", 0, "list", "--names")
	check(t, out, "demo\n")
	check(t, read(t, "calls"), "openshell gateway list -o json\n"+
		"openshell sandbox list -g lab_2.eu --workspace default --selector managed-by=hbox --names\n")
}

func TestInvalidGateway(t *testing.T) {
	for _, tc := range []struct{ name, gateways, want string }{
		{"none", `[]`, "exactly one"},
		{"inactive", `[{"name":"lab","active":false}]`, "gateway select"},
		{"two profiles", `[{"name":"one","active":true,"endpoint":"https://lab.invalid","auth":"mtls"},
			{"name":"two","active":false,"endpoint":"https://lab.invalid","auth":"mtls"}]`, "exactly one"},
		{"missing name", `[{"active":true}]`, "gateway name"},
		{"flag", `[{"name":"--help","active":true}]`, "gateway name"},
		{"shell", `[{"name":"lab;id","active":true}]`, "gateway name"},
		{"wrong type", `[{"name":"lab","active":"false"}]`, "openshell gateway"},
		{"plaintext", `[{"name":"lab","active":true,"endpoint":"http://localhost","auth":"plaintext"}]`, "mTLS"},
		{"missing auth", `[{"name":"lab","active":true,"endpoint":"https://lab.invalid"}]`, "mTLS"},
		{"HTTP", `[{"name":"lab","active":true,"endpoint":"http://lab.invalid","auth":"mtls"}]`, "HTTPS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t)
			t.Setenv("GATEWAYS", tc.gateways)
			_, stderr := cli(t, "", 1, "spawn", "--empty", "demo")
			check(t, read(t, "calls"), "openshell gateway list -o json\n")
			contains(t, stderr, tc.want)
		})
	}
}

func TestOptionPrefixes(t *testing.T) {
	setup(t)
	out, _ := cli(t, "", 0, "list", "--nam")
	check(t, out, "demo\n")
	cli(t, "", 1, "spawn", "--emp", "demo")
	contains(t, read(t, "calls"), "--names", "sandbox create")
}

func TestStatusFailure(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"explicit OOM", `,"exit_code":137,"conditions":[
			{"type":"Ready","status":"False","reason":"MainProcessFailed"},
			{"type":"LastTermination","status":"True","reason":"OOMKilled","message":"Memory limit exceeded"}]`,
			"exit_code 137\nreason \"OOMKilled\"\nmessage \"Memory limit exceeded\"\n"},
		{"termination reason only", `,"exit_code":137,"conditions":[
			{"type":"Ready","status":"False","reason":"MainProcessFailed","message":"Process exited with status 137"},
			{"type":"LastTermination","status":"True","reason":"OOMKilled"}]`,
			"exit_code 137\nreason \"OOMKilled\"\nmessage \"Process exited with status 137\"\n"},
		{"termination message only", `,"exit_code":1,"conditions":[
			{"type":"LastTermination","status":"True","message":"Process stopped"},
			{"type":"Ready","status":"False","reason":"MainProcessFailed"}]`,
			"exit_code 1\nreason \"MainProcessFailed\"\nmessage \"Process stopped\"\n"},
		{"lowercase true", `,"exit_code":137,"conditions":[
			{"type":"LastTermination","status":"true","reason":"OOMKilled"}]`,
			"exit_code 137\nreason \"OOMKilled\"\n"},
		{"lowercase false", `,"exit_code":137,"conditions":[
			{"type":"LastTermination","status":"True","reason":"OOMKilled","message":"Previous failure"},
			{"type":"Ready","status":"false","reason":"SandboxRestartFailed"}]`,
			"exit_code 137\nreason \"SandboxRestartFailed\"\n"},
		{"failed restart", `,"exit_code":137,"conditions":[
			{"type":"LastTermination","status":"True","reason":"OOMKilled"},
			{"type":"Ready","status":"False","reason":"SandboxRestartFailed","message":"Driver unavailable"}]`,
			"exit_code 137\nreason \"SandboxRestartFailed\"\nmessage \"Driver unavailable\"\n"},
		{"exit only", `,"exit_code":137`, "exit_code 137\n"},
		{"no details", "", ""},
		{"ready condition", `,"exit_code":null,"conditions":[
			{"type":"LastTermination","status":"True","reason":"OOMKilled"},
			{"type":"Ready","status":"False","reason":"LaunchFailed","message":"bad\nimage\u001b"}]`,
			"reason \"LaunchFailed\"\nmessage \"bad image\\x1b\"\n"},
		{"short message", `,"conditions":[{"type":"Ready","status":"False","message":"` + strings.Repeat("ą", 170) + `"}]`,
			"message \"" + strings.Repeat("ą", 160) + "…\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup(t)
			t.Setenv("BOX", `{"phase":"Error","labels":{"managed-by":"hbox"}`+tc.fields+`}`)
			out, stderr := cli(t, "", 0, "status", "demo")
			check(t, out, "demo Error\n"+tc.want)
			check(t, stderr, "")
		})
	}
	t.Run("transport error", func(t *testing.T) {
		setup(t)
		tool(t, "openshell", `echo "$BOX"; echo "transport error" >&2; exit 7`)
		out, stderr := cli(t, "", 1, "status", "demo")
		check(t, out, "")
		contains(t, stderr, "transport error", "openshell sandbox failed (7)", "openshell status")
	})
}

func TestStatus(t *testing.T) {
	setup(t)
	t.Setenv("BOX", `{"phase":"Ready","labels":{"managed-by":"hbox"},"conditions":[
		{"type":"LastTermination","status":"True","reason":"OOMKilled"}]}`)
	tool(t, "openshell", `case "$*" in
 *"sandbox get"*) echo "$BOX";;
 *"hc ls --json --all") echo "$LIVE";;
 *) exit 99;;
esac`)
	for _, tc := range []struct{ live, want string }{
		{`{"terminals":[{"name":"codex","status":"done","state":"live"},{"name":"shell","status":null,"state":"live"},{"address":"t3","agent":"codex","state":"live"}]}`, "codex done\nshell live"},
		{`{"terminals":[{"name":"shell","status":"","state":"live"}]}`, "codex missing\nshell live"},
		{`{"terminals":[{"name":"codex","state":"finished","exit_code":0}]}`, "codex finished (exit 0)\nshell missing"},
		{`{"terminals":[{"name":"codex","state":"finished","exit_code":9,"status":"done"}]}`, "codex finished (exit 9)\nshell missing"},
		{`{"terminals":[{"name":"codex","state":"live"},{"name":"codex","state":"finished","exit_code":0}]}`, "codex live\nshell missing"},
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
	contains(t, stderr, "transport error", "port-forward", "openshell status", "openshell sandbox failed (7)")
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
	contains(t, calls, "--cpu 1 --memory 2Gi")
	excludes(t, calls, "sandbox exec", "machine add", "upload", os.Getenv("CODEX_ACCOUNT_ID"))
}

func TestSpawnSize(t *testing.T) {
	for _, tc := range []struct{ size, limits string }{
		{"s", "--cpu 500m --memory 1Gi"},
		{"M", "--cpu 1 --memory 2Gi"},
		{"L", "--cpu 2 --memory 8Gi"},
	} {
		t.Run(tc.size, func(t *testing.T) {
			setup(t)
			cli(t, "", 1, "spawn", "--size", tc.size, "demo", "--empty")
			contains(t, read(t, "calls"), "sandbox create", tc.limits)
		})
	}
}

func TestSpawnImage(t *testing.T) {
	setup(t)
	const image = "registry.example.org:5000/team/codex"
	pinned := image + "@sha256:" + strings.Repeat("b", 64)
	t.Setenv("PINNED", pinned)
	tool(t, "skopeo", `[[ "$*" == "inspect --no-tags --format {{.Name}}@{{.Digest}} docker://$REF" ]]
echo "$PINNED"`)
	for _, ref := range []string{image + ":dev", pinned} {
		t.Setenv("REF", ref)
		put(t, "calls", "")
		cli(t, "", 1, "spawn", "demo", "--empty", "--image", ref)
		contains(t, read(t, "calls"), "--from "+pinned+" --cpu")
	}
	tool(t, "skopeo", "exit 4")
	put(t, "calls", "")
	_, stderr := cli(t, "", 1, "spawn", "demo", "--empty", "--image", image)
	contains(t, stderr, "skopeo inspect failed (4)")
	excludes(t, read(t, "calls"), "sandbox create")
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
			if strings.Count(calls, "sandbox get") != 3 || !strings.HasSuffix(calls, "openshell sandbox delete -g dev-west --workspace default demo\n") {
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
