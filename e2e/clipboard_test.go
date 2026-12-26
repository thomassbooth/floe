package e2e

import (
	"testing"
	"time"
)

func (tm *term) copied() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.clipboard
}

func (tm *term) waitCopied(want string) {
	tm.t.Helper()
	tm.waitUntil("the clipboard to hold "+want, func(string) bool { return tm.copied() == want })
}

func TestProgramsCanCopyToTheClipboard(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	// What nvim and friends send when you yank: OSC 52 with base64 text.
	tm.typeLine(`printf '\033]52;c;%s\007' "$(printf 'yanked text' | base64)"`)
	tm.waitCopied("yanked text")
}

func TestDragSelectsAndCopiesText(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	// The last word is worked out by the shell, so the command line as typed,
	// which is on the screen until clear runs, cannot match it.
	tm.typeLine("clear; printf 'alpha beta gamma\\ndelta %s\\n' epsilon")
	tm.waitFor("delta epsilon")
	// After clear: row 1 is "alpha beta gamma", row 2 "delta epsilon";
	// the window's content starts at column 1.
	tm.drag(7, 1, 5, 2) // from "beta" to the end of "delta"
	tm.waitCopied("beta gamma\ndelta")
	tm.waitFor("✓ copied 16 characters")
	if !sameColor(tm.bgAt(7, 1), violet) {
		t.Fatalf("the selection should be highlighted, got %v", tm.bgAt(7, 1))
	}

	tm.send("x") // typing clears the highlight
	tm.waitUntil("the highlight to clear", func(string) bool { return !sameColor(tm.bgAt(7, 1), violet) })
}

func TestDoubleAndTripleClickSelectWordAndLine(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("clear; printf 'one ~/path/to/file %s\\n' three")
	tm.waitFor("one ~/path/to/file three")

	tm.click(10, 1)
	tm.click(10, 1)
	tm.waitCopied("~/path/to/file")

	tm.click(3, 1)
	tm.click(3, 1)
	tm.click(3, 1)
	tm.waitCopied("one ~/path/to/file three")
}

// Each click of a triple click copies more than the one before it, and the last
// has to be what stays on the clipboard.
func TestTheLastOfQuickCopiesStaysOnTheClipboard(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("clear; printf 'one two %s\\n' three")
	tm.waitFor("one two three")

	copied := make(chan string, 100)
	tm.mu.Lock()
	tm.emu.RegisterOscHandler(52, func(data []byte) bool {
		copied <- string(data)
		return true
	})
	tm.mu.Unlock()
	const line = "52;c;b25lIHR3byB0aHJlZQ=="    // "one two three"
	words := []string{"52;c;b25l", "52;c;dHdv"} // "one" and "two"
	for i := range 200 {
		// On another word than the last round's, so its clicks do not count
		// with these and a copy of its word shows as one that came late.
		word := i % len(words)
		x := 1 + 4*word
		for range 3 {
			tm.click(x, 1)
		}
		for got := ""; got != line; {
			select {
			case got = <-copied:
			case <-time.After(10 * time.Second):
				t.Fatalf("round %d: the line was not copied", i)
			}
			if got != line && got != words[word] {
				t.Fatalf("round %d: %q came after the line that was copied later", i, got)
			}
		}
	}
}
