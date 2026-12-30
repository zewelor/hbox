package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectEmpty(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	t.dir = t.home
	put(t, "input", "outside")
	cli(t, "", 0, "spawn", "--empty", "--input", "input", "demo")
	work := "sandbox/work"
	git(t, ".", "init", "-q", work)
	put(t, work+"/.gitignore", "*.out\n")
	put(t, work+"/wynik ą.out", "result")
	if err := os.Symlink("../inputs/input", t.path(work+"/link")); err != nil {
		t.Fatal(err)
	}
	t.env["TAR_OPTIONS"] = "--dereference --exclude=*.out"
	out, msg := cli(t, "", 0, "collect", "demo")
	contains(t, msg, "ignored", "secrets")
	contains(t, out, "demo/work.tar")
	excludes(t, out, "Review with:")
	delete(t.env, "TAR_OPTIONS")
	entries, err := os.ReadDir(t.path("demo"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "work.tar" {
		t.Fatalf("unexpected files: %v %v", entries, err)
	}
	info, err := entries[0].Info()
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private archive: %v %v", info, err)
	}
	list, err := t.command(".", "tar", "-tvf", "demo/work.tar").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(list), "work/.git/config", "work/link -> ../inputs/input")
	excludes(t, string(list), "work/inputs/", "work/.codex")
	data, err := t.command(".", "tar", "-xOf", "demo/work.tar", "work/wynik ą.out").Output()
	if err != nil {
		t.Fatal(err)
	}
	check(t, string(data), "result")
	_, msg = cli(t, "", 1, "collect", "demo")
	contains(t, msg, "already exists", "--into")
	excludes(t, msg, "inside")
}

func TestCollectEmptyInto(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	if err := os.Mkdir(t.home+"/sandbox/work", 0700); err != nil {
		t.Fatal(err)
	}
	_, msg := cli(t, "", 1, "collect", "demo")
	contains(t, msg, "--into")
	excludes(t, read(t, t.home+"/calls"), "sandbox exec")
	tool(t, "git", "exit 97")
	out, _ := cli(t, "", 0, "collect", "demo", "--into", "../result")
	contains(t, out, "result/work.tar")
	list, err := t.command(".", "tar", "-tf", "../result/work.tar").Output()
	if err != nil {
		t.Fatal(err)
	}
	check(t, string(list), "work/\n")
}

func TestCollectArchiveFailure(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct{ mode, want string }{
		{"changed ID", "Sandbox changed"},
		{"missing", "Expected a real directory"},
		{"link", "Expected a real directory"},
		{"tar unavailable", "failed (127)"},
		{"tar error", "failed (2)"},
		{"truncated", "unexpected EOF"},
		{"header only", "unexpected EOF"},
		{"one zero block", "unexpected EOF"},
		{"empty stream", "unexpected EOF"},
		{"late collision", "already exists"},
		{"interrupt", ""},
	} {
		test.Run(tc.mode, func(test *testing.T) {
			t := setup(test)
			projectGateway(t)
			put(t, "sandbox/inputs/input", "private")
			if tc.mode != "link" && tc.mode != "missing" {
				put(t, "sandbox/work/file", "content")
			}
			code := 1
			switch tc.mode {
			case "changed ID":
				put(t, "next-id", "other")
			case "link":
				if err := os.Symlink("inputs", t.path("sandbox/work")); err != nil {
					t.Fatal(err)
				}
			case "tar unavailable":
				tool(t, "tar", "exit 127")
			case "tar error":
				tool(t, "tar", `/usr/bin/tar "$@"; exit 2`)
			case "truncated":
				tool(t, "tar", `/usr/bin/tar "$@" | head -c 1026`)
			case "header only":
				tool(t, "tar", `/usr/bin/tar "$@" | head -c 512`)
			case "one zero block":
				// Directory, one regular file header and its data, then just one zero block.
				tool(t, "tar", `/usr/bin/tar --format=ustar "$@" | head -c 2048`)
			case "empty stream":
				tool(t, "tar", "exit 0")
			case "late collision":
				tool(t, "mv", `touch demo; exec /usr/bin/mv "$@"`)
			case "interrupt":
				// Keep the transfer in flight until hbox receives SIGINT and
				// cancels the child. An immediate exit races signal delivery.
				tool(t, "openshell", `if [[ "$2" == get ]]; then echo "$BOX"; exit 0; fi
echo partial
kill -INT "$PPID"
exec sleep 8`)
				code = 130
			}
			out, msg := cli(t, "", code, "collect", "demo")
			check(t, out, "")
			if tc.want != "" {
				contains(t, msg, tc.want)
			}
			if tc.mode == "late collision" {
				check(t, read(t, "demo"), "")
			} else {
				absent(t, "demo")
			}
			if paths, err := filepath.Glob(t.path(".hbox-*")); err != nil || len(paths) > 0 {
				t.Fatalf("partial files: %v %v", paths, err)
			}
		})
	}
}
