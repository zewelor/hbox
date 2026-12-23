package main

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

func TestZshCompletion(t *testing.T) {
	t.Parallel()
	// Go cannot track files opened by Zsh for test cache invalidation.
	for _, path := range []string{"../../.zshrc.d/hbox.zsh", "testdata/completion.zsh"} {
		if _, err := os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}

	// ZLE needs a terminal even when the test supplies all keystrokes.
	cmd := exec.CommandContext(t.Context(), "script", "-qec", "zsh -f testdata/completion.zsh", "/dev/null")
	cmd.Env = []string{"HOME=" + t.TempDir(), "TERM=xterm", "PATH=/usr/bin:/bin", "SHELL=/bin/sh"}
	out, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("corrections (errors:")) {
		t.Fatalf("Zsh completion (script error %v):\n%s", err, out)
	}
}
