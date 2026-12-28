package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// threeSessions lists docs, work and ops, in that order, with work in front.
func threeSessions(t *testing.T, h int) *client {
	t.Helper()
	c := sidebarlessClient(t, 120, h)
	c.relayout(inSession2)
	c.relayout(inSession2)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: around()}})
	c.list("docs", "work", "ops")
	return c
}

func (c *client) list(names ...string) {
	c.t.Helper()
	ids := map[string]domain.SessionID{"docs": 1, "work": 2, "ops": 3, "empty": 4}
	ev := domain.SessionsChanged{Current: 2}
	for _, n := range names {
		ev.Sessions = append(ev.Sessions, domain.SessionInfo{ID: ids[n], Name: n})
	}
	c.send(eventMsg{event: ev})
}

func (c *client) headingRow(name string) int {
	c.t.Helper()
	y := slices.IndexFunc(c.sidebarText(), func(l string) bool { return l == "  "+name })
	if y < 0 {
		c.t.Fatalf("no heading %s:\n%s", name, strings.Join(c.sidebarText(), "\n"))
	}
	return y
}

func (c *client) dropLine() int {
	c.t.Helper()
	return slices.IndexFunc(c.sidebarText(), func(l string) bool { return strings.HasPrefix(l, " ━") })
}

func TestTheSidebarFollowsTheServersOrder(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	c.list("ops", "work", "docs")
	if ops, work, docs := c.headingRow("ops"), c.headingRow("work"), c.headingRow("docs"); ops > work || work > docs {
		t.Fatalf("ops on row %d, work %d, docs %d:\n%s", ops, work, docs, strings.Join(c.sidebarText(), "\n"))
	}
}

func TestDraggingASessionMovesIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		drag, over string
		want       domain.MoveSession
	}{
		{"ops", "docs", domain.MoveSession{ID: 3, Before: 1}},
		{"ops", "work", domain.MoveSession{ID: 3, Before: 2}},
		{"work", "docs", domain.MoveSession{ID: 2, Before: 1}},
		{"docs", "ops", domain.MoveSession{ID: 1, Before: 3}},
		{"docs", "", domain.MoveSession{ID: 1}}, // the empty space at the bottom
	} {
		c := threeSessions(t, 40)
		to := c.m.statusBarRow() - 1
		if tc.over != "" {
			to = c.headingRow(tc.over)
		}
		from := c.headingRow(tc.drag)
		c.press(3, from, 0)
		c.move(3, to, 0)
		line := c.dropLine()
		if tc.over != "" && line != to-1 {
			t.Errorf("%s over %s: line on row %d, want %d", tc.drag, tc.over, line, to-1)
		}
		if tc.over == "" && line < c.headingRow("ops") {
			t.Errorf("%s to the end: line on row %d", tc.drag, line)
		}
		if bg := c.screen().CellAt(2, from).Style.Bg; bg != c.m.theme.Accent {
			t.Errorf("the dragged name's background is %v, want the accent", bg)
		}
		if len(sent[domain.MoveSession](c.backend)) > 0 {
			t.Error("moved before the button was let go")
		}
		c.release(3, to, 0)
		if got := sent[domain.MoveSession](c.backend); !slices.Equal(got, []domain.MoveSession{tc.want}) {
			t.Errorf("%s over %q sent %v, want %v", tc.drag, tc.over, got, tc.want)
		}
		if len(sent[domain.SwitchSession](c.backend)) > 0 {
			t.Error("a drag should not switch sessions")
		}
		if c.dropLine() >= 0 {
			t.Error("the line stayed after the drop")
		}
	}
}

func TestDroppingASessionWhereItIsDoesNothing(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	y := c.headingRow("docs")
	c.press(3, y, 0)
	c.move(3, y+1, 0)
	if c.dropLine() >= 0 {
		t.Error("a line shows where dropping changes nothing")
	}
	c.release(3, y+1, 0)
	if m, s := sent[domain.MoveSession](c.backend), sent[domain.SwitchSession](c.backend); len(m)+len(s) > 0 {
		t.Fatalf("sent %v %v", m, s)
	}
}

func TestMotionWithinTheRowIsStillAClick(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	y := c.headingRow("ops")
	c.press(3, y, 0)
	c.move(3, y, 0)
	c.move(5, y, 0)
	if len(sent[domain.SwitchSession](c.backend)) > 0 {
		t.Fatal("switched before the button was let go")
	}
	c.release(5, y, 0)
	if got := sent[domain.SwitchSession](c.backend); !slices.Equal(got, []domain.SwitchSession{{ID: 3}}) {
		t.Fatalf("switched to %v, want session 3", got)
	}
}

func TestEscapeCancelsASessionDrag(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	c.press(3, c.headingRow("ops"), 0)
	c.move(3, 1, 0)
	c.key(tea.Key{Code: tea.KeyEscape})
	if c.dropLine() >= 0 {
		t.Error("the line stayed")
	}
	c.release(3, 1, 0)
	if got := sent[domain.MoveSession](c.backend); len(got) > 0 {
		t.Fatalf("moved %v", got)
	}
	if got := sent[domain.SendKey](c.backend); len(got) > 0 {
		t.Fatal("the program got the escape")
	}
}

func TestDroppingAtTheBottomOfAFullSidebarGoesBeforeWhatDidNotFit(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 9)
	// In ops no one asks, or it would be the last to go.
	agents := around()
	agents[1].Agent = working
	c.send(eventMsg{event: domain.AgentsChanged{Agents: agents}})
	got := c.sidebarText()
	if !strings.HasSuffix(got[len(got)-1], " more") {
		t.Fatalf("everything fits:\n%s", strings.Join(got, "\n"))
	}
	y := c.headingRow("docs")
	c.press(3, y, 0)
	c.move(3, len(got)-1, 0)
	if c.dropLine() < 0 {
		t.Error("no line")
	}
	c.release(3, len(got)-1, 0)
	if got := sent[domain.MoveSession](c.backend); !slices.Equal(got, []domain.MoveSession{{ID: 1, Before: 3}}) {
		t.Fatalf("sent %v, want docs before ops", got)
	}
}

func TestADragOutlivesItsSession(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	c.press(3, c.headingRow("ops"), 0)
	c.move(3, 1, 0)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: around()[:1]}})
	c.list("docs", "work")
	c.release(3, 1, 0)
	if got := sent[domain.MoveSession](c.backend); len(got) > 0 {
		t.Fatalf("moved %v", got)
	}
}

func TestTheSessionListKeepsItsSelectionWhenTheOrderChanges(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	c.m.overlay = newSwitcher(c.m.sessions) // on work, the current session
	c.list("ops", "docs", "work")
	c.key(tea.Key{Code: tea.KeyEnter})
	if got := sent[domain.SwitchSession](c.backend); !slices.Equal(got, []domain.SwitchSession{{ID: 2}}) {
		t.Fatalf("switched to %v, want work", got)
	}
}

func (c *client) clickRow(y int) {
	c.t.Helper()
	c.press(3, y, 0)
	c.release(3, y, 0)
}

func TestDoubleClickingASessionRenamesTheOneFirstClicked(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	y := c.headingRow("ops")
	c.clickRow(y)
	// The list can move under the mouse between the clicks.
	c.list("ops", "docs", "work")
	c.clickRow(y)
	p, ok := c.m.overlay.(*prompt)
	if !ok || string(p.text) != "ops" {
		t.Fatalf("overlay is %#v, want a prompt with ops", c.m.overlay)
	}
	c.key(tea.Key{Code: 'x', Text: "x"})
	c.key(tea.Key{Code: tea.KeyEnter})
	if got := sent[domain.RenameSession](c.backend); !slices.Equal(got, []domain.RenameSession{{ID: 3, Name: "opsx"}}) {
		t.Fatalf("sent %v, want session 3 renamed", got)
	}
	if got := sent[domain.SwitchSession](c.backend); !slices.Equal(got, []domain.SwitchSession{{ID: 3}}) {
		t.Fatalf("switched to %v, want session 3 once", got)
	}
}

func TestClicksOnTwoSessionsDoNotRename(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	c.clickRow(c.headingRow("docs"))
	c.clickRow(c.headingRow("ops"))
	if c.m.overlay != nil {
		t.Fatalf("overlay is %#v", c.m.overlay)
	}
}

func TestAClickAfterADragDoesNotRename(t *testing.T) {
	t.Parallel()
	c := threeSessions(t, 40)
	y := c.headingRow("docs")
	c.press(3, y, 0)
	c.move(3, y+1, 0)
	c.release(3, y+1, 0)
	c.clickRow(y)
	if c.m.overlay != nil {
		t.Fatalf("overlay is %#v", c.m.overlay)
	}
}
