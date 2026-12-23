package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These come before Codex's first session, so without them it seems at rest.
func TestCodexWaitingToStartNeedsSomeone(t *testing.T) {
	for name, screen := range map[string]string{
		"sign in": "Choose how you want to use Codex.\n\n> 1. Sign in with ChatGPT\n  2. Sign in another way\n  Press enter to continue",
		"trust":   "Trust this folder? Codex can read, edit, and run files here.\nYour trust decision will be saved.",
	} {
		t.Run(name, func(t *testing.T) {
			tm := launch(t, 100, 30)
			tm.waitPrompts(1)
			script := filepath.Join(t.TempDir(), "codex")
			if err := os.WriteFile(script, []byte("#!/bin/sh\ncat <<'X'\n"+screen+"\nX\nread -r line\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			tm.typeLine(script)
			tm.waitUntil("codex to need someone", func(string) bool {
				return strings.Contains(tm.mustFloe("agent", "list"), "blocked")
			})
		})
	}
}
