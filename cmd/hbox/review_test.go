package main

import (
	"os"
	"strings"
	"testing"
)

func outsideSession(test *testing.T) *fixture {
	test.Helper()
	t := localSession(test)
	cli(t, "", 0, "spawn", "demo", "edit")
	t.dir = t.home
	return t
}

func TestCollectOutsideRepository(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	dest := t.path("demo")
	t.env["XDG_DATA_HOME"] = t.path("data")
	t.env["GIT_NO_REPLACE_OBJECTS"] = "1"
	base := git(t, "Demo", "rev-parse", "HEAD")
	work := t.home + "/sandbox/work"
	put(t, work+"/file", "committed")
	git(t, work, "add", "file")
	git(t, work, "commit", "-qm", "result")
	put(t, work+"/extra", "pending")
	collect := func(prefix string) string {
		t.Helper()
		out, msg := cli(t, "", 0, "collect", "demo")
		if t.dir == t.home {
			contains(t, msg, "Saved review copy in demo")
		} else {
			excludes(t, msg, "Saved review copy")
		}
		contains(t, out, "Review with: "+prefix+" --no-replace-objects diff "+base+" refs/hbox/demo/")
		diff, err := t.command(".", "bash", "-ec", strings.TrimPrefix(out, "Review with: ")).CombinedOutput()
		if err != nil {
			t.Fatalf("review: %v: %s", err, diff)
		}
		contains(t, string(diff), "+committed", "+pending")
		fields := strings.Fields(out)
		return fields[len(fields)-1]
	}
	first := collect("git -C 'demo'")
	absent(t, ".git")
	absent(t, "data/hbox")
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private copy: %v %v", info, err)
	}
	check(t, git(t, dest, "rev-parse", "HEAD"), base)
	check(t, git(t, dest, "remote"), "")
	check(t, git(t, dest, "branch", "--show-current"), "")
	check(t, git(t, dest, "rev-parse", first+"^"), git(t, work, "rev-parse", "HEAD"))
	git(t, dest, "switch", "-qc", "mine", first)
	put(t, dest+"/extra", "staged")
	git(t, dest, "add", "extra")
	put(t, dest+"/extra", "local")
	index := read(t, dest+"/.git/index")
	t.dir = dest
	put(t, work+"/extra", "pending again")
	tool(t, "git", `exec /usr/bin/git "$@"`)
	second := collect("git")
	contains(t, read(t, t.home+"/calls"), "\ngit bundle create - HEAD ^"+base+"\n")
	check(t, git(t, dest, "show", first+":extra"), "pending")
	check(t, git(t, dest, "show", second+":extra"), "pending again")
	check(t, git(t, dest, "branch", "--show-current"), "mine")
	check(t, git(t, dest, "rev-parse", "HEAD"), git(t, dest, "rev-parse", first))
	check(t, read(t, dest+"/extra"), "local")
	check(t, read(t, dest+"/.git/index"), index)
	cli(t, "demo\n", 0, "destroy", "demo")
	check(t, git(t, dest, "diff", "--name-only", base, second), "extra\nfile")
}

func TestReviewSessionChanged(test *testing.T) {
	test.Parallel()
	for _, stage := range []string{"first", "retry"} {
		test.Run(stage, func(test *testing.T) {
			t := outsideSession(test)
			dest := t.path("demo")
			var refs string
			if stage == "retry" {
				put(t, "sandbox/work/file", "original")
				cli(t, "", 0, "collect", "demo")
				t.dir = dest
				refs = git(t, dest, "show-ref")
			}
			// The name and launch commit stay the same while exec switches sessions.
			put(t, t.home+"/next-id", "another")
			put(t, t.home+"/sandbox/work/file", "replacement")
			out, msg := cli(t, "", 1, "collect", "demo")
			check(t, out, "")
			contains(t, msg, "Sandbox changed")
			excludes(t, msg, "Saved review copy")
			if stage == "retry" {
				check(t, git(t, dest, "show-ref"), refs)
			} else {
				absent(t, dest)
			}
		})
	}
}

func TestCollectCollision(test *testing.T) {
	test.Parallel()
	for _, kind := range []string{"empty", "file", "symlink", "clone"} {
		test.Run(kind, func(test *testing.T) {
			t := outsideSession(test)
			put(t, "sandbox/work/file", "pending")
			switch kind {
			case "empty":
				if err := os.Mkdir(t.path("demo"), 0700); err != nil {
					t.Fatal(err)
				}
			case "file":
				put(t, "demo", "keep")
			case "symlink":
				if err := os.Symlink("missing", t.path("demo")); err != nil {
					t.Fatal(err)
				}
			case "clone":
				git(t, ".", "clone", "-q", "Demo", "demo")
			}
			before, err := os.Lstat(t.path("demo"))
			if err != nil {
				t.Fatal(err)
			}
			put(t, "calls", "")
			out, msg := cli(t, "", 1, "collect", "demo")
			check(t, out, "")
			contains(t, msg, "demo already exists", "inside", "hbox collect demo", "--into")
			excludes(t, read(t, "calls"), "sandbox exec")
			after, err := os.Lstat(t.path("demo"))
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("destination replaced or removed: %v", err)
			}
			if kind == "clone" {
				check(t, git(t, "demo", "for-each-ref", "refs/hbox"), "")
			}
		})
	}
}

func TestCollectLateCollision(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	put(t, "sandbox/work/file", "pending")
	// Occupy the destination at publication, after any checks by hbox.
	tool(t, "mv", `mkdir demo
exec /usr/bin/mv "$@"`)
	out, msg := cli(t, "", 1, "collect", "demo")
	check(t, out, "")
	contains(t, msg, "demo already exists", "inside", "hbox collect demo", "--into")
	excludes(t, msg, "Saved review copy")
	if entries, err := os.ReadDir(t.path("demo")); err != nil || len(entries) != 0 {
		t.Fatalf("expected empty destination: %v, %v", entries, err)
	}
}

func TestReviewDestination(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	t.dir = t.TempDir()
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "No changes")
	absent(t, "demo")
	put(t, t.home+"/sandbox/work/file", "pending")
	t.env["TRUNCATE_BUNDLE"] = "1"
	_, msg = cli(t, "", 1, "collect", "demo")
	contains(t, msg, "git bundle failed")
	if entries, err := os.ReadDir(t.dir); err != nil || len(entries) != 0 {
		t.Fatalf("expected empty parent after failed transfer: %v, %v", entries, err)
	}
}

func TestReviewDiscovery(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	put(t, "sandbox/work/file", "pending")
	cli(t, "", 1, "collect")
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_OBJECT_DIRECTORY", "GIT_INDEX_FILE"} {
		t.env[key] = "missing"
		cli(t, "", 1, "collect", "demo")
		delete(t.env, key)
	}
	tool(t, "git", `if [[ "$*" == "rev-parse --git-dir" ]]; then echo "unexpected failure" >&2; exit 128; fi
exec /usr/bin/git "$@"`)
	_, failure := cli(t, "", 1, "collect", "demo")
	contains(t, failure, "unexpected failure")
	if err := os.Remove(t.path("git")); err != nil {
		t.Fatal(err)
	}
	put(t, "broken/.git/HEAD", "broken")
	t.dir = t.home + "/broken"
	cli(t, "", 1, "collect", "demo")
	t.dir = t.home
	git(t, ".", "clone", "-q", "Demo", "clone")
	t.dir = t.home + "/clone"
	git(t, ".", "remote", "remove", "origin")
	base := git(t, ".", "rev-parse", "HEAD")
	imported, _ := cli(t, "", 0, "collect", "demo")
	ref := git(t, ".", "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
	check(t, imported, "Review with: git --no-replace-objects diff "+base+" "+ref+"\n")
	check(t, git(t, ".", "show", ref+":file"), "pending")
	check(t, git(t, ".", "rev-parse", "HEAD"), base)
	t.dir = t.home
	git(t, ".", "init", "-q", "other")
	t.dir = t.home + "/other"
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "hbox collect demo --into ./review")
	absent(t, "demo")
	cli(t, "", 0, "collect", "demo", "--into", "review")
	cli(t, "", 1, "collect", "demo", "--into", "review")
	t.dir = t.path("review")
	out, _ := cli(t, "", 0, "collect", "demo")
	contains(t, out, "Review with: git --no-replace-objects diff ")
}
