package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/input"
)

// screenAt draws the client on a terminal of w by h, as rows of text.
func (c *client) screenAt(w, h int) []string {
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	canvas, _ := c.m.paint()
	return strings.Split(ansi.Strip(canvas.Render()), "\n")
}

func openTestClient(t *testing.T) *client {
	c := openClient(t, Config{Keymap: input.DefaultKeymap()}, 80, 24)
	var list []domain.SessionInfo
	var agents []domain.WindowInfo
	for i, name := range []string{"aa", "bb", "cc", "dd"} {
		id := i + 1
		list = append(list, domain.SessionInfo{ID: domain.SessionID(id), Name: name, Windows: 1})
		agents = append(agents, domain.WindowInfo{
			Session: domain.SessionID(id), SessionName: name, Window: 1, Pane: domain.PaneID(id),
			Agent: domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: heard.Outside("may I?")},
		})
	}
	c.m.sessions = domain.SessionsChanged{Sessions: list, Current: 1}
	c.m.agents, c.m.agentsKnown = agents, true
	return c
}

func TestTheSelectedRowShowsAtEverySize(t *testing.T) {
	t.Parallel()
	lists := map[string]struct {
		open  func(*Model) overlay
		wants string
	}{
		"sessions": {func(m *Model) overlay { return newSwitcher(m.sessions) }, "cc"},
		"agents":   {func(m *Model) overlay { return newAgentList(m) }, "cc"},
		"themes":   {func(m *Model) overlay { return newThemePicker(m.themes(), m.theme) }, "Cat"},
	}
	for name, list := range lists {
		for w := minOverlayWidth; w <= 120; w += 21 {
			for h := 1; h <= 24; h++ {
				c := openTestClient(t)
				c.m.sidebar = false
				c.m.openOverlay(list.open(&c.m))
				c.m.overlay.key(&c.m, domain.Key{Code: 'j'})
				c.m.overlay.key(&c.m, domain.Key{Code: 'j'})
				rows := c.screenAt(w, h)
				if len(rows) > h || !strings.Contains(strings.Join(rows, "\n"), list.wants) {
					t.Fatalf("%s at %dx%d does not show %q:\n%s", name, w, h, list.wants, strings.Join(rows, "\n"))
				}
			}
		}
	}
}

func TestAListFillsAScreenThatGrowsBack(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(*Model) overlay{
		"sessions": func(m *Model) overlay { return newSwitcher(m.sessions) },
		"agents":   func(m *Model) overlay { return newAgentList(m) },
	} {
		c := openTestClient(t)
		c.m.sidebar = false
		c.m.openOverlay(open(&c.m))
		for range 3 {
			c.key(tea.Key{Code: 'j', Text: "j"})
		}
		c.screenAt(80, 1)
		screen := strings.Join(c.screenAt(80, 24), "\n")
		for _, session := range []string{"aa", "bb", "cc", "dd"} {
			if !strings.Contains(screen, session) {
				t.Errorf("%s: %s is still scrolled away:\n%s", name, session, screen)
			}
		}
	}
}

func TestAClickOnASmallAgentListShowsTheAgentUnderIt(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {80, 7}, {80, 4}, {80, 1}, {13, 24}} {
		c := openTestClient(t)
		c.m.sidebar = false
		c.m.openOverlay(newAgentList(&c.m))
		for y, row := range c.screenAt(size[0], size[1]) {
			x := strings.Index(row, "aa:1")
			if x < 0 {
				continue
			}
			c.press(ansi.StringWidth(row[:x]), y, 0)
			break
		}
		if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0].Session != 1 {
			t.Errorf("%v: the click sent %v", size, got)
		}
	}
}

func TestAListStaysOnThisTerminalInASessionLaidOutForABiggerOne(t *testing.T) {
	t.Parallel()
	c := openTestClient(t)
	c.change(func(s *domain.Snapshot) { s.Area = domain.Rect{W: 300, H: 100} })
	c.m.openOverlay(newSwitcher(c.m.sessions))
	if screen := strings.Join(c.screenAt(80, 24), "\n"); !strings.Contains(screen, " Sessions ") || !strings.Contains(screen, " esc close ") {
		t.Fatalf("the list is off the screen:\n%s", screen)
	}
}

func TestShrinkingPastAPreviewPutsTheThemeBack(t *testing.T) {
	t.Parallel()
	c := openTestClient(t)
	original := c.m.theme.Name
	c.m.openOverlay(newThemePicker(c.m.themes(), c.m.theme))
	c.key(tea.Key{Code: 'j', Text: "j"})
	if c.m.theme.Name == original {
		t.Fatal("the picker shows no preview")
	}
	c.screenAt(minOverlayWidth-1, 24)
	if c.m.overlay != nil || c.m.theme.Name != original {
		t.Fatalf("overlay %v, theme %s, want none and %s", c.m.overlay, c.m.theme.Name, original)
	}
}

func TestAPromptShowsTheEndOfLongTextAndWhyItWasRefused(t *testing.T) {
	t.Parallel()
	c := openTestClient(t)
	c.m.promptSessionName(1, "a-name-much-longer-than-most-are")
	p := c.m.overlay.(*prompt)
	last := func(w int) string {
		rows := c.screenAt(w, 5)
		if got := ansi.StringWidth(rows[len(rows)-1]); got > w {
			t.Errorf("the prompt is %d wide on a screen of %d", got, w)
		}
		return rows[len(rows)-1]
	}
	for w := minOverlayWidth; w <= 80; w++ {
		if row := last(w); !strings.Contains(row, "t-are") {
			t.Errorf("%d columns: %q hides what is typed", w, row)
		}
	}
	p.err = errors.New("the name is taken").Error()
	for w := 16; w <= 80; w++ {
		if row := last(w); !strings.Contains(row, "✗ the n") || !strings.Contains(row, "are") {
			t.Errorf("%d columns: %q hides the name or what is wrong with it", w, row)
		}
	}
}
