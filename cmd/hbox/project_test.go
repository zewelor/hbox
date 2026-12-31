package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func git(t *fixture, dir string, args ...string) string {
	t.Helper()
	cmd := t.command(dir, "git", args...)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func TestProjectRoundTrip(test *testing.T) {
	test.Parallel()
	t := setup(test)
	home := t.home
	work := home + "/sandbox/work"
	if err := os.Mkdir(t.path("sandbox"), 0700); err != nil {
		t.Fatal(err)
	}
	git(t, ".", "init", "-q", "-b", "main", "Demo")
	t.dir = t.path("Demo")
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
	contains(t, stderr, "No changes")
	excludes(t, stderr, "port-forward")
	put(t, work+"/tracked", "agent")
	git(t, work, "commit", "-qam", "result")
	tip := git(t, work, "rev-parse", "HEAD")
	ref := "refs/hbox/demo/" + tip
	for range 2 {
		out, _ := cli(t, "", 0, "collect", "demo")
		check(t, out, "Review with: git --no-replace-objects diff "+base+" "+ref+"\n")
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

func TestCollectWorktree(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	work := home + "/sandbox/work"
	put(t, "tracked", "base")
	put(t, "removed", "old")
	put(t, ".env", "historical")
	git(t, ".", "add", ".")
	git(t, ".", "commit", "-qm", "start")
	base := git(t, ".", "rev-parse", "HEAD")
	cli(t, "", 0, "spawn", "demo", "edit")

	put(t, "tracked", "later")
	git(t, ".", "commit", "-qam", "local")
	local := git(t, ".", "rev-parse", "HEAD")
	put(t, "tracked", "local staged")
	git(t, ".", "add", "tracked")
	put(t, "tracked", "local disk")
	index := read(t, ".git/index")

	git(t, work, "rm", "--cached", ".env")
	put(t, work+"/.git/info/exclude", ".env\ntracked\n")
	put(t, work+"/.env", "private")
	put(t, work+"/tracked", "agent staged")
	git(t, work, "add", "tracked")
	git(t, work, "update-index", "--assume-unchanged", "tracked")
	put(t, work+"/tracked", "agent disk")
	put(t, work+"/new file", "new")
	if err := os.Remove(work + "/removed"); err != nil {
		t.Fatal(err)
	}
	remoteIndex := read(t, work+"/.git/index")
	t.env["TRUNCATE_BUNDLE"] = "1"
	_, stderr := cli(t, "", 1, "collect", "demo")
	contains(t, stderr, "git bundle failed")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
	t.env["TRUNCATE_BUNDLE"] = ""
	out, msg := cli(t, "", 0, "collect", "demo")
	contains(t, msg, "staged")
	ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, out, "Review with: git --no-replace-objects diff "+base+" "+ref+"\n")
	check(t, git(t, ".", "rev-parse", ref+"^"), base)
	check(t, git(t, ".", "ls-tree", "--name-only", ref), "new file\ntracked")
	check(t, git(t, ".", "show", ref+":tracked"), "agent disk")
	check(t, git(t, ".", "show", ref+":new file"), "new")
	t.env["GIT_AUTHOR_DATE"] = "2001-01-01T00:00:00Z"
	t.env["GIT_COMMITTER_DATE"] = "2001-01-01T00:00:00Z"
	put(t, home+"/calls", "")
	again, _ := cli(t, "", 0, "collect")
	check(t, again, out)
	if n := strings.Count(read(t, home+"/calls"), "openshell sandbox exec "); n != 1 {
		t.Fatalf("collect used %d sandbox exec calls, want 1", n)
	}
	check(t, git(t, ".", "symbolic-ref", "HEAD"), "refs/heads/main")
	check(t, git(t, ".", "rev-parse", "HEAD"), local)
	check(t, read(t, ".git/index"), index)
	check(t, read(t, "tracked"), "local disk")
	check(t, git(t, work, "symbolic-ref", "HEAD"), "refs/heads/work")
	check(t, git(t, work, "rev-parse", "HEAD"), base)
	check(t, read(t, work+"/.git/index"), remoteIndex)
	check(t, read(t, work+"/tracked"), "agent disk")
	check(t, read(t, work+"/.env"), "private")
	check(t, read(t, work+"/new file"), "new")
	absent(t, work+"/removed")
}

func TestCollectDisk(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	work := home + "/sandbox/work"
	names := [3]string{"a", "b", "new file"}
	// The empty string denotes an absent path.
	base := [3]string{"base", "base", ""}
	write := func(root string, files [3]string) {
		for i, name := range names {
			path := t.path(filepath.Join(root, name))
			if files[i] != "" {
				put(t, path, files[i])
			} else if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
	}
	write(".", base)
	git(t, ".", "add", "-A")
	git(t, ".", "commit", "-qm", "start")
	head := git(t, ".", "rev-parse", "HEAD")
	cli(t, "", 0, "spawn", "demo", "edit")
	// Compute expected blob IDs from known contents, independent of the sandbox index.
	blobs := map[string]string{"base": git(t, ".", "hash-object", "a")}
	for _, name := range names {
		put(t, "a", "edited "+name)
		blobs["edited "+name] = git(t, ".", "hash-object", "a")
	}
	put(t, "a", "local staged")
	git(t, ".", "add", "a")
	local := [3]string{"local disk", "base", ""}
	write(".", local)
	index := read(t, ".git/index")
	// Only the unstaged reference run is shared. Every generated index goes
	// through collect, even when another trial had the same files on disk.
	unstaged := make(map[[3]string]string)
	rapid.Check(test, func(rt *rapid.T) {
		var staged, disk [3]string
		for i, name := range names {
			disk[i] = rapid.SampledFrom([]string{base[i], "", "edited " + name}).Draw(rt, "disk "+name)
			staged[i] = rapid.SampledFrom([]string{base[i], disk[i], "", "staged " + name}).Draw(rt, "index "+name)
		}
		write(work, staged)
		git(t, work, "add", "-A")
		write(work, disk)

		collect := func() string {
			remoteIndex := read(t, work+"/.git/index")
			cmd := cliCommand(t, "collect", "demo")
			b, err := cmd.CombinedOutput()
			out := string(b)
			if git(t, ".", "rev-parse", "HEAD") != head || git(t, work, "rev-parse", "HEAD") != head ||
				read(t, ".git/index") != index || read(t, work+"/.git/index") != remoteIndex {
				rt.Fatal("collect changed HEAD or index")
			}
			for root, files := range map[string][3]string{".": local, work: disk} {
				for i, name := range names {
					data, err := os.ReadFile(t.path(filepath.Join(root, name)))
					if files[i] == "" && os.IsNotExist(err) {
						continue
					}
					if err != nil || files[i] == "" || string(data) != files[i] {
						rt.Fatalf("collect changed %s/%s", root, name)
					}
				}
			}
			if disk == base {
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(out, "No changes") || strings.Contains(out, "Review with:") {
					rt.Fatalf("unchanged disk: %v %s", err, b)
				}
				return ""
			}
			_, ref, ok := strings.Cut(out, "Review with: git --no-replace-objects diff "+head+" ")
			if err != nil || !ok {
				rt.Fatalf("collect: %v %s", err, b)
			}
			return strings.TrimSpace(ref)
		}
		ref := collect()
		if _, ok := unstaged[disk]; !ok {
			git(t, work, "read-tree", "HEAD")
			unstaged[disk] = collect()
		}
		if ref != unstaged[disk] {
			rt.Fatalf("staging changed the result: %q vs %q", ref, unstaged[disk])
		}
		if disk == base {
			return
		}
		var want []string
		for i, name := range names {
			if disk[i] != "" {
				want = append(want, blobs[disk[i]]+" "+name)
			}
		}
		got := git(t, ".", "ls-tree", "-r", "--format=%(objectname) %(path)", ref)
		if got != strings.Join(want, "\n") {
			rt.Fatalf("got %q, want %q", got, want)
		}
	})
	t.Logf("%d distinct unstaged comparisons", len(unstaged))
}

func TestCollectOnlyDeletion(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	put(t, "removed", "old")
	git(t, ".", "add", "removed")
	git(t, ".", "commit", "-qm", "start")
	base := git(t, ".", "rev-parse", "HEAD")
	cli(t, "", 0, "spawn", "demo", "edit")
	if err := os.Remove(home + "/sandbox/work/removed"); err != nil {
		t.Fatal(err)
	}
	out, _ := cli(t, "", 0, "collect", "demo")
	ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, out, "Review with: git --no-replace-objects diff "+base+" "+ref+"\n")
	check(t, git(t, ".", "diff", "--name-status", base, ref), "D\tremoved")
	check(t, read(t, "removed"), "old")
}

func TestCollectNoChanges(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	cli(t, "", 0, "spawn", "demo", "edit")
	work := home + "/sandbox/work"
	git(t, work, "commit", "--allow-empty", "-qm", "empty")
	put(t, work+"/only-index", "pending")
	git(t, work, "add", "only-index")
	if err := os.Remove(work + "/only-index"); err != nil {
		t.Fatal(err)
	}
	index := read(t, work+"/.git/index")
	_, msg := cli(t, "", 1, "collect", "demo", "--into", "review")
	contains(t, msg, "staged", "No changes")
	absent(t, "review")
	check(t, read(t, work+"/.git/index"), index)
	check(t, git(t, work, "show", ":only-index"), "pending")
}

func TestCollectRevertedOnDisk(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	work := t.home + "/sandbox/work"
	cli(t, "", 0, "spawn", "demo", "edit")
	put(t, work+"/result", "agent")
	git(t, work, "add", "result")
	git(t, work, "commit", "-qm", "result")
	if err := os.Remove(work + "/result"); err != nil {
		t.Fatal(err)
	}
	out, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "No changes")
	check(t, out, "")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
}

func TestCollectSeparateGitDir(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	work := t.home + "/sandbox/work"
	cli(t, "", 0, "spawn", "demo", "edit")
	git(t, work, "init", "-q", "--separate-git-dir=internals")
	head := git(t, work, "rev-parse", "HEAD")
	config := read(t, work+"/internals/config")
	index := read(t, work+"/internals/index")
	for _, args := range [][]string{{"collect"}, {"collect", "demo", "--into", "review"}} {
		out, msg := cli(t, "", 1, args...)
		contains(t, msg, "Git metadata")
		check(t, out, "")
		check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
		absent(t, "review")
		check(t, git(t, work, "rev-parse", "HEAD"), head)
		check(t, read(t, work+"/internals/config"), config)
		check(t, read(t, work+"/internals/index"), index)
	}
	// A gitfile pointing outside the worktree is safe to collect.
	git(t, work, "init", "-q", "--separate-git-dir=../external")
	put(t, work+"/result", "agent")
	cli(t, "", 0, "collect")
	ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, git(t, ".", "ls-tree", "--name-only", ref), "result")
}

func TestCollectMissingCheckout(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	work := t.home + "/sandbox/work"
	cli(t, "", 0, "spawn", "demo", "edit")
	// Git discovery would otherwise collect the parent repository.
	if err := os.Rename(work+"/.git", t.home+"/sandbox/.git"); err != nil {
		t.Fatal(err)
	}
	put(t, work+"/pending", "work")
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "checkout")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
}

func TestCollectRequiresCommitBase(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	cli(t, "", 0, "spawn", "demo", "edit")
	// A tree object has a valid ID and can be compared, but cannot be the launch commit.
	put(t, t.home+"/base", git(t, ".", "rev-parse", "HEAD^{tree}"))
	_, msg := cli(t, "", 1, "collect", "--into", "review")
	contains(t, msg, "checkout")
	excludes(t, msg, "No changes")
	absent(t, "review")
}

func TestCollectSparseAndUnmerged(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	cli(t, "", 0, "spawn", "demo", "edit")
	work := home + "/sandbox/work"
	put(t, work+"/file", "pending")
	git(t, work, "sparse-checkout", "init", "--cone")
	_, msg := cli(t, "", 1, "collect")
	contains(t, msg, "sparse checkout")
	git(t, work, "sparse-checkout", "disable")
	git(t, work, "add", "file")
	git(t, work, "commit", "-qm", "one")
	git(t, work, "switch", "-qc", "other", "HEAD^")
	put(t, work+"/file", "other")
	git(t, work, "add", "file")
	git(t, work, "commit", "-qm", "two")
	if err := t.command(".", "git", "-C", work, "merge", "work").Run(); err == nil {
		t.Fatal("expected a merge conflict")
	}
	index := read(t, work+"/.git/index")
	_, msg = cli(t, "", 1, "collect")
	contains(t, msg, "unmerged")
	check(t, read(t, work+"/.git/index"), index)
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
}

func TestCollectIncompleteSetup(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	put(t, "file", "base")
	git(t, ".", "add", "file")
	git(t, ".", "commit", "-qm", "base")
	cli(t, "", 0, "spawn", "demo", "edit")
	put(t, home+"/sandbox/project.bundle", "unfinished")
	if err := os.Remove(home + "/sandbox/work/file"); err != nil {
		t.Fatal(err)
	}
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "setup")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
}

func TestEmptySpawn(test *testing.T) {
	test.Parallel()
	t := setup(test)
	t.env["CODEX_ACCOUNT_ID"] = ""
	put(t, "config/openshell/hbox-account-id", "0000000000004000800000000000000A\n")
	tool(t, "openshell", withLaunchLabel+`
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
	contains(t, out, "hbox status demo", "hbox attach demo")
	contains(t, stderr, "openshell sandbox failed (42)")
	check(t, read(t, "policy"), string(policy))
	absent(t, strings.TrimSpace(read(t, "path")))
	init := read(t, "init")
	contains(t, init, "[[ $CODEX_AUTH_ACCESS_TOKEN == openshell:resolve:* ]]", "unset CODEX_AUTH_ID_TOKEN CODEX_AUTH_REFRESH_TOKEN", prepareAuth)
	// Exercise the real sandbox init without touching a host Codex home or logging in.
	t.env["CODEX_HOME"] = t.home + "/sandbox/.codex"
	put(t, "sandbox/.codex/auth.json", "existing")
	for _, existing := range []string{"", "model = \"custom\"\n"} {
		if existing != "" {
			put(t, "sandbox/.codex/config.toml", existing)
		}
		if out, err := t.command(".", "bash", "-c", strings.ReplaceAll(init, "/sandbox", t.home+"/sandbox")).CombinedOutput(); err != nil {
			t.Fatalf("init: %v: %s", err, out)
		}
		want := existing
		if want == "" {
			want = "[projects.\"" + t.home + "/sandbox/work\"]\ntrust_level = \"trusted\"\n"
		}
		check(t, read(t, "sandbox/.codex/config.toml"), want)
		absent(t, ".codex/config.toml")
	}
	excludes(t, read(t, "calls"), "hbox-base", "sandbox upload", "herdr-core machine")
}

func TestInvalidProject(test *testing.T) {
	test.Parallel()
	t := setup(test)
	git(t, ".", "init", "-q", "--object-format=sha256")
	_, stderr := cli(t, "", 1, "spawn", "demo")
	contains(t, stderr, "SHA-1")
	excludes(t, read(t, "calls"), "sandbox create")
	tool(t, "git", "exit 97")
	for _, base := range []string{"", "HEAD", "--help"} {
		t.env["BOX"] = `{"id":"one","labels":{"managed-by":"hbox","hbox-base":"` + base + `"}}`
		_, msg := cli(t, "", 1, "collect", "demo")
		contains(t, msg, "invalid sandbox base")
		_, msg = cli(t, "", 1, "collect", "demo", "--into", "review")
		contains(t, msg, "invalid sandbox base")
	}
	for _, key := range []string{"hbox-project", "hbox-dirty"} {
		t.env["BOX"] = `{"id":"one","labels":{"managed-by":"hbox","` + key + `":"true"}}`
		_, msg := cli(t, "", 1, "collect", "demo", "--into", "review")
		contains(t, msg, "missing sandbox base")
	}
	excludes(t, read(t, "calls"), "sandbox exec")
}

func TestShallowProject(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	git(t, ".", "commit", "-qm", "second", "--allow-empty")
	git(t, ".", "clone", "-q", "--depth=1", "file://"+home+"/Demo", home+"/shallow")
	t.dir = t.path(home + "/shallow")
	_, stderr := cli(t, "", 1, "hello")
	contains(t, stderr, "shallow clone", "full SHA-1")
	excludes(t, read(t, home+"/calls"), "sandbox create")
}

func TestSpawnChecksDestination(test *testing.T) {
	test.Parallel()
	t := setup(test)
	git(t, ".", "init", "-q")
	git(t, ".", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base", "--allow-empty")
	base := git(t, ".", "rev-parse", "HEAD")
	tool(t, "openshell", withLaunchLabel+`case "$2" in
 create) ;;
 get) echo "$BOX";;
 *) exit 99;;
esac`)
	for _, tc := range []struct{ name, id, base, want string }{
		{"missing ID", "", base, "missing sandbox ID"},
		{"missing base", "one", "", "sandbox base does not match"},
		{"different base", "one", strings.Repeat("a", 40), "sandbox base does not match"},
	} {
		t.Run(tc.name, func(test *testing.T) {
			t := t.subtest(test)
			put(t, "calls", "")
			t.env["BOX"] = `{"id":"` + tc.id + `","labels":{"managed-by":"hbox","hbox-base":"` + tc.base + `"}}`
			_, stderr := cli(t, "", 1, "spawn", "demo")
			contains(t, read(t, "calls"), "sandbox get")
			excludes(t, read(t, "calls"), "sandbox upload", "sandbox exec")
			contains(t, stderr, "demo", tc.want)
		})
	}
}

func TestSpawnSandboxReplacedBeforeFirstLookup(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct {
		name, launch string
		args         []string
	}{
		{"local without label", "", []string{"spawn", "demo"}},
		{"dirty", "other-launch", []string{"spawn", "--dirty", "demo"}},
		{"remote", "other-launch", []string{"spawn", "org/demo", "demo"}},
		{"empty", "other-launch", []string{"spawn", "--empty", "demo"}},
		{"empty with input without label", "", []string{"spawn", "--empty", "--input", "report", "demo"}},
		{"local with input", "other-launch", []string{"spawn", "--input", "report", "demo"}},
	} {
		test.Run(tc.name, func(test *testing.T) {
			t := localSession(test)
			put(t, "report", "private")
			t.env["GIT_ALLOW_PROTOCOL"] = "file"
			t.env["GIT_CONFIG_GLOBAL"] = t.home + "/.gitconfig"
			git(t, ".", "config", "--global", "url.file://"+t.dir+".insteadOf", "https://github.com/org/demo.git")
			// The first get sees another hbox sandbox under the same name.
			t.env["REPLACEMENT_LAUNCH"] = tc.launch
			out, msg := cli(t, "", 1, tc.args...)
			contains(t, msg, "demo", "Sandbox changed")
			excludes(t, out, "Transfer target:")
			excludes(t, read(t, t.home+"/calls"), "sandbox upload", "sandbox exec", "herdr-core")
		})
	}
}

func TestInterruptedTransfer(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct {
		stage, signal string
		code          int
	}{
		{"create", "INT", 130},
		{"upload", "INT", 130},
		{"exec", "INT", 130},
		{"upload", "TERM", 143},
		{"exec", "TERM", 143},
	} {
		test.Run(tc.stage+"/"+tc.signal, func(test *testing.T) {
			test.Parallel()
			t := setup(test)
			tmp := t.TempDir()
			t.env["TMPDIR"] = tmp
			git(t, ".", "init", "-q", "-b", "main")
			git(t, ".", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "base", "--allow-empty")
			t.env["BASE"] = git(t, ".", "rev-parse", "HEAD")
			t.env["STAGE"] = tc.stage
			t.env["SIGNAL"] = tc.signal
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
 create) for arg do case "$arg" in
   hbox-project=*) echo "${arg#*=}" > project;;
   hbox-base=*) echo "${arg#*=}" > base;;
   hbox-launch=*) echo "${arg#*=}" > launch;;
 esac; done; [[ "$STAGE" == create ]] || exit 0;;
 get) printf '{"id":"one","labels":{"managed-by":"hbox","hbox-base":"%s","hbox-project":"%s","hbox-launch":"%s"}}' \
       "$(cat base 2>/dev/null || echo "$BASE")" "$(cat project 2>/dev/null || :)" "$(cat launch 2>/dev/null || :)"
      exit 0;;
 exec) echo partial-bundle;;
esac
[[ "$2" == "$STAGE" ]]
`+interrupt)
			args := []string{"spawn", "demo", "--dirty"}
			if tc.stage == "create" {
				tool(t, "skopeo", "exit 4")
				args = append(args, "--image", "registry.example.org/team/codex:dev")
			}
			if tc.stage == "exec" {
				args = []string{"collect", "demo"}
			}
			if tc.stage == "exec" && tc.signal == "TERM" {
				t.dir = t.TempDir()
			}
			_, stderr := cli(t, "", tc.code, args...)
			if tc.stage == "exec" && tc.signal == "TERM" {
				absent(t, "demo")
			}
			if tc.stage != "exec" {
				check(t, git(t, ".", "rev-parse", "refs/hbox-base/demo"), strings.TrimSpace(read(t, "base")))
			} else {
				check(t, git(t, t.home, "for-each-ref", "refs/hbox-base"), "")
			}
			excludes(t, stderr, "port-forward")
			if paths, err := filepath.Glob(t.path(".git/hbox-*")); err != nil || len(paths) != 0 {
				t.Fatalf("temporary snapshot paths %v: %v", paths, err)
			}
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

func projectGateway(t *fixture) {
	t.Helper()
	// Run the real sandbox scripts against temporary directories, without a gateway.
	tool(t, "openshell", `
case "$2" in
 list)
   [[ "$*" == *"--selector hbox-project="* ]]
   [[ -f "$HOME/name" ]] || exit 0
   if [[ "$*" == *"hbox-project=$(<"$HOME/project")"* ]]; then
     cat "$HOME/name"
   fi;;
 create)
   if [[ -f "$HOME/name" && "$8" == "$(<"$HOME/name")" ]]; then
     echo "$8 already exists" >&2
     exit 1
   fi
   echo "$8" > "$HOME/name"
   for arg do case "$arg" in
     hbox-dirty=*) echo "${arg#*=}" > "$HOME/dirty";;
     hbox-base=*) echo "${arg#*=}" > "$HOME/base";;
     hbox-project=*) echo "${arg#*=}" > "$HOME/project";;
     hbox-launch=*) echo "${arg#*=}" > "$HOME/launch";;
   esac; done;;
 get)
   project= dirty= base= launch= id=`+uid+`
   if [[ -f "$HOME/box-id" ]]; then id=$(<"$HOME/box-id"); fi
   if [[ -f "$HOME/launch" ]]; then launch=$(<"$HOME/launch"); fi
   launch=${REPLACEMENT_LAUNCH-$launch}
   if [[ -n "$launch" ]]; then launch=$(printf ',"hbox-launch":"%s"' "$launch"); fi
   if [[ ! -f "$HOME/base" ]]; then
     printf '{"id":"%s","phase":"Ready","labels":{"managed-by":"hbox"%s}}' "$id" "$launch"
     exit 0
   fi
   base=$(<"$HOME/base")
   if [[ -f "$HOME/project" ]]; then project=$(<"$HOME/project"); fi
   if [[ -f "$HOME/dirty" ]]; then dirty=$(<"$HOME/dirty"); fi
   printf '{"id":"%s","phase":"Ready","labels":{"managed-by":"hbox","hbox-base":"%s","hbox-project":"%s","hbox-dirty":"%s"%s}}' \
        "$id" "$base" "$project" "$dirty" "$launch";;
 ssh-config) `+sshConfig+`;;
 delete) exit "${DELETE_STATUS:-0}";;
 upload)
   if [[ ${10} == /sandbox/project.bundle ]]; then echo "Starting bundle upload"; fi
   # OpenShell nests the source directory under an existing destination.
   cp -R "${9}" "$HOME${10}"
   if [[ -d ${9} && -x "$HOME/after-upload" ]]; then
     cd "$HOME${10}/${9##*/}"
     exec "$HOME/after-upload"
   fi;;
 exec)
   while [[ "$1" != -- ]]; do shift; done; shift
   case "$*" in
     *CODEX_AUTH_ACCESS_TOKEN*) touch "$HOME/auth-init"; exit 0;;
     *"hc ls --json"|*"hc ls --json --all")
       if [[ "${MODE:-new}" == finished && "$*" == *" --all" ]]; then
         echo '{"terminals":[{"name":"codex","address":"t7","state":"finished","exit_code":0}]}'
       elif [[ "${MODE:-new}" == new && ! -f "$HOME/codex.args" ]]; then echo '{"terminals":[]}'
       else echo '{"terminals":[{"name":"codex","address":"t7","state":"live"}]}'; fi
       exit 0;;
   esac
   set -- "${@//\/sandbox\//"$HOME"/sandbox/}"
   if [[ -f "$HOME/next-id" ]]; then mv "$HOME/next-id" "$HOME/box-id"; fi
   if [[ -n ${TRUNCATE_BUNDLE:-} ]]; then
     "$@" | head -c -20
     exit
   fi
   exec "$@";;
 *) exit 99;;
esac`)
}

func TestRemoteProject(test *testing.T) {
	test.Parallel()
	t := setup(test)
	home := t.home
	projectGateway(t)
	git(t, ".", "init", "-q", "-b", "main", "source")
	put(t, "source/file", "original")
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 100\n"
	put(t, "source/.gitattributes", "asset filter=lfs\n")
	put(t, "source/asset", pointer)
	git(t, "source", "add", "file", ".gitattributes", "asset")
	git(t, "source", "-c", "user.name=Test", "-c", "user.email=t@example.org", "commit", "-qm", "base")
	base := git(t, "source", "rev-parse", "HEAD")
	t.env["GIT_CONFIG_GLOBAL"] = home + "/.gitconfig"
	git(t, ".", "config", "--global", "url.file://"+home+"/source.insteadOf", "https://github.com/org/demo.git")
	git(t, ".", "config", "--global", "safe.bareRepository", "explicit")
	t.env["TMPDIR"] = "."
	t.env["GIT_ALLOW_PROTOCOL"] = "file"
	if err := os.Mkdir(t.path("sandbox"), 0700); err != nil {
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
	tool(t, "codex", `[[ "$#" == 9 && "$*" == "--no-daemon --sandbox danger-full-access --ask-for-approval on-request -c approvals_reviewer=auto_review -- Update the file and commit." ]]
[[ $(cat file) == original ]]
[[ $(cat "$HOME/sandbox/inputs/notes") == instructions ]]
printf changed > file
git commit -qam result`)
	put(t, "notes", "instructions")
	cli(t, "", 0, "spawn", "--input", "notes", "org/demo", "demo", "Update the file and commit.")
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
	t.env["GIT_LFS_SKIP_SMUDGE"] = "0"
	git(t, work, "config", "status.showUntrackedFiles", "no")
	put(t, work+"/extra", "pending")
	auto, _ := cli(t, "", 0, "collect", "demo")
	contains(t, auto, "git -C 'demo' --no-replace-objects diff ")
	const dest = "agent's review"
	t.env["GIT_DIR"] = home + "/source/.git"
	t.env["GIT_WORK_TREE"] = home + "/source"
	out, _ := cli(t, "", 0, "collect", "demo", "--into", dest)
	diff, err := t.command(".", "bash", "-ec", strings.TrimPrefix(out, "Review with: ")).CombinedOutput()
	if err != nil {
		t.Fatalf("review command failed: %v: %s", err, diff)
	}
	contains(t, string(diff), "-original", "+changed", "+pending")
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		delete(t.env, key)
	}
	check(t, git(t, "source", "branch", "--show-current"), "main")
	check(t, git(t, dest, "rev-parse", "HEAD"), base)
	check(t, read(t, dest+"/file"), "original")
	check(t, read(t, dest+"/asset"), pointer)
	ref := git(t, dest, "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, git(t, dest, "rev-parse", ref+"^"), tip)
	check(t, git(t, dest, "show", ref+":file"), "changed")
	check(t, git(t, dest, "status", "--porcelain"), "")
	git(t, work, "switch", "-q", "--orphan", "other")
	git(t, work, "commit", "-qm", "unrelated", "--allow-empty")
	cli(t, "", 1, "collect", "demo", "--into", "rejected")
	absent(t, "rejected")
}

func TestRemoteArguments(test *testing.T) {
	test.Parallel()
	t := setup(test)
	cli(t, "", 2, "spawn", "--empty", "org/demo")
	cli(t, "", 2, "spawn", "https://user:token@example.org/demo.git")
	cli(t, "", 2, "collect", "demo", "--into")
	check(t, read(t, "calls"), "")
	t.env["GIT_ALLOW_PROTOCOL"] = "file"
	_, stderr := cli(t, "", 1, "spawn", "git@example.org:demo.git")
	contains(t, stderr, "git clone failed")
}

func localSession(test *testing.T) *fixture {
	test.Helper()
	t := setupSession(test)
	tool(t, "stat", `echo "42:$BIRTH"`)
	t.env["BIRTH"] = "2026-01-01 10:00:00.000000001 +0000"
	projectGateway(t)
	if err := os.Mkdir(t.path("sandbox"), 0700); err != nil {
		t.Fatal(err)
	}
	git(t, ".", "init", "-q", "-b", "main", "Demo")
	t.dir = t.path("Demo")
	git(t, ".", "config", "user.name", "Test")
	git(t, ".", "config", "user.email", "test@example.org")
	git(t, ".", "commit", "-qm", "base", "--allow-empty")
	return t
}

func TestSpawnUnknownVariantBeforeSnapshot(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "change", "dirty")
	tool(t, "git", `exec /usr/bin/git "$@"`)
	out, msg := cli(t, "", 1, "spawn", "--dirty", "demo", "--variant", "missing")
	contains(t, msg, "unknown image variant")
	excludes(t, out, "Sending", "Git bundle:")
	excludes(t, read(t, t.home+"/calls"), "git update-ref", "git bundle create", "sandbox create", "skopeo")
}

func TestSpawnUnavailableCatalogBeforeClone(test *testing.T) {
	test.Parallel()
	t := setup(test)
	if err := os.Remove(filepath.Join(t.env["XDG_CACHE_HOME"], "hbox", "images.json")); err != nil {
		t.Fatal(err)
	}
	tool(t, "git", `if [[ "$1" == clone ]]; then exit 97; fi
exec /usr/bin/git "$@"`)
	_, msg := cli(t, "", 1, "spawn", "--variant", "full", "owner/repo", "demo")
	contains(t, msg, "refresh image catalog")
	excludes(t, read(t, "calls"), "git clone", "sandbox create", "skopeo")
}

func TestSpawnUpstream(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	git(t, ".", "remote", "add", "origin", "https://example.invalid/private")
	git(t, ".", "commit", "-qm", "upstream only", "--allow-empty")
	git(t, ".", "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, ".", "branch", "--set-upstream-to=origin/main")
	git(t, ".", "switch", "-C", "main", "HEAD^")
	git(t, ".", "config", "core.fsmonitor", "touch monitor-ran #")
	put(t, ".private", "excluded")
	base := git(t, ".", "rev-parse", "HEAD")

	out, msg := cli(t, "", 0, "spawn", "demo")
	contains(t, msg, "cached upstream", "origin/main", "behind 1", "Use --dirty")
	absent(t, "monitor-ran")
	excludes(t, msg+out, ".private")
	contains(t, out, "bundle", "bytes", "codex@sha256:", "CPU 1", "memory 2Gi")
	check(t, git(t, t.home+"/sandbox/work", "rev-parse", "HEAD"), base)
}

func TestSpawnStatusFilterFailure(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "private.txt", "committed")
	git(t, ".", "add", "private.txt")
	git(t, ".", "commit", "-qm", "base")
	put(t, ".git/info/attributes", "private.txt filter=test\n")
	git(t, ".", "config", "filter.test.required", "true")
	git(t, ".", "config", "filter.test.clean", "false")
	// Keep the size unchanged so Git needs the clean filter to compare content.
	put(t, "private.txt", "different")

	out, msg := cli(t, "", 0, "spawn", "demo")
	contains(t, msg, "local changes and upstream status unknown")
	excludes(t, out+msg, "private.txt", "clean filter", "Use --dirty")
	check(t, read(t, t.home+"/sandbox/work/private.txt"), "committed")
}

func TestCollectOtherWorktrees(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	_, msg := cli(t, "", 0, "spawn", "demo")
	excludes(t, msg, "Use --dirty", "cached upstream")
	work := t.home + "/sandbox/work"
	other := t.home + "/sandbox/other copy"
	git(t, work, "worktree", "add", "--detach", other)
	put(t, other+"/.gitignore", "outputs/\n")
	put(t, other+"/outputs/report", "private")

	_, msg = cli(t, "", 1, "collect", "demo")
	contains(t, msg, "other worktrees", "No changes")
	put(t, work+"/result", "review")
	out, msg := cli(t, "", 0, "collect", "demo")
	contains(t, msg, "other worktrees")
	contains(t, out, "Review with:")
	ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, git(t, ".", "ls-tree", "--name-only", ref), "result")
}

func TestInitialPrompt(test *testing.T) {
	test.Parallel()
	for _, args := range [][]string{{"popraw"}, {"--", "status"}, {"--", "images"}, {"--", "-m"}} {
		t := localSession(test)
		cli(t, "", 0, args...)
		checkMessage(t, args[len(args)-1])
	}
}

func TestLocalSession(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	work := home + "/sandbox/work"
	put(t, "local", "private")
	const task = "--help 'review'\n$(touch injected)  "
	out, stderr := cli(t, "", 0, "--", task)
	contains(t, out, home+"/Demo", "history")
	contains(t, stderr, "Sending HEAD", "untracked",
		"Use --dirty to send files as they are on disk.", "Staged versions may differ.")
	checkMessage(t, task)
	absent(t, "injected")
	absent(t, work+"/local")
	put(t, work+"/result", "pending")
	git(t, ".", "commit", "-qm", "later", "--allow-empty")
	put(t, "sub/file", "file")
	t.dir = t.path("sub")
	put(t, home+"/calls", "")
	cli(t, "", 0)
	check(t, read(t, work+"/result"), "pending")
	_, stderr = cli(t, "", 1, "do not repeat")
	contains(t, stderr, "new session", "demo")
	calls := read(t, home+"/calls")
	contains(t, calls, "herdr-core attach --history 1000 hbox-demo/t7")
	excludes(t, calls, "skopeo", "sandbox create", "openshell sandbox upload ", "herdr-core run", "do not repeat")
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

func TestProjectIdentity(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	// A replacement clone can have the same paths, inode and commits.
	cli(t, "", 0, "spawn", "demo")
	put(t, home+"/calls", "")
	for _, path := range []string{"clone/Demo", "linked/Demo"} {
		if path == "clone/Demo" {
			git(t, ".", "clone", "-q", ".", home+"/"+path)
		} else {
			git(t, ".", "worktree", "add", "-q", "--detach", home+"/"+path)
		}
		t.dir = t.path(home + "/" + path)
		_, stderr := cli(t, "", 1)
		contains(t, stderr, "demo already exists")
		_, stderr = cli(t, "", 1, "wrong project")
		contains(t, stderr, "demo already exists")
		cli(t, "", 1, "collect")
		cli(t, "demo\n", 1, "destroy")
		t.dir = t.path(home + "/Demo")
	}
	t.env["BIRTH"] = "2026-01-01 10:00:00.000000002 +0000"
	cli(t, "demo\n", 1, "destroy")
	calls := read(t, home+"/calls")
	contains(t, calls, "sandbox create")
	excludes(t, calls, "sandbox upload", "sandbox exec", "sandbox delete", "herdr-core", "wrong project")
}

func TestLookupFailure(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	for _, tc := range []struct{ name, script string }{
		{"unavailable", "exit 7"},
		{"unexpected output", "echo 'not a name'"},
		{"multiple", "printf 'one\\ntwo\\n'"},
		{"get failed", `if [[ $2 == list ]]; then echo demo; else exit 7; fi`},
		{"unmanaged", `if [[ $2 == list ]]; then echo demo; else echo '{"labels":{}}'; fi`},
		{"no identity", `if [[ $2 == list ]]; then echo demo; else echo "$BOX"; fi`},
	} {
		t.Run(tc.name, func(test *testing.T) {
			t := t.subtest(test)
			put(t, home+"/calls", "")
			tool(t, "openshell", tc.script)
			cli(t, "", 1)
			cli(t, "", 1, "collect")
			cli(t, "demo\n", 1, "destroy")
			excludes(t, read(t, home+"/calls"), "sandbox create", "sandbox delete", "sandbox exec")
		})
	}
}

func TestSessionRecovery(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	// The server may have received the message before the client lost contact.
	tool(t, "herdr-core", `case "$1" in
 machine) echo '{"machines":[]}';;
 run) exit 7;;
 *) exit 99;;
esac`)
	out, stderr := cli(t, "", 1, "spawn", "chosen", "first task")
	contains(t, stderr, "herdr-core run failed", "hbox status chosen")
	contains(t, out, "hbox attach chosen")
	cli(t, "", 1, "first task")
	cli(t, "", 1, "spawn", "chosen", "first task")
	if calls := read(t, home+"/calls"); strings.Count(calls, "first task") != 1 {
		t.Fatal(calls)
	}
	// Rewriting the base prevents collection, but the initialized session still belongs here.
	git(t, home+"/sandbox/work", "commit", "--amend", "--allow-empty", "-qm", "amended")
	_, stderr = cli(t, "", 1, "collect")
	contains(t, stderr, "git merge-base failed")
	excludes(t, stderr, "No changes")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
	out, stderr = cli(t, "no\n", 1, "destroy")
	contains(t, out, "Type chosen")
	contains(t, stderr, "cancelled")

	// Even a complete Git checkout can be left by interrupted setup.
	put(t, home+"/sandbox/project.bundle", "unfinished")
	put(t, home+"/calls", "")
	_, stderr = cli(t, "", 1)
	contains(t, stderr, "hbox shell chosen")
	_, stderr = cli(t, "", 1, "collect")
	contains(t, stderr, "setup")
	check(t, git(t, ".", "for-each-ref", "refs/hbox"), "")
	cli(t, "chosen\n", 1, "destroy")
	excludes(t, read(t, home+"/calls"), "sandbox create", "sandbox delete", "herdr-core")
}

func TestUnknownBirthTime(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	t.env["BIRTH"] = "-"
	_, stderr := cli(t, "", 1)
	contains(t, stderr, "hbox spawn")
	excludes(t, read(t, home+"/calls"), "sandbox create")
	cli(t, "", 0, "spawn", "demo")
	absent(t, home+"/project")
}

func TestProjectName(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct {
		label, dir string
	}{
		{label: "long valid name", dir: strings.Repeat("A", 63)},
		{label: "too long for OpenShell", dir: strings.Repeat("a", 64)},
	} {
		test.Run(tc.label, func(test *testing.T) {
			t := localSession(test)
			home := t.home
			git(t, ".", "worktree", "add", "-q", "--detach", home+"/"+tc.dir)
			t.dir = t.path(home + "/" + tc.dir)
			cli(t, "", 0, "inspect")
			name := strings.TrimSpace(read(t, home+"/name"))
			want := strings.ToLower(tc.dir)
			if len(tc.dir) > 63 {
				project := strings.TrimSpace(read(t, home+"/project"))
				want = ("project-" + project)[:19]
			}
			check(t, name, want)
			cli(t, "", 0, "status", name)
		})
	}
}

func TestLocalVariant(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	cli(t, "", 0, "--variant=full")
	calls := read(t, t.home+"/calls")
	contains(t, calls, "--from "+testFullImage+" --cpu")
	excludes(t, calls, "skopeo")
}

func TestLocalPromptOptions(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	const task = "fix 'this'\n$(touch injected)"
	const image = "registry.example.org:5000/team/codex:dev"
	tool(t, "skopeo", "exit 4")
	out, stderr := cli(t, "", 0, "--size=l", "--image", image, task)
	contains(t, out, "reachable history", "hbox status demo")
	excludes(t, stderr, "Use --dirty")
	contains(t, out, image, "CPU 2", "memory 8Gi")
	checkMessage(t, task)
	calls := read(t, home+"/calls")
	contains(t, calls, "--from "+image+" --cpu 2 --memory 8Gi")
	excludes(t, calls, "skopeo")
	contains(t, calls, "herdr-core attach --history 1000 hbox-demo/t7")
	excludes(t, calls, "herdr-core send", "--name shell")

	t.env["MODE"] = "finished"
	out, _ = cli(t, "", 0, "status", "demo")
	contains(t, out, "codex finished (exit 0)", "shell missing")
	put(t, home+"/calls", "")
	for _, args := range [][]string{
		{"--dirty"}, {task}, {"--size", "S"}, {"--image", image}, {"--variant", "full"},
	} {
		_, stderr := cli(t, "", 1, args...)
		contains(t, stderr, "new session", "demo")
		excludes(t, stderr, task)
	}
	excludes(t, read(t, home+"/calls"), "sandbox create", "sandbox exec", "upload", "skopeo", "herdr-core")

	work := home + "/sandbox/work"
	put(t, work+"/result", "agent")
	git(t, work, "add", "result")
	git(t, work, "commit", "-qm", "result")
	tip := git(t, work, "rev-parse", "HEAD")
	cli(t, "", 0, "collect")
	check(t, git(t, ".", "rev-parse", "refs/hbox/demo/"+tip), tip)
	cli(t, "", 0)
	calls = read(t, home+"/calls")
	contains(t, calls, "herdr-core read hbox-demo/t7 --lines 1000")
	excludes(t, calls, "herdr-core run", "herdr-core send")
	excludes(t, calls, task, "sandbox create", "openshell sandbox upload ", "skopeo", "codex --no-daemon exec")
}

func TestSessionLeavesGlobalConfigUntouched(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	put(t, home+"/.ssh/shared", originalSSH)
	if err := os.Symlink("shared", home+"/"+config); err != nil {
		t.Fatal(err)
	}
	cli(t, "", 0, "inspect")
	cli(t, "demo\n", 0, "destroy")
	contains(t, read(t, home+"/calls"), "sandbox delete")
	check(t, read(t, home+"/"+config), originalSSH)
	absent(t, home+"/"+entry)
	absent(t, home+"/"+catalog)
}

func TestDirtyProject(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	work := home + "/sandbox/work"
	put(t, ".env", "historical")
	put(t, "removed", "old")
	put(t, "tracked", "old")
	git(t, ".", "add", ".")
	git(t, ".", "commit", "-qm", "parent")
	head := git(t, ".", "rev-parse", "HEAD")
	git(t, ".", "rm", "--cached", ".env")
	put(t, ".env", "local secret")
	put(t, ".gitignore", ".env\ntracked\n")
	put(t, ".git/info/exclude", "private\n")
	put(t, "private", "ignored")
	put(t, "tracked", "staged")
	git(t, ".", "add", "tracked")
	git(t, ".", "update-index", "--assume-unchanged", "tracked")
	put(t, "tracked", "disk")
	if err := os.Remove(t.path("removed")); err != nil {
		t.Fatal(err)
	}
	put(t, "sub/new", "\x00\xff")
	if err := os.Chmod(t.path("sub/new"), 0755); err != nil {
		t.Fatal(err)
	}
	index := read(t, ".git/index")
	t.env["TMPDIR"] = home + "/Demo"
	t.env["GIT_LITERAL_PATHSPECS"] = "1"
	t.dir = t.path("sub")
	out, stderr := cli(t, "", 0, "--dirty", "inspect")
	contains(t, stderr, "secrets")
	excludes(t, stderr, "Sending HEAD without local changes", "Use --dirty")
	contains(t, out, "snapshot", home+"/Demo", "sub/new", "removed")
	base := git(t, ".", "rev-parse", "refs/hbox-base/demo")
	check(t, git(t, work, "rev-parse", "work"), base)
	check(t, git(t, work, "show", "-s", "--format=%P", "HEAD"), head)
	check(t, git(t, work, "status", "--porcelain"), "")
	check(t, git(t, work, "ls-tree", "--name-only", "HEAD"), ".gitignore\nsub\ntracked")
	check(t, read(t, work+"/tracked"), "disk")
	check(t, read(t, work+"/sub/new"), "\x00\xff")
	contains(t, git(t, work, "ls-tree", "HEAD", "sub/new"), "100755")
	for _, path := range []string{".env", "removed", "private"} {
		absent(t, work+"/"+path)
	}
	git(t, ".", "gc", "--prune=now")
	put(t, work+"/result", "agent")
	git(t, work, "add", "result")
	git(t, work, "commit", "-qm", "result")
	tip := git(t, work, "rev-parse", "HEAD")
	put(t, work+"/tracked", "updated")
	var ref string
	for range 2 {
		out, msg := cli(t, "", 0, "collect")
		contains(t, msg, "merge", "snapshot")
		ref = git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
		check(t, git(t, ".", "rev-parse", ref+"^"), tip)
		check(t, out, "Review with: git --no-replace-objects diff "+base+" "+ref+"\n")
		check(t, git(t, ".", "diff", "--name-only", base, ref), "result\ntracked")
	}
	cli(t, "no\n", 1, "destroy")
	check(t, git(t, ".", "rev-parse", "refs/hbox-base/demo"), base)
	t.env["DELETE_STATUS"] = "7"
	cli(t, "demo\n", 1, "destroy", "demo")
	check(t, git(t, ".", "rev-parse", "refs/hbox-base/demo"), base)
	t.env["DELETE_STATUS"] = "0"
	cli(t, "demo\n", 0, "destroy", "demo")
	check(t, git(t, ".", "for-each-ref", "refs/hbox-base"), "")
	check(t, git(t, ".", "rev-parse", ref+"^^"), base)
	check(t, git(t, ".", "rev-parse", "HEAD"), head)
	check(t, git(t, ".", "symbolic-ref", "HEAD"), "refs/heads/main")
	check(t, read(t, "../.git/index"), index)
	check(t, read(t, "../tracked"), "disk")
	check(t, read(t, "../.env"), "local secret")
	absent(t, "../result")
}

func TestDirtyStagedOnlyVersion(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "tracked", "base")
	git(t, ".", "add", "tracked")
	git(t, ".", "commit", "-qm", "base")
	put(t, "tracked", "staged edit")
	git(t, ".", "add", "tracked")
	git(t, ".", "restore", "--source=HEAD", "--worktree", "tracked")

	_, msg := cli(t, "", 0, "spawn", "--dirty", "demo")
	contains(t, msg, "Sending HEAD without local changes", "staged")
	excludes(t, msg, "Use --dirty")
	check(t, git(t, t.home+"/sandbox/work", "rev-parse", "HEAD"), git(t, ".", "rev-parse", "HEAD"))
	check(t, git(t, ".", "show", ":tracked"), "staged edit")
}

func TestDirtyCleanAndCollision(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	cli(t, "", 2, "spawn", "--dirty", "--empty")
	cli(t, "", 2, "spawn", "--dirty", "owner/repo")
	_, clean := cli(t, "", 0, "spawn", "--dirty", "demo", "inspect")
	excludes(t, clean, "Sending HEAD without local changes", "Use --dirty")
	check(t, git(t, home+"/sandbox/work", "rev-parse", "HEAD"), git(t, ".", "rev-parse", "HEAD"))
	check(t, git(t, ".", "for-each-ref", "refs/hbox-base"), "")
	put(t, "change", "new")
	_, stderr := cli(t, "", 1, "spawn", "--dirty", "demo", "inspect")
	contains(t, stderr, "demo already exists")
	check(t, git(t, ".", "for-each-ref", "refs/hbox-base"), "")
	git(t, ".", "update-ref", "refs/hbox-base/other", "HEAD")
	put(t, home+"/calls", "")
	cli(t, "", 1, "spawn", "--dirty", "other", "inspect")
	excludes(t, read(t, home+"/calls"), "sandbox create")
	check(t, git(t, ".", "rev-parse", "refs/hbox-base/other"), git(t, ".", "rev-parse", "HEAD"))
}

func TestDirtyDestroyChangedRef(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "file", "local")
	cli(t, "", 0, "spawn", "--dirty", "demo", "inspect")
	git(t, ".", "update-ref", "refs/hbox-base/demo", "HEAD")
	_, stderr := cli(t, "demo\n", 1, "destroy", "demo")
	contains(t, stderr, "sandbox deleted", "refs/hbox-base/demo")
	check(t, git(t, ".", "rev-parse", "refs/hbox-base/demo"), git(t, ".", "rev-parse", "HEAD"))
}

func TestDirtyRequiresProject(test *testing.T) {
	test.Parallel()
	t := setup(test)
	home := t.home
	_, msg := cli(t, "", 1, "--dirty")
	contains(t, msg, "--dirty", "--empty NAME")
	git(t, ".", "init", "-q", "-b", "main", "demo")
	t.dir = t.path("demo")
	_, msg = cli(t, "", 1, "--dirty")
	contains(t, msg, "first commit")
	excludes(t, read(t, home+"/calls"), "openshell")
}

func TestDirtySeparateGitDir(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	git(t, ".", "init", "-q", "--separate-git-dir="+home+"/Demo/meta")
	git(t, ".", "config", "probe.private", "synthetic")
	_, msg := cli(t, "", 1, "spawn", "--dirty", "demo", "inspect")
	contains(t, msg, "Git metadata")
	excludes(t, read(t, home+"/calls"), "sandbox create")
}

func TestDirtyUnknownCreation(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "file", "change")
	tool(t, "openshell", `case "$2" in create|get) exit 7;; *) exit 99;; esac`)
	_, msg := cli(t, "", 1, "spawn", "--dirty", "demo", "inspect")
	contains(t, msg, "hbox status demo", "failed (7)")
	base := git(t, ".", "rev-parse", "refs/hbox-base/demo")
	_, msg = cli(t, "", 1, "spawn", "--dirty", "demo", "inspect")
	contains(t, msg, "hbox status demo")
	check(t, git(t, ".", "rev-parse", "refs/hbox-base/demo"), base)
}

func TestDirtySameSnapshotInAnotherClone(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	t.env["GIT_AUTHOR_DATE"] = "1797959643 +0100"
	t.env["GIT_COMMITTER_DATE"] = "1797959643 +0100"
	git(t, ".", "clone", "-q", ".", "../second")
	put(t, "file", "same")
	cli(t, "", 0, "spawn", "--dirty", "demo", "inspect")
	ref := "refs/hbox-base/demo"
	base := git(t, ".", "rev-parse", ref)
	t.dir = t.path("../second")
	put(t, "file", "same")
	out, msg := cli(t, "", 1, "spawn", "--dirty", "demo", "inspect")
	contains(t, out, base)
	contains(t, msg, "already exists")
	check(t, git(t, ".", "for-each-ref", ref), "")
	git(t, ".", "update-ref", ref, base)
	_, msg = cli(t, "demo\n", 1, "destroy", "demo")
	contains(t, msg, "sandbox deleted", "different worktree", "git update-ref --no-deref -d "+ref+" "+base)
	check(t, git(t, ".", "rev-parse", ref), base)
	check(t, git(t, home+"/Demo", "rev-parse", ref), base)
}

func TestDirtySparseCheckout(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	home := t.home
	put(t, "hidden/file", "original")
	put(t, "visible/file", "original")
	git(t, ".", "add", ".")
	git(t, ".", "commit", "-qm", "parent")
	put(t, "hidden/file", "staged")
	git(t, ".", "add", "hidden/file")
	git(t, ".", "sparse-checkout", "set", "visible")
	put(t, "hidden/file", "disk")
	put(t, "visible/file", "edited")
	_, msg := cli(t, "", 1, "spawn", "--dirty", "demo", "inspect")
	contains(t, msg, "sparse checkout")
	excludes(t, read(t, home+"/calls"), "sandbox create")
}

// Make the on-disk files match a replacement commit, while the actual HEAD
// that Git packs still contains the original tree.
func replaceHead(t *fixture, dir string) {
	t.Helper()
	put(t, filepath.Join(dir, "file"), "replacement\n")
	git(t, dir, "add", "file")
	tree := git(t, dir, "write-tree")
	replacement := git(t, dir, "commit-tree", tree, "-p", "HEAD^", "-m", "replacement")
	git(t, dir, "replace", "HEAD", replacement)
	check(t, git(t, dir, "status", "--porcelain", "--", "file"), "")
}

func TestDirtyReplacement(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "file", "original\n")
	git(t, ".", "add", "file")
	git(t, ".", "commit", "-qm", "original")
	replaceHead(t, ".")
	cli(t, "", 0, "spawn", "--dirty", "demo")
	check(t, read(t, t.home+"/sandbox/work/file"), "replacement\n")
	check(t, git(t, ".", "show", "HEAD:file"), "replacement")
}

func TestSetupReplacement(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	work := t.home + "/sandbox/work"
	// A custom image can already have a Git repository at the upload path.
	git(t, ".", "init", "-q", "-b", "work", work)
	put(t, "file", "local")
	put(t, t.home+"/other", "other")
	original := git(t, work, "hash-object", "-w", t.path("file"))
	other := git(t, work, "hash-object", "-w", t.home+"/other")
	git(t, work, "replace", original, other)
	cli(t, "", 0, "spawn", "--dirty", "demo")
	check(t, read(t, work+"/file"), "local")
	check(t, git(t, work, "show", "HEAD:file"), "other")
}

func TestCollectReplacement(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	cli(t, "", 0, "spawn", "demo")
	work := t.home + "/sandbox/work"
	put(t, work+"/file", "original\n")
	git(t, work, "add", "file")
	git(t, work, "commit", "-qm", "original")
	replaceHead(t, work)
	cli(t, "", 0, "collect", "demo")
	ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, git(t, ".", "show", ref+":file"), "replacement")
	cli(t, "", 0, "collect", "demo", "--into", "review")
	check(t, git(t, "review", "show", ref+":file"), "replacement")
	t.dir = t.home
	cli(t, "", 0, "collect", "demo")
	check(t, git(t, "demo", "show", ref+":file"), "replacement")
	check(t, git(t, work, "show", "HEAD:file"), "replacement")
}

func TestReviewReplacement(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "file", "original\n")
	git(t, ".", "add", "file")
	git(t, ".", "commit", "-qm", "original")
	cli(t, "", 0, "spawn", "demo")
	replaceHead(t, ".")
	put(t, t.home+"/sandbox/work/file", "agent\n")
	out, _ := cli(t, "", 0, "collect", "demo")
	diff, err := t.command(".", "bash", "-ec", strings.TrimPrefix(out, "Review with: ")).CombinedOutput()
	if err != nil {
		t.Fatalf("review: %v: %s", err, diff)
	}
	contains(t, string(diff), "-original", "+agent")
}

func TestDirtyBundleRefPath(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	const path = "refs/hbox-base/demo"
	put(t, path, "local")
	cli(t, "", 0, "spawn", "--dirty", "demo")
	check(t, read(t, t.home+"/sandbox/work/"+path), "local")
}

func TestDirtyPinChangedBeforePacking(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "file", "local")
	tool(t, "git", `if [[ "$*" == "bundle create "* ]]; then
    /usr/bin/git update-ref refs/hbox-base/demo HEAD
fi
exec /usr/bin/git "$@"`)
	_, msg := cli(t, "", 1, "spawn", "--dirty", "demo")
	contains(t, msg, "does not match snapshot")
	excludes(t, read(t, t.home+"/calls"), "sandbox create", "sandbox upload")
	check(t, git(t, ".", "rev-parse", "refs/hbox-base/demo"), git(t, ".", "rev-parse", "HEAD"))
}

func TestProjectRefFormats(test *testing.T) {
	for _, local := range []string{"files", "reftable"} {
		for _, remote := range []string{"files", "reftable"} {
			test.Run(local+"/"+remote, func(test *testing.T) {
				test.Parallel()
				t := localSession(test)
				if git(t, ".", "rev-parse", "--show-ref-format") == "--show-ref-format" {
					test.Skip("Git lacks configurable ref formats")
				}
				t.env["GIT_DEFAULT_REF_FORMAT"] = local
				git(t, ".", "clone", "-q", ".", "../client")
				t.dir = t.path("../client")
				check(t, git(t, ".", "rev-parse", "--show-ref-format"), local)
				put(t, "file", "staged")
				git(t, ".", "add", "file")
				put(t, "file", "disk")
				head := git(t, ".", "rev-parse", "HEAD")
				index := read(t, ".git/index")

				t.env["GIT_DEFAULT_REF_FORMAT"] = remote
				cli(t, "", 0, "spawn", "--dirty", "demo")
				work := t.home + "/sandbox/work"
				check(t, git(t, work, "rev-parse", "--show-ref-format"), remote)
				base := git(t, ".", "rev-parse", "refs/hbox-base/demo")
				check(t, git(t, work, "rev-parse", "HEAD"), base)
				check(t, read(t, work+"/file"), "disk")
				refs := git(t, work, "show-ref")
				agentIndex := read(t, work+"/.git/index")
				put(t, work+"/result", "agent")
				for range 2 {
					cli(t, "", 0, "collect", "demo")
				}
				ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
				check(t, git(t, ".", "diff", "--name-only", base, ref), "result")
				check(t, git(t, ".", "rev-parse", "HEAD"), head)
				check(t, read(t, ".git/index"), index)
				check(t, read(t, "file"), "disk")
				cli(t, "", 0, "collect", "demo", "--into", "review")
				check(t, git(t, "review", "rev-parse", "HEAD"), base)
				check(t, git(t, "review", "show", ref+":result"), "agent")
				check(t, git(t, work, "symbolic-ref", "HEAD"), "refs/heads/work")
				check(t, git(t, work, "show-ref"), refs)
				check(t, read(t, work+"/.git/index"), agentIndex)
			})
		}
	}
}
