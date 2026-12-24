package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// finds has the search find machines, each of them on the network if its name
// has a dot.
func (f *fleet) finds(addresses ...string) {
	f.t.Helper()
	for _, a := range addresses {
		from := "ssh config"
		if strings.Contains(a, ".") {
			from = "network"
		}
		f.send(suggestedMsg{search: f.m.search, Suggestion: Suggestion{Address: a, From: from}})
	}
}

func adding(t *testing.T, found ...string) *fleet {
	t.Helper()
	f := newFleet(t)
	f.m.openMachineList()
	f.typed("a")
	f.finds(found...)
	return f
}

func (f *fleet) press1(code rune) { f.t.Helper(); f.send(tea.KeyPressMsg{Code: code}) }

func (f *fleet) text() string { return string(f.m.overlay.(*prompt).text) }

func TestPickingASuggestionFillsInTheAddress(t *testing.T) {
	f := adding(t, "den", "office", "attic.local", "ssh://shed.local:2222")
	steps := func(code rune, want ...string) {
		t.Helper()
		for _, w := range want {
			f.press1(code)
			if got := f.text(); got != w {
				t.Fatalf("%q, want %q", got, w)
			}
		}
	}
	steps(tea.KeyDown, "den", "office", "attic.local", "ssh://shed.local:2222", "", "den")
	steps(tea.KeyUp, "", "ssh://shed.local:2222")

	// It narrows by the host, and keeps the user.
	f.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	f.typed("me@S")
	steps(tea.KeyDown, "ssh://me@shed.local:2222", "me@S")
	// One that comes meanwhile does not change what is picked.
	steps(tea.KeyDown, "ssh://me@shed.local:2222")
	f.finds("s-first.local")
	steps(tea.KeyDown, "me@s-first.local")
	f.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	f.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if want := "add me@s-first.local as me@s-first.local"; !slices.Contains(f.machines.asked, want) {
		t.Errorf("did %q", f.machines.asked)
	}
}

func TestTheSearchLastsAsLongAsThePrompt(t *testing.T) {
	for name, leave := range map[string]func(*fleet){
		"escape":    func(f *fleet) { f.press1(tea.KeyEscape) },
		"enter":     func(f *fleet) { f.typed("box"); f.press1(tea.KeyEnter) },
		"too small": func(f *fleet) { f.send(tea.WindowSizeMsg{Width: 5, Height: 5}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := adding(t, "den")
			ctx, late := f.machines.searching, f.m.search
			f.typed("d")
			if ctx.Err() != nil {
				t.Fatal("typing ended it")
			}
			leave(f)
			if ctx.Err() == nil || f.m.search != nil {
				t.Error("it goes on")
			}
			f.send(suggestedMsg{search: late, Suggestion: Suggestion{Address: "late"}})
		})
	}
	f := newFleet(t)
	f.m.openMachineList()
	if f.machines.searching != nil {
		t.Error("the list alone searches")
	}
}

func TestSuggestionsAreRightAboveTheirPrompt(t *testing.T) {
	f := adding(t)
	if s := strings.Join(f.lines(), "\n"); strings.Contains(s, "pick") {
		t.Errorf("with nothing found:\n%s", s)
	}
	f.finds("den", "office", "attic.local")
	lines := f.lines()
	n := len(lines)
	want := []string{
		"╭─────────────────────────╮",
		"│ den          ssh config │",
		"│ office       ssh config │",
		"│ attic.local  network    │",
		"╰─────────────────────────╯",
	}
	for i, w := range want {
		if got := []rune(lines[n-7+i]); !strings.HasPrefix(string(got[12:]), w) {
			t.Errorf("%q, want %q", string(got), w)
		}
	}
	f.press(16, n-5, 0) // on office
	f.release(16, n-5, 0)
	if lines = f.lines(); !strings.HasPrefix(lines[n-1], " add machine  office ") {
		t.Errorf("%q", lines[n-1])
	}
	// The border is not one of them, nor of the window behind.
	f.press(12, n-5, 0)
	if f.text() != "office" || f.m.overlay == nil {
		t.Errorf("%q", f.text())
	}

	for range 12 {
		f.finds("host-" + strings.Repeat("x", len(f.m.search.p.suggested.all)) + ".local")
	}
	for h := 1; h <= 40; h++ {
		for _, w := range []int{8, 16, 24, 30, 40, 80} {
			rows := f.screenAt(w, h)
			for _, r := range rows {
				if ansi.StringWidth(r) > w {
					t.Fatalf("%dx%d: %q", w, h, r)
				}
			}
			s := strings.Join(rows, "\n")
			if shows := strings.Contains(s, "╰"); w >= minSuggestedW && h > minSuggestedAt && !strings.Contains(s, " office") {
				t.Errorf("%dx%d, box %v:\n%s", w, h, shows, s)
			}
		}
	}
}

func TestTheTextOfAPromptIsEditedAnywhere(t *testing.T) {
	c := openTestClient(t)
	c.m.promptSessionName(1, "abcdefghijklmnopqrstuvwxyz")
	p := c.m.overlay.(*prompt)
	press := func(code rune) { c.send(tea.KeyPressMsg{Code: code}) }
	press(tea.KeyHome)
	press(tea.KeyLeft)
	c.send(tea.KeyPressMsg{Code: '1', Text: "1"})
	press(tea.KeyRight)
	press(tea.KeyBackspace)
	press(tea.KeyDelete)
	c.send(tea.PasteMsg{Content: "23"})
	if got := string(p.text); got != "123cdefghijklmnopqrstuvwxyz" {
		t.Fatalf("%q", got)
	}
	// Wherever the cursor is, what is beside it shows.
	for w := 10; w <= 60; w++ {
		c.send(tea.WindowSizeMsg{Width: w, Height: 5})
		for p.at = 0; p.at <= len(p.text); p.at++ {
			canvas, cursor := c.m.paint()
			line := []rune(row(canvas, 4))
			if cursor == nil || cursor.X >= w {
				t.Fatalf("%d wide, at %d: cursor %+v", w, p.at, cursor)
			}
			if p.at < len(p.text) && line[cursor.X] != p.text[p.at] || p.at > 0 && cursor.X > 0 && line[cursor.X-1] != p.text[p.at-1] && line[cursor.X-1] != '…' {
				t.Fatalf("%d wide, at %d: %q with the cursor on %d", w, p.at, string(line), cursor.X)
			}
		}
	}
}
