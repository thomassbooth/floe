package main

import (
	"strings"
	"testing"
)

// Only enter by itself is the user's word: a line that a script typed for a shell is not.
func TestOnlyEnterByItselfAsksForAShellWithoutASandbox(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]bool{
		"": false, "rm -rf x": false, "rm -rf x\n": false, "rm -rf x\nmore": false, " \n": false,
		"\n": true, "\r\n": true, "rm -rf x\n\n": true,
	} {
		if got := asksForShell(strings.NewReader(typed)); got != want {
			t.Errorf("after %q a shell is asked for: %v", typed, got)
		}
	}
	// Neither starts a shell. The one named is not there, or a mistake would take the test's place.
	var out strings.Builder
	if err := runUnboxed([]string{"/nonexistent/shell", "why"}, strings.NewReader("ls\n"), &out); err != nil || !strings.Contains(out.String(), "No sandbox here: why.") {
		t.Errorf("it says %q: %v", out.String(), err)
	}
	if err := runUnboxed(nil, strings.NewReader("\n"), &out); err == nil {
		t.Error("it runs without being told a shell")
	}
}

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
