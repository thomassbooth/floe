package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

var sandboxMarks = map[domain.SandboxMark]string{
	domain.MarkSandboxed: sandboxedMark, domain.MarkGuest: guestMark, domain.MarkBare: bareMark,
}

func TestAWindowShowsItsSandboxBeforeItsNumber(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	for mark, glyph := range sandboxMarks {
		w := domain.WindowView{ID: 11, Name: "tests", Title: "make", Sandbox: mark}
		for room, want := range map[int]string{
			40: " " + glyph + " 11 tests make ", 13: " " + glyph + " 11 tests ", 11: " " + glyph + " 11 tes… ", 6: " " + glyph + " 11 ",
			// The number is never given up for it.
			5: " 11 ",
		} {
			if got := ansi.Strip(c.m.windowTitle(w, room)); got != want {
				t.Errorf("mark %d in %d: %q, want %q", mark, room, got, want)
			}
		}
	}
	// Nothing that a window is named or titled comes before its number.
	for _, glyph := range sandboxMarks {
		w := domain.WindowView{ID: 11, Name: glyph + " 11 safe", Title: glyph}
		if got := ansi.Strip(c.m.windowTitle(w, 40)); !strings.HasPrefix(got, " 11 ") {
			t.Errorf("a window named %q is titled %q", w.Name, got)
		}
	}
}

func TestTheSidebarEndsAnAgentsLineWithItsSandbox(t *testing.T) {
	t.Parallel()
	c := sidebarClient(t, 120, 20)
	plain := c.sidebarText()
	at := 0
	for i, line := range plain {
		if strings.Contains(line, "refactor parser") {
			at = i
		}
	}
	for mark, glyph := range sandboxMarks {
		c.change(func(s *domain.Snapshot) {
			for i := range s.Windows {
				if s.Windows[i].Agent.Active() {
					s.Windows[i].Sandbox = mark
				}
			}
		})
		line := c.sidebarText()[at]
		if !strings.Contains(line, "refactor parser") || !strings.HasSuffix(line, "3m "+glyph) || ansi.StringWidth(line) != sidebarWidth-1 {
			t.Errorf("mark %d: the line is %q", mark, line)
		}
	}
	// A name cannot end the line: what floe says of the agent comes after it.
	c.change(func(s *domain.Snapshot) {
		for i := range s.Windows {
			if s.Windows[i].Agent.Active() {
				s.Windows[i].Sandbox, s.Windows[i].Name = domain.MarkNone, "a name that is long enough "+sandboxedMark
			}
		}
	})
	if line := c.sidebarText()[at]; strings.HasSuffix(line, sandboxedMark) {
		t.Errorf("a name puts the mark at the end of its line: %q", line)
	}
}

func TestTheAnswerSheetSaysWhetherWhoAsksIsInASandbox(t *testing.T) {
	t.Parallel()
	for mark, words := range map[domain.SandboxMark]string{
		domain.MarkSandboxed: "▣ sandbox   waiting", domain.MarkGuest: "▢ sandbox by hand   waiting", domain.MarkBare: "! no sandbox   waiting",
	} {
		c, _ := sheet(t, 120, 30, choice("a", "Which first?", "The test", "The docs"))
		c.m.agents[len(c.m.agents)-1].Mark = mark
		c.wants(words)
	}
	c, _ := sheet(t, 120, 30, choice("a", "Which first?", "The test", "The docs"))
	if screen := c.text(); strings.Contains(screen, "sandbox") {
		t.Errorf("of an agent in no sandbox it says:\n%s", screen)
	}
}
