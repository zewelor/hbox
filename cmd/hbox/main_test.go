package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Run the actual CLI in a child so exec, stdin, exit codes and locks are observable.
func TestMain(m *testing.M) {
	if os.Getenv("HBOX_TEST_CLI") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// A fixture keeps the CLI's working directory and environment local to a test.
type fixture struct {
	*testing.T
	home, dir string
	env       map[string]string
}

func (t *fixture) subtest(test *testing.T) *fixture {
	return &fixture{T: test, home: t.home, dir: t.dir, env: maps.Clone(t.env)}
}

func (t *fixture) path(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(t.dir, path)
}

func (t *fixture) command(dir, name string, args ...string) *exec.Cmd {
	// exec.Command looks up bare names in the parent PATH. Let env use the
	// fixture PATH instead, without inheriting the caller's Git settings.
	cmd := exec.Command("/usr/bin/env", append([]string{name}, args...)...)
	cmd.Dir = t.path(dir)
	cmd.Env = []string{"PWD=" + cmd.Dir}
	for key, value := range t.env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	return cmd
}

// Only serial tests calling hbox functions directly need to change the process.
func (t *fixture) useProcess() {
	t.Helper()
	t.Chdir(t.dir)
	for key, value := range t.env {
		t.Setenv(key, value)
	}
}

func put(t *fixture, path, text string) {
	t.Helper()
	path = t.path(path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *fixture, path string) string {
	t.Helper()
	b, err := os.ReadFile(t.path(path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func tool(t *fixture, name, script string) {
	t.Helper()
	shellTool(t, "/bin/bash", name, script)
}

func shellTool(t *fixture, shell, name, script string) {
	t.Helper()
	if name == "openshell" {
		script = `
if [ "$*" = "gateway list -o json" ]; then
    test -z "${OPENSHELL_GATEWAY_ENDPOINT+x}${OPENSHELL_GATEWAY+x}${OPENSHELL_GATEWAY_INSECURE+x}"
    echo "$GATEWAYS"
    exit 0
fi
test "$1" = sandbox
test "$3" = -g
test "$5 $6" = "--workspace default"
` + script
	}
	path := filepath.Join(t.home, name)
	put(t, path, "#!"+shell+"\nset -eu\necho \""+name+" $*\" >> \"$CALLS\"\n"+script)
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
}

const testGateway gateway = "dev-west"

const testFullImage = "ghcr.io/zewelor/codex@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

const managedBox = `{"id":"one","phase":"Ready","labels":{"managed-by":"hbox"}}`

// For OpenShell stubs that return a fixed BOX, echo the launch label only after create.
const withLaunchLabel = `
if [[ "$2" == create ]]; then
    for arg do case "$arg" in
        hbox-launch=*) echo "${arg#*=}" > "$HOME/launch";;
    esac; done
elif [[ "$2" == get && -f "$HOME/launch" ]]; then
    BOX=$(jq --arg launch "$(<"$HOME/launch")" '.labels["hbox-launch"] = $launch' <<< "$BOX")
fi
`

func setup(test *testing.T) *fixture {
	test.Helper()
	home := test.TempDir()
	t := &fixture{T: test, home: home, dir: home, env: map[string]string{
		"HOME":                       home,
		"XDG_CACHE_HOME":             home + "/cache",
		"XDG_STATE_HOME":             home + "/state",
		"XDG_CONFIG_HOME":            home + "/config",
		"PATH":                       home + ":/usr/bin:/bin",
		"CALLS":                      home + "/calls",
		"GIT_CONFIG_GLOBAL":          "/dev/null",
		"GIT_CONFIG_NOSYSTEM":        "1",
		"OPENSHELL_GATEWAY":          "other",
		"OPENSHELL_GATEWAY_ENDPOINT": "https://other.invalid",
		"OPENSHELL_GATEWAY_INSECURE": "true",
		"GATEWAYS":                   `[{"name":"dev-west","active":true,"endpoint":"https://127.0.0.1:18080","auth":"mtls"}]`,
		"CODEX_ACCOUNT_ID":           "00000000-0000-4000-8000-000000000000",
		"BOX":                        managedBox,
	}}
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
	cachePinnedVariant(t, testFullImage)
	return t
}

func cliCommand(t *fixture, args ...string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := t.command(".", exe, args...)
	cmd.Env = append(cmd.Env, "HBOX_TEST_CLI=1")
	return cmd
}

func cli(t *fixture, answer string, code int, args ...string) (string, string) {
	t.Helper()
	cmd := cliCommand(t, args...)
	cmd.Stdin = strings.NewReader(answer)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
		t.Fatalf("%v: want exit %d, got %v\n%s%s", args, code, err, out.String(), stderr.String())
	}
	return out.String(), stderr.String()
}

func check(t testing.TB, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func contains(t testing.TB, got string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in %q", s, got)
		}
	}
}

func excludes(t testing.TB, got string, unexpected ...string) {
	t.Helper()
	for _, s := range unexpected {
		if strings.Contains(got, s) {
			t.Fatalf("unexpected %q in %q", s, got)
		}
	}
}

func TestArguments(test *testing.T) {
	test.Parallel()
	t := setup(test)
	for _, name := range []string{"--all", "a;id", "../demo", "$(id)", "two words", "A", "a-", "", strings.Repeat("a", 64)} {
		cli(t, "", 2, "destroy", name)
	}
	cli(t, "", 2, "attach")
	for _, flag := range []string{"-d", "--detach", "--exec", "-m", "--task", "--task=private"} {
		_, msg := cli(t, "", 2, "spawn", "demo", flag, "private")
		contains(t, msg, "PROMPT")
		excludes(t, msg, "private")
	}
	for _, args := range [][]string{
		{""}, {"  "}, {"one", "two"}, {"--", "one", "two"},
		{"--variant"}, {"--variant= "}, {"--variant", "full", "--variant=full"},
		{"--image", "custom", "--variant", "full"}, {"spawn", "--variant=full", "--image=custom"},
		{"attach", "demo", "--variant", "full"}, {"images", "demo"}, {"images", "--names"},
		{"images", "--json=yes"}, {"spawn", "--refresh"}, {"--json"},
		{"spawn", "demo", " "}, {"spawn", "demo", "first", "second"},
		{"spawn", "org/repo", "demo", "first", "second"}, {"attach", "demo", "prompt"},
	} {
		cli(t, "", 2, args...)
	}
	cli(t, "", 2, "--size", "XXL")
	cli(t, "", 2, "--image", "--task", "text")
	cli(t, "", 2, "--empty")
	cli(t, "", 2, "spawn", "--names")
	cli(t, "", 2, "spawn", "demo", "--size", "XL")
	cli(t, "", 2, "spawn", "demo", "--size", "S", "--size", "L")
	cli(t, "", 2, "spawn", "demo", "--image")
	cli(t, "", 2, "spawn", "demo", "--image", "--empty")
	cli(t, "", 2, "--input", "file")
	cli(t, "", 2, "attach", "demo", "--input", "file")
	cli(t, "", 2, "spawn", "demo", "--input", "--empty")
	cli(t, "", 2, "spawn", "demo", "--input=")
	cli(t, "", 2, "attach", "demo", "--image", "example.org/codex")
	cli(t, "", 2, "list", "demo")
	out, _ := cli(t, "", 0, "--help")
	contains(t, out, "exactly one", "mTLS", "openshell gateway select", "PROMPT", "--image", "--variant NAME", "--size")
	excludes(t, out, "--task", "--exec", "--detach")
	out, _ = cli(t, "", 0, "spawn", "--help")
	contains(t, out, "--empty", "PROMPT", "--image", "--variant NAME", "--size", "--input FILE", "/sandbox/inputs")
	contains(t, out, "default: lean", "Tags can change", "registry/repo@sha256:DIGEST")
	excludes(t, out, "--task", "--exec", "--detach")
	out, _ = cli(t, "", 0, "images", "--help")
	contains(t, out, "--refresh", "--json", "--variant")
	for _, action := range []string{"collect", "destroy"} {
		out, _ = cli(t, "", 0, action, "--help")
		contains(t, out, "[name]", "worktree")
	}
	check(t, read(t, "calls"), "")
}

func TestNameLimit(test *testing.T) {
	test.Parallel()
	t := setup(test)
	name := strings.Repeat("a", 63)
	_, stderr := cli(t, "", 2, "spawn", "--empty", name+"b")
	contains(t, stderr, "1–63")
	check(t, read(t, "calls"), "")
	cli(t, "", 1, "spawn", "--empty", name)
	contains(t, read(t, "calls"), "--name "+name+" ")
}

func TestList(test *testing.T) {
	test.Parallel()
	t := setup(test)
	t.env["GATEWAYS"] = `[{"name":"lab_2.eu","active":true,"endpoint":"https://lab.invalid","auth":"mtls"}]`
	out, _ := cli(t, "", 0, "list", "--names")
	check(t, out, "demo\n")
	check(t, read(t, "calls"), "openshell gateway list -o json\n"+
		"openshell sandbox list -g lab_2.eu --workspace default --selector managed-by=hbox --names\n")
}

func TestInvalidGateway(test *testing.T) {
	test.Parallel()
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
		test.Run(tc.name, func(test *testing.T) {
			t := setup(test)
			t.env["GATEWAYS"] = tc.gateways
			_, stderr := cli(t, "", 1, "spawn", "--empty", "demo")
			check(t, read(t, "calls"), "openshell gateway list -o json\n")
			contains(t, stderr, tc.want)
		})
	}
}

func TestOptionPrefixes(test *testing.T) {
	test.Parallel()
	t := setup(test)
	out, _ := cli(t, "", 0, "list", "--nam")
	check(t, out, "demo\n")
	cli(t, "", 1, "spawn", "--emp", "demo")
	contains(t, read(t, "calls"), "--names", "sandbox create")
}

func TestStatusFailure(test *testing.T) {
	test.Parallel()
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
		test.Run(tc.name, func(test *testing.T) {
			t := setup(test)
			t.env["BOX"] = `{"phase":"Error","labels":{"managed-by":"hbox"}` + tc.fields + `}`
			out, stderr := cli(t, "", 0, "status", "demo")
			check(t, out, "demo Error\n"+tc.want)
			check(t, stderr, "")
		})
	}
	test.Run("transport error", func(test *testing.T) {
		t := setup(test)
		tool(t, "openshell", `echo "$BOX"; echo "transport error" >&2; exit 7`)
		out, stderr := cli(t, "", 1, "status", "demo")
		check(t, out, "")
		contains(t, stderr, "transport error", "openshell sandbox failed (7)", "openshell status")
	})
}

func TestStatus(test *testing.T) {
	test.Parallel()
	t := setup(test)
	t.env["BOX"] = `{"phase":"Ready","labels":{"managed-by":"hbox"},"conditions":[
		{"type":"LastTermination","status":"True","reason":"OOMKilled"}]}`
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
		{`{"terminals":[{"name":"codex","address":"t1","state":"finished","exit_code":1},{"name":"codex","address":"t5","state":"finished","exit_code":7}]}`, "codex ambiguous\nshell missing"},
	} {
		t.env["LIVE"] = tc.live
		out, _ := cli(t, "", 0, "status", "demo")
		check(t, out, "demo Ready\n"+tc.want+"\n")
	}
	t.Run("missing phase", func(test *testing.T) {
		t := t.subtest(test)
		t.env["BOX"] = `{"labels":{"managed-by":"hbox"}}`
		_, stderr := cli(t, "", 1, "status", "demo")
		contains(t, stderr, "phase")
	})
	t.Run("empty terminal state", func(test *testing.T) {
		t := t.subtest(test)
		t.env["LIVE"] = `{"terminals":[{"name":"codex","status":"","state":""}]}`
		_, stderr := cli(t, "", 1, "status", "demo")
		contains(t, stderr, "codex", "state")
	})
}

func TestProcessErrors(test *testing.T) {
	test.Parallel()
	t := setup(test)
	tool(t, "openshell", "echo 'connect error: transport error' >&2; exit 7")
	_, stderr := cli(t, "", 1, "list")
	contains(t, stderr, "transport error", "port-forward", "openshell status", "openshell sandbox failed (7)")
	tool(t, "openshell", "echo invalid")
	_, stderr = cli(t, "", 1, "status", "demo")
	contains(t, stderr, "openshell")
}

func TestFailedCreate(test *testing.T) {
	test.Parallel()
	t := setup(test)
	cli(t, "", 1, "spawn", "demo", "--empty")
	calls := read(t, "calls")
	contains(t, calls, "--from ghcr.io/zewelor/codex@sha256:"+strings.Repeat("a", 64)+" --cpu",
		"sandbox create", "--env-from CODEX_ACCOUNT_ID")
	contains(t, calls, "--cpu 1 --memory 2Gi")
	excludes(t, calls, "skopeo", "sandbox exec", "machine add", "upload", t.env["CODEX_ACCOUNT_ID"])
}

func TestSpawnDefaultImageOffline(test *testing.T) {
	test.Parallel()
	for _, stale := range []bool{true, false} {
		name := "cold cache"
		if stale {
			name = "stale cache"
		}
		test.Run(name, func(test *testing.T) {
			t := setup(test)
			path := filepath.Join(t.env["XDG_CACHE_HOME"], "hbox", "images.json")
			if stale {
				old := time.Now().Add(-25 * time.Hour)
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			_, stderr := cli(t, "", 1, "spawn", "demo", "--empty")
			calls := read(t, "calls")
			excludes(t, calls, "skopeo")
			if stale {
				contains(t, stderr, "using cached images")
				contains(t, calls, "sandbox create", "--from ghcr.io/zewelor/codex@sha256:"+strings.Repeat("a", 64)+" --cpu")
			} else {
				contains(t, stderr, "refresh image catalog")
				excludes(t, calls, "sandbox create")
			}
		})
	}
}

func TestSpawnSize(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct{ size, limits string }{
		{"s", "--cpu 500m --memory 1Gi"},
		{"M", "--cpu 1 --memory 2Gi"},
		{"L", "--cpu 2 --memory 8Gi"},
	} {
		test.Run(tc.size, func(test *testing.T) {
			t := setup(test)
			cli(t, "", 1, "spawn", "--size", tc.size, "demo", "--empty")
			contains(t, read(t, "calls"), "sandbox create", tc.limits)
		})
	}
}

func cachePinnedVariant(t *fixture, image string) {
	t.Helper()
	// An out-of-range proxy port makes any catalog fetch fail before dialing.
	t.env["HTTPS_PROXY"] = "http://127.0.0.1:65536"
	put(t, t.env["XDG_CACHE_HOME"]+"/hbox/images.json", `[
		{"name":"lean","description":"Small tasks","image":"ghcr.io/zewelor/codex@sha256:`+strings.Repeat("a", 64)+`"},
		{"name":"full","description":"Go builds","image":"`+image+`"}
	]`)
}

func TestImagesCLI(test *testing.T) {
	test.Parallel()
	t := setup(test)
	tool(t, "git", "exit 97")
	out, _ := cli(t, "", 0, "images")
	check(t, out, "lean         Small tasks\nfull         Go builds\n")
	out, _ = cli(t, "", 0, "images", "--json")
	var images []map[string]string
	if err := json.Unmarshal([]byte(out), &images); err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 ||
		!maps.Equal(images[0], map[string]string{"name": "lean", "description": "Small tasks"}) ||
		!maps.Equal(images[1], map[string]string{"name": "full", "description": "Go builds"}) {
		t.Fatalf("unexpected images: %s", out)
	}
	out, stderr := cli(t, "", 1, "images", "--refresh", "--json")
	check(t, out, "")
	contains(t, stderr, "refresh image catalog")
	check(t, read(t, "calls"), "")
}

func TestImagesWriteFailure(test *testing.T) {
	test.Parallel()
	t := setup(test)
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { reportCleanup(full.Close()) }()
	for _, args := range [][]string{{"images"}, {"images", "--json"}} {
		cmd := cliCommand(t, args...)
		cmd.Stdout = full
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
			t.Fatalf("%v: want exit 1 on write failure, got %v", args, err)
		}
		contains(t, stderr.String(), "no space left on device")
	}
}

func TestSpawnVariant(test *testing.T) {
	test.Parallel()
	t := setup(test)
	_, stderr := cli(t, "", 1, "spawn", "--empty", "demo", "--variant", "missing")
	contains(t, stderr, "unknown image variant", "missing", "--refresh")
	excludes(t, read(t, "calls"), "sandbox create", "skopeo")
	cli(t, "", 1, "spawn", "--empty", "demo", "--variant", "full")
	calls := read(t, "calls")
	contains(t, calls, "sandbox create", "--from "+testFullImage+" --cpu")
	excludes(t, calls, "skopeo")
}

func TestSpawnVariantRepository(test *testing.T) {
	test.Parallel()
	t := setup(test)
	pinned := "ghcr.io/other-team/go-tools@sha256:" + strings.Repeat("d", 64)
	cachePinnedVariant(t, pinned)
	cli(t, "", 1, "spawn", "--empty", "demo", "--variant", "full")
	calls := read(t, "calls")
	contains(t, calls, "sandbox create", "--from "+pinned+" --cpu")
	excludes(t, calls, "skopeo")
}

func TestSpawnImage(test *testing.T) {
	test.Parallel()
	t := setup(test)
	if err := os.Remove(filepath.Join(t.env["XDG_CACHE_HOME"], "hbox", "images.json")); err != nil {
		t.Fatal(err)
	}
	const image = "registry.example.org:5000/team/codex"
	digest := "@sha256:" + strings.Repeat("b", 64)
	tool(t, "skopeo", "exit 4")
	for _, ref := range []string{
		image + ":dev", image, image + digest,
		"registry:5000/team/image" + digest, "REGISTRY.example.org/team/image" + digest,
		"localhost/team/image:RC_1.2-3", "ghcr.io/team/image:" + strings.Repeat("a", 128),
	} {
		put(t, "calls", "")
		_, stderr := cli(t, "", 1, "spawn", "demo", "--empty", "--image", ref)
		contains(t, stderr, "openshell sandbox failed (99)")
		calls := read(t, "calls")
		contains(t, calls, "sandbox create", "--from "+ref+" --cpu")
		excludes(t, calls, "skopeo")
	}
}

func TestInvalidImage(test *testing.T) {
	test.Parallel()
	fixture := setup(test)
	tool(fixture, "skopeo", "exit 4")
	put(fixture, "example.org/image:root.TAR.GZ", "local file")
	digest := "@sha256:" + strings.Repeat("a", 64)
	for _, ref := range []string{
		"rootfs.tar", "./rootfs.tar", "/tmp/image", "Dockerfile", "oci:layout",
		"https://example.org/image", "docker://example.org/image", "team/image:dev",
		"example.org/rootfs.tar", "example.org/image:root.TAR.GZ", "example.org/image:root.tGz",
		"example.org/team/image:", "example.org/team/image:bad:tag", "example.org/team/image:dev" + digest,
		"example.org/team/image:" + strings.Repeat("a", 129),
		"registry.example.org/team/image@sha256:abc",
		"regi\u017ftry.example.org/team/image" + digest,
		"example.org/" + strings.Repeat("a", 256-len("example.org/")) + digest,
		"registry.example.org/../image" + digest, "user:pass@example.org/image" + digest,
		"rootfs.tar" + digest, "example.org/image" + digest + ".tgz",
	} {
		test.Run(ref, func(test *testing.T) {
			t := fixture.subtest(test)
			_, stderr := cli(t, "", 2, "spawn", "demo", "--empty", "--image", ref)
			contains(t, stderr, "--image")
			check(t, read(t, "calls"), "")
		})
	}
}

func TestDestroy(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct{ name, answer, box, want string }{
		{"unmanaged", "demo\n", `{"labels":{}}`, "not managed"},
		{"cancel", "other\n", managedBox, "cancelled"},
		{"partial crlf", "demo\r", managedBox, "cancelled"},
		{"trailing space", "demo \r\n", managedBox, "cancelled"},
		{"eof", "", managedBox, "EOF"},
		{"confirmed", "demo\n", managedBox, ""},
		{"confirmed crlf", "demo\r\n", managedBox, ""},
	} {
		test.Run(tc.name, func(test *testing.T) {
			t := setup(test)
			t.env["BOX"] = tc.box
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

func TestReplacedSandbox(test *testing.T) {
	test.Parallel()
	t := setup(test)
	for _, count := range []string{"2", "3"} {
		put(t, "calls", "")
		t.env["CHANGE"] = count
		tool(t, "openshell", `if [[ $(grep -c 'sandbox get' calls) == "$CHANGE" ]]; then echo "${BOX/one/two}"; else echo "$BOX"; fi`)
		_, stderr := cli(t, "demo\n", 1, "destroy", "demo")
		contains(t, stderr, "Sandbox changed")
		excludes(t, read(t, "calls"), "delete")
	}
}

func absent(t *fixture, path string) {
	t.Helper()
	if _, err := os.Lstat(t.path(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no %s, got %v", path, err)
	}
}
