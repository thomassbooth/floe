package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// shrink makes the terminal smaller and waits for floe, on a session called
// name, to fit itself in. The status bar alone does not tell, as the start of
// the old one can still be there.
func (tm *term) shrink(name string, w, h int) {
	tm.t.Helper()
	tm.resize(w, h)
	tm.waitUntil("floe to fit the terminal", func(string) bool {
		lines := tm.lines()
		framed := h < 4 || strings.HasSuffix(lines[0], "╮")
		return framed && strings.HasPrefix(lines[h-1], "  "+name)
	})
}

func TestASessionListShowsInASmallTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 7}, {80, 5}, {80, 3}, {80, 2}, {80, 1}, {13, 24}, {13, 1}, {8, 4}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			tm := launchWith(t, options{w: 80, h: 24, args: []string{"new", "-s", "aa"}})
			tm.waitBadge("aa")
			tm.waitPrompts(1)
			tm.mustFloe("new", "-d", "-s", "bb")
			tm.shrink("aa", size[0], size[1])

			tm.prefix("s")
			tm.waitFor("● aa")
			t.Logf("open:\n%s", tm.screen())
			tm.send("j")
			tm.waitFor("  bb")
			tm.send("\r")
			tm.waitUntil("the switch to bb", func(string) bool {
				lines := tm.lines()
				return strings.HasPrefix(lines[len(lines)-1], "  bb")
			})
		})
	}
}

func TestEveryListAndPromptShowsInASmallTerminal(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]struct{ key, shows string }{
		"themes":         {"t", "● "},
		"agents":         {"w", "No codi"},
		"rename window":  {",", "my-name"},
		"rename session": {"$", "my-name"},
	} {
		for _, size := range [][2]int{{80, 7}, {80, 1}, {13, 24}, {13, 1}} {
			t.Run(fmt.Sprintf("%s/%dx%d", name, size[0], size[1]), func(t *testing.T) {
				tm := launch(t, 80, 24)
				tm.waitFor(" 1 sh ")
				tm.waitPrompts(1)
				tm.shrink("1", size[0], size[1])

				tm.prefix(open.key)
				if open.shows == "my-name" {
					tm.send("\x15a-very-long-my-name")
				}
				tm.waitFor(open.shows)
				t.Logf("open:\n%s", tm.screen())
				tm.send("\x1b")
				tm.waitUntil("it to close", func(s string) bool { return !strings.Contains(s, open.shows) })
			})
		}
	}
}

func TestAnOpenListFollowsTheTerminalAsItShrinksAndGrows(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("s")
	tm.waitWholeBox("Sessions", "● 1 ", "enter switch")
	tm.resize(80, 1)
	tm.waitUntil("the list on the only row", func(s string) bool { return strings.HasPrefix(s, " ● 1 ") })
	tm.resize(80, 24)
	tm.waitWholeBox("Sessions", "● 1 ", "enter switch")
}

// With no room for even a name, the keys must go on reaching the shell.
func TestAListWithNoRoomAtAllDoesNotTakeTheKeys(t *testing.T) {
	t.Parallel()
	for name, openFirst := range map[string]bool{"opened when small": false, "open while shrinking": true} {
		t.Run(name, func(t *testing.T) {
			tm := launch(t, 80, 24)
			tm.waitFor(" 1 sh ")
			tm.waitPrompts(1)
			if openFirst {
				tm.prefix("s")
				tm.waitFor("enter switch") // the key guide has "Sessions" too
			}
			tm.shrink("1", 5, 24)
			if !openFirst {
				tm.prefix("s")
			}
			tm.send("x=o; echo t${x}ld")
			// Or floe could hear of the size first, and rightly open the list.
			tm.waitFor("│d") // the last letter, wrapped
			tm.resize(80, 24)
			// Run any sooner, its output would break where the window was narrow.
			tm.waitFor("_ □ ×")
			tm.send("\r")
			tm.waitFor("told")
			if s := tm.screen(); strings.Contains(s, "Sessions") {
				t.Fatalf("the list came back:\n%s", s)
			}
		})
	}
}
