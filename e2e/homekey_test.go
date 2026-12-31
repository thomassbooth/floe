package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHomeGoesToTheStartInLess(t *testing.T) {
	t.Parallel()
	var lines strings.Builder
	for i := range 200 {
		fmt.Fprintf(&lines, "line-%d\n", i+1)
	}
	file := filepath.Join(t.TempDir(), "lines")
	if err := os.WriteFile(file, []byte(lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tm := launch(t, 80, 12)
	tm.waitPrompts(1)
	// In the shell's place, less is no job that a busy Mac could stop as it starts.
	tm.typeLine("clear; LESS= exec less '" + file + "'")
	tm.waitFor("│line-1 ")
	tm.send("G")
	tm.waitFor("│line-200 ")
	tm.send("\x1b[H")
	tm.waitFor("│line-1 ")
}
