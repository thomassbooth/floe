package e2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Opening a window looks up the directory of the window it opens from. On
// macOS that runs lsof, which can be slow on a busy machine. Every other
// window must keep working while it does.
func TestASlowDirectoryLookupDoesNotFreezeFloe(t *testing.T) {
	bin := t.TempDir()
	slow := "#!/bin/sh\nsleep 2\n"
	if err := os.WriteFile(filepath.Join(bin, "lsof"), []byte(slow), 0o755); err != nil {
		t.Fatal(err)
	}
	tm := launchWith(t, options{w: 100, h: 30, env: []string{"PATH=" + bin + ":" + os.Getenv("PATH")}})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.prefix("|")
	start := time.Now()
	tm.prefix("h")
	tm.typeLine("echo still-$((1+1))")
	tm.waitFor("still-2")
	if lag := time.Since(start); lag > 500*time.Millisecond {
		t.Fatalf("window 1 answered %v after the split", lag.Round(time.Millisecond))
	}
	tm.waitFor(" 2 sh ")
}
