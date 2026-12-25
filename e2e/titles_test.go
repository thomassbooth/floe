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
	if bar := tm.lines()[29]; !strings.Contains(bar, "1 sleep") {
		t.Fatalf("the status bar tab should show the program: %q", bar)
	}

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

func TestTabsShowBusyPanesAndBells(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	bar := func() string { return tm.lines()[29] }

	// A program that keeps printing marks its tab as busy, even while its
	// window has focus.
	tm.typeLine(`sleep 1; while :; do echo tick; sleep 0.2; done`)
	tm.waitUntil("a busy dot on the focused tab", func(string) bool { return strings.Contains(bar(), "•") })

	// Once it stops printing, the dot goes.
	tm.send("\x03")
	tm.waitUntil("the dot to clear when the pane goes quiet", func(string) bool { return !strings.Contains(bar(), "•") })

	// Window 1 rings the bell once window 2 has focus.
	tm.typeLine(`sleep 1.5; printf '\a'`)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tab1 := func() string { return bar()[:max(column(bar(), "2 sh"), 0)] }
	tm.waitUntil("a bell mark on tab 1", func(string) bool { return strings.Contains(tab1(), "!") })
	if b := bar(); strings.ContainsAny(b[column(b, "2 sh"):], "•!") {
		t.Fatalf("an idle window's tab must stay clean: %q", b)
	}

	// Looking at the window clears the bell. Its title catches up within
	// half a second of the program ending.
	tm.waitUntil("tab 1 to read 1 sh again", func(string) bool { return strings.Contains(tab1(), "1 sh !") })
	tm.click(column(bar(), "1 sh"), 29)
	tm.waitUntil("the bell to clear", func(string) bool { return !strings.Contains(bar(), "!") })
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
