package main

import (
	"os"
	"strings"
	"testing"
)

func outsideSession(test *testing.T) *fixture {
	test.Helper()
	t := localSession(test)
	cli(t, "", 0, "spawn", "demo", "-d", "-m", "edit")
	t.dir = t.home
	return t
}

func TestAutomaticReview(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	data := t.home + "/agent's $data"
	t.env["XDG_DATA_HOME"] = data
	dest := data + "/hbox/reviews/demo-" + testGateway.deviceKey(uid)
	base := git(t, "Demo", "rev-parse", "HEAD")
	work := t.home + "/sandbox/work"
	put(t, work+"/file", "committed")
	git(t, work, "add", "file")
	git(t, work, "commit", "-qm", "result")
	put(t, work+"/extra", "pending")
	collect := func() string {
		t.Helper()
		out, msg := cli(t, "", 0, "collect", "demo")
		contains(t, msg, "Saved review copy in "+dest+"\n", "hbox destroy", "manually", "elsewhere")
		contains(t, out, "Review with: git -C '", " diff "+base+" refs/hbox/demo/")
		diff, err := t.command(".", "bash", "-ec", strings.TrimPrefix(out, "Review with: ")).CombinedOutput()
		if err != nil {
			t.Fatalf("review: %v: %s", err, diff)
		}
		contains(t, string(diff), "+committed", "+pending")
		fields := strings.Fields(out)
		return fields[len(fields)-1]
	}
	first := collect()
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
	t.dir = t.TempDir()
	put(t, work+"/extra", "pending again")
	tool(t, "git", `exec /usr/bin/git "$@"`)
	second := collect()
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
			root := t.home + "/.local/share/hbox/reviews/demo-"
			old := root + testGateway.deviceKey(uid)
			next := root + testGateway.deviceKey("another")
			var refs string
			if stage == "retry" {
				put(t, "sandbox/work/file", "original")
				cli(t, "", 0, "collect", "demo")
				refs = git(t, old, "show-ref")
			}
			// The name and launch commit stay the same while exec switches sessions.
			put(t, "next-id", "another")
			put(t, "sandbox/work/file", "replacement")
			out, msg := cli(t, "", 1, "collect", "demo")
			check(t, out, "")
			contains(t, msg, "Sandbox changed")
			excludes(t, msg, "Saved review copy")
			absent(t, next)
			if stage == "retry" {
				check(t, git(t, old, "show-ref"), refs)
			} else {
				absent(t, old)
			}
			cli(t, "", 0, "collect", "demo")
			ref := git(t, next, "for-each-ref", "--format=%(refname)", "refs/hbox/demo")
			check(t, git(t, next, "show", ref+":file"), "replacement")
		})
	}
}

func checkNoReviews(t *fixture) {
	t.Helper()
	entries, err := os.ReadDir(t.home + "/.local/share/hbox/reviews")
	if err != nil && !os.IsNotExist(err) || len(entries) != 0 {
		t.Fatalf("review files left behind: %v, %v", entries, err)
	}
}

func TestReviewDestination(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	dest := t.home + "/.local/share/hbox/reviews/demo-" + testGateway.deviceKey(uid)
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "No changes")
	checkNoReviews(t)
	put(t, "sandbox/work/file", "pending")
	t.env["TRUNCATE_BUNDLE"] = "1"
	cli(t, "", 1, "collect", "demo")
	checkNoReviews(t)
	delete(t.env, "TRUNCATE_BUNDLE")
	t.env["XDG_DATA_HOME"] = "relative"
	cli(t, "", 0, "collect", "demo")
	absent(t, "relative")
	t.env["XDG_DATA_HOME"] = ""
	cli(t, "", 0, "collect", "demo")
	moved := dest + "-moved"
	put(t, "sandbox/work/file", "changed")
	before := git(t, dest, "show-ref")
	reject := func() {
		t.Helper()
		_, msg := cli(t, "", 1, "collect", "demo")
		contains(t, msg, "hbox collect demo --into ./review")
		check(t, git(t, moved, "show-ref"), before)
	}
	original := git(t, dest, "config", "hbox.review")
	git(t, dest, "config", "hbox.review", "different")
	_, msg = cli(t, "", 1, "collect", "demo")
	contains(t, msg, "hbox collect demo --into ./review")
	check(t, git(t, dest, "show-ref"), before)
	git(t, dest, "config", "hbox.review", original)
	if err := os.Rename(dest, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, dest); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	git(t, ".", "clone", "-q", "Demo", dest)
	if err := os.Chmod(dest, 0700); err != nil {
		t.Fatal(err)
	}
	reject()
	check(t, git(t, dest, "for-each-ref", "refs/hbox"), "")
	if err := os.Rename(dest+"/.git/config", dest+"/.git/config.old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved+"/.git/config", dest+"/.git/config"); err != nil {
		t.Fatal(err)
	}
	reject()
	check(t, git(t, dest, "for-each-ref", "refs/hbox"), "")
	if err := os.Rename(dest+"/.git", dest+"/saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved+"/.git", dest+"/.git"); err != nil {
		t.Fatal(err)
	}
	reject()
}

func TestReviewMissingBase(test *testing.T) {
	test.Parallel()
	t := outsideSession(test)
	put(t, "sandbox/work/file", "pending")
	cli(t, "", 0, "collect", "demo")
	dest := t.home + "/.local/share/hbox/reviews/demo-" + testGateway.deviceKey(uid)
	// Keep the session config and refs but simulate a lost object store.
	objects := dest + "/.git/objects"
	if err := os.Rename(objects, objects+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(objects+"/pack", 0700); err != nil {
		t.Fatal(err)
	}
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "cannot verify review base", "hbox collect demo --into ./review")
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
	check(t, imported, "Review with: git diff "+base+" "+ref+"\n")
	check(t, git(t, ".", "show", ref+":file"), "pending")
	check(t, git(t, ".", "rev-parse", "HEAD"), base)
	t.dir = t.home
	git(t, ".", "init", "-q", "other")
	t.dir = t.home + "/other"
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "hbox collect demo --into ./review")
	absent(t, t.home+"/.local/share/hbox/reviews")
	cli(t, "", 0, "collect", "demo", "--into", "review")
	cli(t, "", 1, "collect", "demo", "--into", "review")
	t.dir = t.path("review")
	out, _ := cli(t, "", 0, "collect", "demo")
	contains(t, out, "Review with: git diff ")
}

func TestRedirectedReview(test *testing.T) {
	test.Parallel()
	for _, part := range []string{"refs/hbox", "logs"} {
		test.Run(part, func(test *testing.T) {
			t := outsideSession(test)
			put(t, "sandbox/work/file", "one")
			cli(t, "", 0, "collect", "demo")
			dest := t.home + "/.local/share/hbox/reviews/demo-" + testGateway.deviceKey(uid)
			git(t, dest, "config", "core.logAllRefUpdates", "always")
			path := dest + "/.git/" + part
			other := t.TempDir()
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, path); err != nil {
				t.Fatal(err)
			}
			put(t, "sandbox/work/file", "two")
			_, msg := cli(t, "", 1, "collect", "demo")
			contains(t, msg, "hbox collect demo --into ./review")
			if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
				t.Fatalf("redirected writes: %v, %v", entries, err)
			}
		})
	}
}
