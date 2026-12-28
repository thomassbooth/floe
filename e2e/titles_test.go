package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewWindowsOpenInTheFocusedWindowsDirectory(t *testing.T) {
	t.Parallel()
	// A short path, so pwd's output fits on one line of a half-width window.
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	dir, _ = filepath.EvalSymlinks(dir)
	work := filepath.Join(dir, "work")
	os.Mkdir(work, 0o755)

	tm := launch(t, 160, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("cd " + work)

	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.typeLine("pwd")
	tm.waitUntil("window 2 to start in "+work, func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if c := column(l, work); c > 80 {
				return true
			}
		}
		return false
	})
}

// Many shells report their directory as they draw the prompt, as fish and
// macOS's zsh do.
func TestNewWindowsOpenInTheDirectoryAShellReports(t *testing.T) {
	t.Parallel()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, report, want string }{
		{"this machine", "file://" + host + "%s/caf%%C3%%A9%%20100%%25", "café 100%"},
		{"no host", "file://%s/caf%%C3%%A9%%20100%%25", "café 100%"},
		// As from a shell reached over ssh.
		{"another machine", "file://elsewhere.example%s/other", "café 100%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "mx")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			dir, _ = filepath.EvalSymlinks(dir)
			for _, sub := range []string{"café 100%", "other"} {
				if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			tm := launch(t, 160, 30)
			tm.waitFor(" 1 sh ")
			tm.waitPrompts(1)
			tm.typeLine("cd '" + filepath.Join(dir, "café 100%") + "'")
			report := fmt.Sprintf(tc.report, dir)
			tm.typeLine(`printf '\033]7;%s\007' '` + report + `'; echo repor''ted`)
			tm.waitFor("reported")

			tm.prefix("|")
			tm.waitFor(" 2 sh ")
			tm.waitPrompts(2)
			tm.typeLine(`echo "in=${PWD##*/}."`)
			tm.waitFor("in=" + tc.want + ".")
		})
	}
}

func TestTitleShowsTheRunningProgram(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine("sleep 30")
	tm.waitFor(" 1 sleep ")
	tm.prefix("m")
	tm.waitStatus(" 1 sleep ")
	tm.prefix("M")
	tm.waitTitle("╭─ 1 sleep ")

	tm.send("\x03") // ctrl+c ends it; the shell is back
	tm.waitFor(" 1 sh ")
}

// A title holding characters whose UTF-8 bytes include 0x9C, such as the
// "✳" Claude Code sets, arrives whole rather than cut at that byte.
func TestTitleKeepsCharactersBeyondASCII(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(`printf '\033]2;\342\234\263 star\007'`)
	tm.waitFor(" 1 ✳ star ")
}

func TestTheBarShowsBusyMinimizedWindowsAndBells(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	// A minimized program that keeps printing is marked as busy until it stops.
	tm.typeLine(`clear; i=0; while [ $i -lt 15 ]; do echo tick; sleep 0.2; i=$((i+1)); done`)
	tm.waitFor("tick")
	tm.prefix("m")
	tm.waitStatus(" 1 sh • ")
	tm.waitUntil("the mark to go once it is quiet", func(string) bool { return !strings.Contains(tm.statusLine(), "•") })
	tm.prefix("M")
	tm.waitTitle("╭─ 1 sh ")

	// Window 1 rings the bell once window 2 has focus.
	rang := func(window int) bool {
		x := tm.numberAt(window)
		return x >= 0 && sameColor(tm.fg(x, 29), violetError)
	}
	tm.typeLine(`sleep 1.5; printf '\a'`)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitUntil("the number of window 1 to say that it rang", func(string) bool { return rang(1) })
	if rang(2) {
		t.Fatalf("window 2 did not ring: %q", tm.statusLine())
	}

	// Looking at the window clears it.
	tm.click(tm.numberAt(1), 29)
	tm.waitUntil("the bell to clear", func(string) bool { return tm.hasFocus(1) })
}

func TestAnAgentsWindowIsNamedAfterItsTask(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, unnamed, title, want string }{
		{"claude", "✳ Claude Code", "✳ Fix the login", "Fix the login"},
		{"codex", "project", "⠹ Fix the login | project", "Fix the login"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			tm := launch(t, 160, 30)
			tm.waitPrompts(1)
			// Shells can set a title of their own, which is no task. Floe goes by
			// what runs when it reads the title, so the agent starts after that.
			tm.typeLine(`printf '\033]0;✳ me | home\007'; echo titled-$((1+1))`)
			tm.waitFor("titled-2")
			tm.typeLine(playerProgram(t, tc.kind) + " " + plainPlayer)
			tm.waitFor("ready")
			tm.waitFor(" 1 " + tc.kind + " ")
			tm.does(1, "title "+tc.unnamed)
			tm.staysFor(time.Second, "named "+tc.kind, func() bool { return strings.Contains(tm.screen(), " 1 "+tc.kind+" ") })
			tm.does(1, "title "+tc.title)
			tm.waitFor(" 1 " + tc.want + " ")

			tm.mustFloe("rename-window", "-t", "1:1", "mine")
			tm.waitFor(" 1 mine ")
			tm.does(1, "title "+tc.title+" now")
			tm.staysFor(time.Second, "named by the user", func() bool { return strings.Contains(tm.screen(), " 1 mine ") })
		})
	}
}

func TestAnAgentStartedInAWindowOfItsOwnNamesItToo(t *testing.T) {
	t.Parallel()
	tm := launch(t, 160, 30)
	tm.waitPrompts(1)
	tm.mustFloe("agent", "start", "--session", "1", "--", playerProgram(t, "codex"), plainPlayer)
	tm.waitFor(" 2 codex ")
	tm.does(2, "title Fix the login | project")
	tm.waitFor(" 2 Fix the login ")
}
