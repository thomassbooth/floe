package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheWordsOfAWindowWithoutASandboxFitItAndHoldNothingThatMovesTheCursor(t *testing.T) {
	t.Parallel()
	for _, width := range []int{20, 40, 80, 200} {
		words := unboxedWords("fsb cannot start a sandbox in /home/\x1b[2Jme/a folder:\r\n no.", width)
		if strings.ContainsAny(words, "\x1b\r") || !strings.Contains(words, "No sandbox here: fsb") || !strings.Contains(strings.Join(strings.Fields(words), " "), "press enter here for a shell without a sandbox.") {
			t.Errorf("at %d: %q", width, words)
		}
		for _, line := range strings.Split(words, "\n") {
			if len([]rune(line)) > width {
				t.Errorf("at %d the line %q is too long", width, line)
			}
		}
	}
}

// It reads nothing: whatever is typed into its terminal, it starts no shell until it is told.
func TestAWindowWithoutASandboxStartsNoShellUntilItIsTold(t *testing.T) {
	t.Parallel()
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	in, typed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := typed.WriteString("\n\nrm -rf x\n\n"); err != nil {
		t.Fatal(err)
	}
	typed.Close()
	// The shell is not there, or a mistake would take the test's place.
	never := make(chan os.Signal)
	close(never)
	if err := runUnboxed([]string{"/nonexistent/shell", "why"}, never, nil, in, out); err != nil {
		t.Errorf("with nobody asking it ended with %v", err)
	}
	said, _ := os.ReadFile(out.Name())
	if !strings.Contains(string(said), "No sandbox here: why.") {
		t.Errorf("it says %q", said)
	}
	if err := runUnboxed(nil, never, nil, in, out); err == nil {
		t.Error("it runs without being told a shell")
	}
}
