package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func TestProjectRoundTrip(t *testing.T) {
	home := setup(t)
	work := home + "/sandbox/work"
	if err := os.Mkdir("sandbox", 0700); err != nil {
		t.Fatal(err)
	}
	git(t, ".", "init", "-q", "-b", "main", "Demo")
	t.Chdir("Demo")
	git(t, ".", "remote", "add", "origin", "https://example.invalid/private")
	git(t, ".", "config", "user.name", "Test")
	git(t, ".", "config", "user.email", "test@example.org")
	put(t, "tracked", "previous")
	git(t, ".", "add", "tracked")
	git(t, ".", "commit", "-qm", "parent")
	put(t, "tracked", "committed")
	git(t, ".", "add", "tracked")
	git(t, ".", "commit", "-qm", "base")
	base := git(t, ".", "rev-parse", "HEAD")
	put(t, "tracked", "staged")
	git(t, ".", "add", "tracked")
	put(t, "tracked", "local")
	put(t, ".env", "private")
	index := read(t, ".git/index")
	// Run the real sandbox scripts against temporary directories, without a gateway.
	tool(t, "openshell", `
case "$2" in
 create) for arg do case "$arg" in hbox-base=*) echo "${arg#*=}" > "$HOME/base";; esac; done;;
 get) printf '{"id":"one","labels":{"managed-by":"hbox","hbox-base":"%s"}}' "$(cat "$HOME/base")";;
 upload) cp "${9}" "$HOME${10}";;
 exec)
   while [[ "$1" != -- ]]; do shift; done; shift
   case "$*" in *CODEX_AUTH_ACCESS_TOKEN*) exit 0;; esac
   exec "${@//\/sandbox\//"$HOME"/sandbox/}";;
 *) exit 99;;
esac`)
	_, stderr := cli(t, "", 1, "spawn")
	contains(t, stderr, "herdr-core machine failed")
	contains(t, read(t, home+"/calls"), "--name demo", "--label hbox-base="+base)
	check(t, git(t, work, "rev-parse", "HEAD"), base)
	check(t, read(t, work+"/tracked"), "committed")
	check(t, git(t, work, "show", "HEAD^:tracked"), "previous")
	absent(t, work+"/.env")
	check(t, git(t, work, "remote"), "")
	_, stderr = cli(t, "", 1, "collect", "demo")
	contains(t, stderr, "No new commits")
	excludes(t, stderr, "port-forward")
	put(t, work+"/tracked", "agent")
	git(t, work, "commit", "-qam", "result")
	tip := git(t, work, "rev-parse", "HEAD")
	put(t, work+"/tracked", "unfinished")
	_, stderr = cli(t, "", 1, "collect", "demo")
	contains(t, stderr, "Commit or clean")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
	git(t, work, "restore", "tracked")
	git(t, work, "config", "status.showUntrackedFiles", "no")
	put(t, work+"/unfinished.go", "unfinished")
	_, stderr = cli(t, "", 1, "collect", "demo")
	contains(t, stderr, "Commit or clean")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
	if err := os.Remove(work + "/unfinished.go"); err != nil {
		t.Fatal(err)
	}
	ref := "refs/hbox/demo/" + tip
	for range 2 {
		out, _ := cli(t, "", 0, "collect", "demo")
		check(t, out, "Review with: git diff "+base+" "+ref+"\n")
	}
	check(t, git(t, ".", "rev-parse", ref), tip)
	git(t, work, "switch", "-q", "--orphan", "unrelated")
	git(t, work, "commit", "-qm", "other", "--allow-empty")
	_, stderr = cli(t, "", 1, "collect", "demo")
	contains(t, stderr, "git merge-base failed")
	check(t, git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox"), ref)
	check(t, git(t, ".", "branch", "--show-current"), "main")
	check(t, git(t, ".", "rev-parse", "HEAD"), base)
	check(t, read(t, ".git/index"), index)
	check(t, git(t, ".", "show", ":tracked"), "staged")
	check(t, read(t, "tracked"), "local")
	check(t, read(t, ".env"), "private")
}

func TestEmptySpawn(t *testing.T) {
	setup(t)
	t.Setenv("CODEX_ACCOUNT_ID", "")
	put(t, "config/openshell/hbox-account-id", "0000000000004000800000000000000A\n")
	tool(t, "openshell", `
case "$2" in
 create)
    [[ "$CODEX_ACCOUNT_ID" == 00000000-0000-4000-8000-00000000000a ]]
    while [[ "$1" != --policy ]]; do shift; done
    echo "$2" > path
    cp "$2" policy;;
 get) echo "$BOX";;
 exec) printf '%s' "${!#}" > init; exit 42;;
 *) exit 99;;
esac`)
	out, stderr := cli(t, "", 1, "spawn", "--empty", "demo")
	contains(t, out, "Reconnect with: hbox attach demo")
	contains(t, stderr, "openshell sandbox failed (42)")
	check(t, read(t, "policy"), string(policy))
	absent(t, strings.TrimSpace(read(t, "path")))
	contains(t, read(t, "init"), "[[ $CODEX_AUTH_ACCESS_TOKEN == openshell:resolve:* ]]", "unset CODEX_AUTH_ID_TOKEN CODEX_AUTH_REFRESH_TOKEN", prepareAuth)
	excludes(t, read(t, "calls"), "hbox-base", "sandbox upload", "herdr-core machine")
}

func TestInvalidProject(t *testing.T) {
	setup(t)
	git(t, ".", "init", "-q", "--object-format=sha256")
	_, stderr := cli(t, "", 1, "spawn", "demo")
	contains(t, stderr, "SHA-1")
	excludes(t, read(t, "calls"), "sandbox create")
	for _, base := range []string{"", "HEAD", "--help"} {
		t.Setenv("BOX", `{"labels":{"managed-by":"hbox","hbox-base":"`+base+`"}}`)
		cli(t, "", 1, "collect", "demo")
	}
	excludes(t, read(t, "calls"), "sandbox exec")
}

func TestSpawnChecksDestination(t *testing.T) {
	setup(t)
	git(t, ".", "init", "-q")
	git(t, ".", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base", "--allow-empty")
	base := git(t, ".", "rev-parse", "HEAD")
	tool(t, "openshell", `case "$2" in
 create) ;;
 get) echo "$BOX";;
 *) exit 99;;
esac`)
	for _, tc := range []struct{ name, id, base string }{
		{"missing ID", "", base},
		{"missing base", "one", ""},
		{"different base", "one", strings.Repeat("a", 40)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, "calls", "")
			t.Setenv("BOX", `{"id":"`+tc.id+`","labels":{"managed-by":"hbox","hbox-base":"`+tc.base+`"}}`)
			_, stderr := cli(t, "", 1, "spawn", "demo")
			contains(t, read(t, "calls"), "sandbox get")
			excludes(t, read(t, "calls"), "sandbox upload", "sandbox exec")
			contains(t, stderr, "demo")
		})
	}
}

func TestInterruptedTransfer(t *testing.T) {
	for _, tc := range []struct {
		stage, signal string
		code          int
	}{
		{"inspect", "INT", 130},
		{"upload", "INT", 130},
		{"exec", "INT", 130},
		{"upload", "TERM", 143},
	} {
		t.Run(tc.stage+"/"+tc.signal, func(t *testing.T) {
			setup(t)
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			git(t, ".", "init", "-q", "-b", "main")
			git(t, ".", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base", "--allow-empty")
			t.Setenv("BASE", git(t, ".", "rev-parse", "HEAD"))
			t.Setenv("STAGE", tc.stage)
			t.Setenv("SIGNAL", tc.signal)
			// Interrupt just hbox so the launcher must stop and reap the child.
			const interrupt = `
echo "$$" > child
mkfifo gate
if [[ "$STAGE" == exec ]]; then
    trap '' INT
else
    trap 'echo SIGINT > interrupted; exit 130' INT
fi
kill -"$SIGNAL" "$PPID"
# Short reads let Bash handle traps before WaitDelay without spawning a sleeper.
for _ in {1..80}; do read -r -t 0.1 <>gate || :; done
echo done > finished`
			tool(t, "openshell", `
case "$2" in
 create) exit 0;;
 get) printf '{"id":"one","labels":{"managed-by":"hbox","hbox-base":"%s"}}' "$BASE"; exit 0;;
 exec) echo partial-bundle;;
esac
[[ "$2" == "$STAGE" ]]
`+interrupt)
			if tc.stage == "inspect" {
				tool(t, "skopeo", interrupt)
			}
			action := "spawn"
			if tc.stage == "exec" {
				action = "collect"
			}
			_, stderr := cli(t, "", tc.code, action, "demo")
			excludes(t, stderr, "port-forward")
			files, err := os.ReadDir(tmp)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 0 {
				t.Errorf("temporary files left behind: %v", files)
			}
			absent(t, "/proc/"+strings.TrimSpace(read(t, "child")))
			absent(t, "finished")
			if tc.stage != "exec" {
				check(t, read(t, "interrupted"), "SIGINT\n")
			}
		})
	}
}
