package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
)

type cancelAfterWrite struct {
	cancel context.CancelFunc
	data   strings.Builder
}

func (w *cancelAfterWrite) Write(p []byte) (int, error) {
	n, err := w.data.Write(p)
	w.cancel()
	return n, err
}

func TestCopyInputCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dst := &cancelAfterWrite{cancel: cancel}
	src := io.MultiReader(strings.NewReader("one"), strings.NewReader("two"))
	if err := copyInput(ctx, dst, src, 6); !errors.Is(err, context.Canceled) {
		t.Fatalf("copied %q, got %v, want cancellation after first write", dst.data.String(), err)
	}
	check(t, dst.data.String(), "one")
}

func TestCopyInputSizeChange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, data string }{
		{"grew", "abcde"},
		{"shrank", "ab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.NewReader(tc.data)
			err := copyInput(t.Context(), io.Discard, src, 3)
			if err == nil || !strings.Contains(err.Error(), "size changed") {
				t.Fatalf("expected size change, got %v", err)
			}
			if n := len(tc.data) - src.Len(); n > 4 {
				t.Fatalf("read %d bytes, want at most the initial size plus one", n)
			}
		})
	}
}

func TestSpawnInputs(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	const zip = "PK\x03\x04\x00\xff\n"
	const report = "team's report $(touch injected).txt"
	const prompt = "--input is literal here"
	put(t, "file", "committed")
	put(t, ".gitignore", "*.zip\n")
	git(t, ".", "add", "file", ".gitignore")
	git(t, ".", "commit", "-qm", "project")
	put(t, "file", "local edit")
	put(t, "data/images.zip", zip)
	put(t, "data/private", "do not send")
	put(t, "manifest.json", "{}")
	put(t, t.home+"/"+report, "report")
	t.dir = t.path("data")
	out, _ := cli(t, "", 0, "spawn", "--input", "images.zip", "demo",
		"--input=../manifest.json", "--input", t.home+"/"+report, "--", prompt)

	before, _, ok := strings.Cut(out, "Starting bundle upload")
	if !ok {
		t.Fatalf("missing bundle upload in %q", out)
	}
	contains(t, before, "demo on "+string(testGateway), uid)
	inputs := t.home + "/sandbox/inputs/"
	check(t, read(t, inputs+"images.zip"), zip)
	check(t, read(t, inputs+"manifest.json"), "{}")
	check(t, read(t, inputs+report), "report")
	absent(t, t.home+"/sandbox/.hbox-inputs")
	absent(t, inputs+"private")
	absent(t, "injected")
	check(t, read(t, t.home+"/sandbox/work/file"), "committed")
	check(t, git(t, t.home+"/sandbox/work", "status", "--porcelain"), "")
	checkMessage(t, prompt)
	contains(t, out, "/sandbox/inputs", "images.zip", "manifest.json", report)
	calls := read(t, t.home+"/calls")
	excludes(t, calls, "private")
	if strings.Count(calls, "sandbox upload ") != 2 {
		t.Fatalf("want one Git bundle and one input directory, got %s", calls)
	}
}

func TestInputFilenames(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	names := []string{" ", ".hidden", "line\nbreak", "a\\b", "zażółć"}
	args := []string{"spawn", "--empty", "demo"}
	for _, name := range names {
		put(t, name, name)
		args = append(args, "--input", name)
	}
	cli(t, "", 0, args...)
	for _, name := range names {
		check(t, read(t, t.home+"/sandbox/inputs/"+name), name)
	}
}

func TestEmptySpawnInputs(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	t.dir = t.home
	put(t, "-input", "")
	cli(t, "", 0, "spawn", "--empty", "--input=-input", "demo")
	check(t, read(t, "sandbox/inputs/-input"), "")
	excludes(t, read(t, "calls"), "project.bundle", "hbox-base=")
	contains(t, read(t, "calls"), "herdr-core run")
}

func TestDirtySpawnInputs(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, ".gitignore", "images.zip\n")
	put(t, "images.zip", "data")
	put(t, "edit", "snapshot")
	cli(t, "", 0, "spawn", "--dirty", "--input", "images.zip", "demo")
	check(t, read(t, t.home+"/sandbox/inputs/images.zip"), "data")
	work := t.home + "/sandbox/work"
	check(t, git(t, work, "ls-tree", "--name-only", "HEAD"), ".gitignore\nedit")
}

func TestSpawnInputsChangedSandbox(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "report", "private")
	put(t, t.home+"/next-id", "replacement")
	_, msg := cli(t, "", 1, "spawn", "--input", "report", "demo")
	contains(t, msg, "Sandbox changed", uid)
	absent(t, t.home+"/sandbox/.hbox-inputs")
	absent(t, t.home+"/sandbox/inputs")
	excludes(t, read(t, t.home+"/calls"), "herdr-core run")
}

func TestInterruptedInputUpload(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct {
		signal string
		code   int
	}{{"INT", 130}, {"TERM", 143}} {
		test.Run(tc.signal, func(test *testing.T) {
			t := localSession(test)
			put(t, "report", "data")
			tool(t, "after-upload", `kill -`+tc.signal+` "$PPID"`)
			out, _ := cli(t, "", tc.code, "spawn", "--empty", "--input", "report", "demo")
			contains(t, out, "demo", string(testGateway), uid)
			calls := read(t, t.home+"/calls")
			contains(t, calls, "sandbox upload")
			absent(t, t.home+"/sandbox/inputs")
			excludes(t, calls, "herdr-core run")
			absent(t, t.home+"/auth-init")
		})
	}
}

func TestInputSandboxChangedBeforeLaunch(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "report", "approved")
	// A second client replaces the sandbox after publication, during Herdr setup.
	tool(t, "herdr-core", `case "$*" in
 "machine ls")
   mv "$HOME/sandbox" "$HOME/original"
   mkdir -p "$HOME/sandbox/work"
   echo replacement > "$HOME/box-id"
   echo '{"machines":[]}';;
 "machine add "*|run*) ;;
 *) exit 97;;
esac`)
	_, msg := cli(t, "", 1, "spawn", "--empty", "--input", "report", "demo", "read the report")
	contains(t, msg, "Sandbox changed")
	check(t, read(t, t.home+"/original/inputs/report"), "approved")
	absent(t, t.home+"/sandbox/inputs")
	excludes(t, read(t, t.home+"/calls"), "herdr-core run", "read the report")
}

func TestInputUploadChangedSandbox(test *testing.T) {
	test.Parallel()
	for _, when := range []string{"during mkdir", "after upload", "during verification"} {
		test.Run(when, func(test *testing.T) {
			t := localSession(test)
			put(t, "notes", "one")
			put(t, "report", "two")
			switch when {
			case "during mkdir":
				put(t, t.home+"/next-id", "replacement")
			case "after upload":
				tool(t, "after-upload", `echo replacement > "$HOME/box-id"`)
			case "during verification":
				tool(t, "sha256sum", `echo replacement > "$HOME/box-id"
exec /usr/bin/sha256sum "$@"`)
			}
			_, msg := cli(t, "", 1, "spawn", "--empty", "--input", "notes", "--input", "report", "demo")
			contains(t, msg, "Sandbox changed", uid)
			excludes(t, msg, "hbox shell")
			calls := read(t, t.home+"/calls")
			excludes(t, calls, "herdr-core run")
			absent(t, t.home+"/auth-init")
			if when == "during mkdir" {
				excludes(t, calls, "sandbox upload")
			}
			if when != "during verification" {
				absent(t, t.home+"/sandbox/inputs")
			}
		})
	}
}

func TestInvalidSpawnInputs(test *testing.T) {
	test.Parallel()
	t := localSession(test)
	put(t, "one/file", "first")
	put(t, "two/file", "second")
	put(t, "invalid\xff", "data")
	if err := os.Symlink("one/file", t.path("link")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path string }{
		{"missing", "unknown"},
		{"directory", "one"},
		{"symlink", "link"},
		{"special file", "/dev/null"},
		{"invalid encoding", "invalid\xff"},
		{"duplicate", "one/file"},
		{"same basename", "two/file"},
	} {
		test.Run(tc.name, func(test *testing.T) {
			t := t.subtest(test)
			_, msg := cli(t, "", 1, "spawn", "--input", "one/file", "--input", tc.path, "demo")
			contains(t, msg, strconv.Quote(tc.path))
			excludes(t, read(t, t.home+"/calls"), "sandbox create", "sandbox upload", "herdr-core run")
		})
	}
}

func TestSpawnInputFailure(test *testing.T) {
	test.Parallel()
	for _, tc := range []struct{ name, afterCopy, message string }{
		{"interrupted", "rm second; exit 23", "failed (23)"},
		{"corrupt first", "printf ONE > first", "checksum"},
		{"corrupt second", "printf TWO > second", "checksum"},
		{"missing", "rm second", "second"},
		{"extra", "touch .extra", "unexpected"},
		{"collision", `mkdir "$HOME/sandbox/inputs"`, "/sandbox/inputs"},
	} {
		test.Run(tc.name, func(test *testing.T) {
			test.Parallel()
			t := localSession(test)
			put(t, "first", "one")
			put(t, "second", "two")
			tool(t, "after-upload", tc.afterCopy)
			_, msg := cli(t, "", 1, "spawn", "--empty", "demo", "--input", "first", "--input", "second", "work")
			contains(t, msg, tc.message, uid)
			if tc.name == "collision" {
				entries, err := os.ReadDir(t.home + "/sandbox/inputs")
				if err != nil || len(entries) != 0 {
					t.Fatalf("expected empty inputs directory, got %v, %v", entries, err)
				}
			} else {
				absent(t, t.home+"/sandbox/inputs")
			}
			excludes(t, read(t, t.home+"/calls"), "herdr-core run")
			absent(t, t.home+"/auth-init")
		})
	}
}

func TestSpawnExistingInputs(test *testing.T) {
	test.Parallel()
	for _, dir := range []string{"inputs", ".hbox-inputs"} {
		test.Run(dir, func(test *testing.T) {
			t := localSession(test)
			existing := t.home + "/sandbox/" + dir + "/report"
			put(t, existing, "keep")
			put(t, "report", "new")
			_, msg := cli(t, "", 1, "spawn", "--empty", "demo", "--input", "report")
			contains(t, msg, "/sandbox/"+dir, uid)
			check(t, read(t, existing), "keep")
			excludes(t, read(t, t.home+"/calls"), "sandbox upload", "herdr-core run")
			absent(t, t.home+"/auth-init")
		})
	}
}
