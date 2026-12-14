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
	projectGateway(t)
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

func TestShallowProject(t *testing.T) {
	home := localSession(t)
	git(t, ".", "commit", "-qm", "second", "--allow-empty")
	git(t, ".", "clone", "-q", "--depth=1", "file://"+home+"/Demo", home+"/shallow")
	t.Chdir(home + "/shallow")
	_, stderr := cli(t, "", 1, "--detach", "-m", "hello")
	contains(t, stderr, "shallow clone", "full SHA-1")
	excludes(t, read(t, home+"/calls"), "sandbox create")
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
 create) for arg do case "$arg" in hbox-project=*) echo "${arg#*=}" > project;; esac; done; exit 0;;
 get) printf '{"id":"one","labels":{"managed-by":"hbox","hbox-base":"%s","hbox-project":"%s"}}' "$BASE" "$(cat project 2>/dev/null || :)"; exit 0;;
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

func projectGateway(t *testing.T) {
	t.Helper()
	// Run the real sandbox scripts against temporary directories, without a gateway.
	tool(t, "openshell", `
case "$2" in
 list)
   [[ "$*" == *"--selector hbox-project="* ]]
   [[ -f "$HOME/name" ]] || exit 0
   if [[ "$*" == *"hbox-project=$(cat "$HOME/project")"* ]]; then
     cat "$HOME/name"
   fi;;
 create)
   if [[ -f "$HOME/name" && "$8" == "$(cat "$HOME/name")" ]]; then
     echo "$8 already exists" >&2
     exit 1
   fi
   echo "$8" > "$HOME/name"
   for arg do case "$arg" in
     hbox-base=*) echo "${arg#*=}" > "$HOME/base";;
     hbox-project=*) echo "${arg#*=}" > "$HOME/project";;
   esac; done;;
 get) printf '{"id":"`+uid+`","phase":"Ready","labels":{"managed-by":"hbox","hbox-base":"%s","hbox-project":"%s"}}' \
        "$(cat "$HOME/base")" "$(cat "$HOME/project" 2>/dev/null || :)";;
 ssh-config) `+sshConfig+`;;
 delete) ;;
 upload) cp "${9}" "$HOME${10}";;
 exec)
   while [[ "$1" != -- ]]; do shift; done; shift
   case "$*" in
     *CODEX_AUTH_ACCESS_TOKEN*) exit 0;;
     "hc ls --json"|"hc ls --json --all")
       if [[ "${MODE:-new}" == finished && "$*" == *" --all" ]]; then
         echo '{"terminals":[{"name":"codex","state":"finished","exit_code":0}]}'
       elif [[ "${MODE:-new}" != disappears && ! -f sent ]]; then echo '{"terminals":[]}'
       else echo '{"terminals":[{"name":"codex"},{"name":"shell"}]}'; fi
       exit 0;;
   esac
   exec "${@//\/sandbox\//"$HOME"/sandbox/}";;
 *) exit 99;;
esac`)
}

func TestRemoteProject(t *testing.T) {
	home := setup(t)
	projectGateway(t)
	git(t, ".", "init", "-q", "-b", "main", "source")
	put(t, "source/file", "original")
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 100\n"
	put(t, "source/.gitattributes", "asset filter=lfs\n")
	put(t, "source/asset", pointer)
	git(t, "source", "add", "file", ".gitattributes", "asset")
	git(t, "source", "-c", "user.name=Test", "-c", "user.email=t@example.org", "commit", "-qm", "base")
	base := git(t, "source", "rev-parse", "HEAD")
	t.Setenv("GIT_CONFIG_GLOBAL", home+"/.gitconfig")
	git(t, ".", "config", "--global", "url.file://"+home+"/source.insteadOf", "https://github.com/org/demo.git")
	git(t, ".", "config", "--global", "safe.bareRepository", "explicit")
	t.Setenv("TMPDIR", ".")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	if err := os.Mkdir("sandbox", 0700); err != nil {
		t.Fatal(err)
	}
	tool(t, "herdr-core", `case "$*" in
 "machine ls") echo '{"machines":[]}';;
 "machine add "*) ;;
 run*)
   while [[ "$1" != -- ]]; do shift; done; shift
   cd "$HOME/sandbox/work"
   exec "$@";;
 *) exit 99;;
esac`)
	tool(t, "codex", `[[ "$#" == 5 && "$*" == "--no-daemon exec --approve-for-me -- Update the file and commit." ]]
[[ $(cat file) == original ]]
printf changed > file
git commit -qam result`)
	cli(t, "", 0, "spawn", "org/demo", "--detach", "--task", "Update the file and commit.")
	contains(t, read(t, "calls"), "--name demo", "--label hbox-base="+base)
	work := home + "/sandbox/work"
	check(t, git(t, work, "remote"), "")
	tip := git(t, work, "rev-parse", "HEAD")
	cli(t, "", 1, "collect", "demo", "--into", "source")
	check(t, read(t, "source/file"), "original")
	// Simulate a required LFS filter without installing LFS or contacting a remote.
	tool(t, "lfs-smudge", `[[ ${GIT_LFS_SKIP_SMUDGE:-} == 1 ]] && cat`)
	git(t, ".", "config", "--global", "filter.lfs.smudge", "lfs-smudge")
	git(t, ".", "config", "--global", "filter.lfs.clean", "cat")
	git(t, ".", "config", "--global", "filter.lfs.required", "true")
	t.Setenv("GIT_LFS_SKIP_SMUDGE", "0")
	const dest = "agent's review"
	t.Setenv("GIT_DIR", home+"/source/.git")
	t.Setenv("GIT_WORK_TREE", home+"/source")
	out, _ := cli(t, "", 0, "collect", "demo", "--into", dest)
	diff, err := exec.Command("bash", "-ec", strings.TrimPrefix(out, "Review with: ")).CombinedOutput()
	if err != nil {
		t.Fatalf("review command failed: %v: %s", err, diff)
	}
	contains(t, string(diff), "-original", "+changed")
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	check(t, git(t, "source", "branch", "--show-current"), "main")
	check(t, git(t, dest, "rev-parse", "HEAD"), base)
	check(t, read(t, dest+"/file"), "original")
	check(t, read(t, dest+"/asset"), pointer)
	check(t, git(t, dest, "show", "refs/hbox/demo/"+tip+":file"), "changed")
	check(t, git(t, dest, "status", "--porcelain"), "")
	git(t, work, "switch", "-q", "--orphan", "other")
	git(t, work, "commit", "-qm", "unrelated", "--allow-empty")
	cli(t, "", 1, "collect", "demo", "--into", "rejected")
	absent(t, "rejected")
}

func TestRemoteArguments(t *testing.T) {
	setup(t)
	cli(t, "", 2, "spawn", "--empty", "org/demo")
	cli(t, "", 2, "spawn", "https://user:token@example.org/demo.git")
	cli(t, "", 2, "collect", "demo", "--into")
	check(t, read(t, "calls"), "")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	_, stderr := cli(t, "", 1, "spawn", "git@example.org:demo.git")
	contains(t, stderr, "git clone failed")
}

func localSession(t *testing.T) string {
	t.Helper()
	setupGUI(t)
	tool(t, "stat", `echo "42:$BIRTH"`)
	t.Setenv("BIRTH", "2026-01-01 10:00:00.000000001 +0000")
	home := os.Getenv("HOME")
	projectGateway(t)
	if err := os.Mkdir("sandbox", 0700); err != nil {
		t.Fatal(err)
	}
	git(t, ".", "init", "-q", "-b", "main", "Demo")
	t.Chdir("Demo")
	git(t, ".", "config", "user.name", "Test")
	git(t, ".", "config", "user.email", "test@example.org")
	git(t, ".", "commit", "-qm", "base", "--allow-empty")
	return home
}

func TestLocalSession(t *testing.T) {
	home := localSession(t)
	work := home + "/sandbox/work"
	put(t, "local", "private")
	const task = "--help 'review'\n$(touch injected)  "
	out, stderr := cli(t, "", 0, "-m="+task)
	contains(t, out+stderr, home+"/Demo", "history", "untracked", "local changes")
	checkMessage(t, task)
	absent(t, "injected")
	absent(t, work+"/local")
	put(t, work+"/result", "pending")
	git(t, ".", "commit", "-qm", "later", "--allow-empty")
	put(t, "sub/file", "file")
	t.Chdir("sub")
	t.Setenv("MODE", "disappears")
	put(t, home+"/calls", "")
	cli(t, "", 0)
	check(t, read(t, work+"/result"), "pending")
	_, stderr = cli(t, "", 1, "-m", "do not repeat")
	contains(t, stderr, "-m", "demo")
	calls := read(t, home+"/calls")
	contains(t, calls, "sheprd tab focus")
	excludes(t, calls, "skopeo", "sandbox create", "upload", "herdr-core run", "do not repeat")
	git(t, work, "add", "result")
	git(t, work, "commit", "-qm", "result")
	tip := git(t, work, "rev-parse", "HEAD")
	cli(t, "", 0, "collect")
	check(t, git(t, ".", "rev-parse", "refs/hbox/demo/"+tip), tip)
	_, stderr = cli(t, "wrong\n", 1, "destroy")
	contains(t, stderr, "cancelled")
	excludes(t, read(t, home+"/calls"), "sandbox delete")
	cli(t, "demo\n", 0, "destroy")
	contains(t, read(t, home+"/calls"), "sandbox delete")
}

func TestProjectIdentity(t *testing.T) {
	home := localSession(t)
	// A replacement clone can have the same paths, inode and commits.
	cli(t, "", 0, "spawn", "demo")
	put(t, home+"/calls", "")
	for _, path := range []string{"clone/Demo", "linked/Demo"} {
		if path == "clone/Demo" {
			git(t, ".", "clone", "-q", ".", home+"/"+path)
		} else {
			git(t, ".", "worktree", "add", "-q", "--detach", home+"/"+path)
		}
		t.Chdir(home + "/" + path)
		_, stderr := cli(t, "", 1)
		contains(t, stderr, "demo already exists")
		_, stderr = cli(t, "", 1, "--detach", "-m", "wrong project")
		contains(t, stderr, "demo already exists")
		cli(t, "", 1, "collect")
		cli(t, "demo\n", 1, "destroy")
		t.Chdir(home + "/Demo")
	}
	t.Setenv("BIRTH", "2026-01-01 10:00:00.000000002 +0000")
	cli(t, "demo\n", 1, "destroy")
	calls := read(t, home+"/calls")
	contains(t, calls, "sandbox create")
	excludes(t, calls, "sandbox upload", "sandbox exec", "sandbox delete", "sheprd host", "herdr-core", "wrong project")
}

func TestLookupFailure(t *testing.T) {
	home := localSession(t)
	for _, test := range []struct{ name, script string }{
		{"unavailable", "exit 7"},
		{"unexpected output", "echo 'not a name'"},
		{"multiple", "printf 'one\\ntwo\\n'"},
		{"get failed", `if [[ $2 == list ]]; then echo demo; else exit 7; fi`},
		{"unmanaged", `if [[ $2 == list ]]; then echo demo; else echo '{"labels":{}}'; fi`},
		{"no identity", `if [[ $2 == list ]]; then echo demo; else echo "$BOX"; fi`},
	} {
		t.Run(test.name, func(t *testing.T) {
			put(t, home+"/calls", "")
			tool(t, "openshell", test.script)
			cli(t, "", 1)
			cli(t, "", 1, "collect")
			cli(t, "demo\n", 1, "destroy")
			excludes(t, read(t, home+"/calls"), "sandbox create", "sandbox delete", "sandbox exec", "sheprd")
		})
	}
}

func TestSessionRecovery(t *testing.T) {
	home := localSession(t)
	// The server may have received the message before the client lost contact.
	tool(t, "herdr-core", `case "$1" in
 machine) echo '{"machines":[]}';;
 run) exit 7;;
 *) exit 99;;
esac`)
	out, stderr := cli(t, "", 1, "spawn", "-m", "first task", "chosen")
	contains(t, stderr, "herdr-core run failed", "hbox status chosen")
	contains(t, out, "hbox attach chosen")
	cli(t, "", 1, "-m", "first task")
	cli(t, "", 1, "spawn", "-m", "first task", "chosen")
	if calls := read(t, home+"/calls"); strings.Count(calls, "first task") != 1 {
		t.Fatal(calls)
	}
	// Rewriting the base prevents collection, but the initialized session still belongs here.
	git(t, home+"/sandbox/work", "commit", "--amend", "--allow-empty", "-qm", "amended")
	_, stderr = cli(t, "", 1, "collect")
	contains(t, stderr, "git merge-base failed")
	out, stderr = cli(t, "no\n", 1, "destroy")
	contains(t, out, "Type chosen")
	contains(t, stderr, "cancelled")

	// Even a complete Git checkout can be left by interrupted setup.
	put(t, home+"/sandbox/project.bundle", "unfinished")
	put(t, home+"/calls", "")
	_, stderr = cli(t, "", 1)
	contains(t, stderr, "hbox shell chosen")
	cli(t, "", 1, "collect")
	cli(t, "chosen\n", 1, "destroy")
	excludes(t, read(t, home+"/calls"), "sandbox create", "sandbox delete", "sheprd", "herdr-core", "bundle create")
}

func TestUnknownBirthTime(t *testing.T) {
	home := localSession(t)
	t.Setenv("BIRTH", "-")
	_, stderr := cli(t, "", 1)
	contains(t, stderr, "hbox spawn")
	excludes(t, read(t, home+"/calls"), "sandbox create")
	cli(t, "", 0, "spawn", "demo")
	absent(t, home+"/project")
}

func TestProjectName(t *testing.T) {
	home := localSession(t)
	dir := strings.Repeat("a", 20)
	git(t, ".", "worktree", "add", "-q", "--detach", home+"/"+dir)
	t.Chdir(home + "/" + dir)
	cli(t, "", 0, "--detach", "-m", "inspect")
	name := strings.TrimSpace(read(t, home+"/name"))
	if !strings.HasPrefix(name, "project-") || len(name) > 19 {
		t.Fatalf("invalid fallback name %q", name)
	}
	cli(t, "", 0, "status", name)
}

func TestLocalDetached(t *testing.T) {
	home := localSession(t)
	const task = "fix 'this'\n$(touch injected)"
	const image = "registry.example.org:5000/team/codex"
	pinned := image + "@sha256:" + strings.Repeat("b", 64)
	tool(t, "skopeo", `[[ "${!#}" == "docker://`+image+`:dev" ]]; echo `+pinned)
	out, stderr := cli(t, "", 0, "--size=m", "--image", image+":dev", "--detach", "-m", task)
	contains(t, out, "reachable history", "hbox status demo")
	contains(t, stderr, "staged, unstaged and untracked")
	check(t, read(t, home+"/codex.args"), "codex\x00--no-daemon\x00exec\x00--approve-for-me\x00--\x00"+task+"\x00")
	calls := read(t, home+"/calls")
	contains(t, calls, "--from "+pinned+" --cpu 1 --memory 2Gi")
	excludes(t, calls, "sheprd", "ssh-config", "herdr-core send", "--name shell")
	absent(t, home+"/.ssh/config")

	t.Setenv("MODE", "finished")
	out, _ = cli(t, "", 0, "status", "demo")
	contains(t, out, "codex finished (exit 0)", "shell missing")
	put(t, home+"/calls", "")
	for _, args := range [][]string{
		{"--task=" + task}, {"--detach", "--task", task}, {"--size", "S"}, {"--image", image},
	} {
		_, stderr := cli(t, "", 1, args...)
		contains(t, stderr, "new session", "demo")
		excludes(t, stderr, task)
	}
	excludes(t, read(t, home+"/calls"), "sandbox create", "sandbox exec", "upload", "skopeo", "sheprd", "herdr-core")

	work := home + "/sandbox/work"
	git(t, work, "commit", "-qm", "result", "--allow-empty")
	tip := git(t, work, "rev-parse", "HEAD")
	cli(t, "", 0, "collect")
	check(t, git(t, ".", "rev-parse", "refs/hbox/demo/"+tip), tip)
	cli(t, "", 0)
	calls = read(t, home+"/calls")
	contains(t, calls, "codex --no-daemon --approve-for-me\n", "sheprd tab focus")
	excludes(t, calls, task, "sandbox create", "upload", "skopeo", "codex --no-daemon exec")
}

func TestDestroyDetached(t *testing.T) {
	home := localSession(t)
	put(t, home+"/.ssh/shared", originalSSH)
	if err := os.Symlink("shared", home+"/"+config); err != nil {
		t.Fatal(err)
	}
	cli(t, "", 0, "--detach", "-m", "inspect")
	cli(t, "demo\n", 0, "destroy")
	contains(t, read(t, home+"/calls"), "sandbox delete")
	check(t, read(t, home+"/"+config), originalSSH)
	absent(t, home+"/"+entry)
	absent(t, home+"/"+catalog)
}
