package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// historyBackend has a pane of 10 rows with lines "line 0" and so on, of which
// it keeps the last few.
type historyBackend struct {
	*fakeBackend
	printed, kept int
}

func (b *historyBackend) State(domain.PaneID) (domain.PaneState, bool) {
	dropped := max(b.printed-b.kept, 0)
	return domain.PaneState{Dropped: dropped, Scrollback: b.printed - 10 - dropped}, true
}

func (b *historyBackend) Grid(id domain.PaneID, top int) (domain.Grid, bool) {
	st, _ := b.State(id)
	top = min(max(top, st.Dropped), st.LiveTop())
	rows := make([]string, 10)
	for y := range rows {
		rows[y] = fmt.Sprintf("line %-20d", top+y)
	}
	g := gridOf(rows...)
	g.Top, g.Cursor = top, domain.Point{Y: 9}
	return g, true
}

func newHistory(t *testing.T) (*client, *historyBackend) {
	t.Helper()
	c := newClient(t)
	b := &historyBackend{fakeBackend: c.backend, printed: 100, kept: 60}
	c.m.backend, c.m.link = b, b
	return c, b
}

func (c *client) keys(keys string) {
	c.t.Helper()
	for _, r := range keys {
		c.key(tea.Key{Code: r, Text: string(r)})
	}
}

func (c *client) copyMode() {
	c.t.Helper()
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.keys("[")
	if c.m.copyMode == nil {
		c.t.Fatalf("no copy mode: %s", c.m.notice)
	}
}

// print has more lines come, which the client hears of.
func (b *historyBackend) print(c *client, n int) {
	b.printed += n
	c.send(changedMsg{})
	c.m.fitCopyMode()
}

func TestCopyModeStaysOnItsLinesUntilTheyAreDropped(t *testing.T) {
	t.Parallel()
	c, b := newHistory(t)
	c.copyMode()
	c.keys("kkkVk") // from line 96 to 95
	b.print(c, 30)
	from, to, _ := c.m.copyMode.selected()
	if from.Line != 95 || to.Line != 96 || c.m.topOf(1) != 90 {
		t.Fatalf("selected %v to %v from line %d on", from, to, c.m.topOf(1))
	}
	// Lines up to 95 go.
	b.print(c, 26)
	from, to, _ = c.m.copyMode.selected()
	if from != (domain.Place{Line: 96}) || to.Line != 96 || c.m.topOf(1) != 96 {
		t.Fatalf("selected %v to %v from line %d on", from, to, c.m.topOf(1))
	}
	// All of it goes.
	b.print(c, 1000)
	if _, _, ok := c.m.copyMode.selected(); ok || c.m.copyMode.at != (domain.Place{Line: 1096}) || c.m.topOf(1) != 1096 {
		t.Fatalf("selected %v, at %v from line %d on", ok, c.m.copyMode.at, c.m.topOf(1))
	}
}

func TestCopyingAsksForPlacesPastTheScreen(t *testing.T) {
	t.Parallel()
	c, b := newHistory(t)
	c.copyMode()
	c.keys("0vgy")
	want := fmt.Sprint("text ", domain.PaneID(1), domain.Place{Line: 40}, domain.Place{Line: 99}, false)
	if len(b.asked) != 1 || b.asked[0] != want {
		t.Fatalf("asked for %q, want %q", b.asked, want)
	}
	// The keys are the program's again, though the text is still to come.
	c.keys("x")
	if got := sent[domain.SendKey](b.fakeBackend); len(got) != 1 || got[0].Key.Code != 'x' {
		t.Fatalf("sent %v", got)
	}
	b.histories[0] <- domain.History{Text: "日本"}
	c.settle()
	if c.m.info != "copied 2 characters" {
		t.Errorf("info %q, notice %q", c.m.info, c.m.notice)
	}
}

func TestTextThatDoesNotComeIsToldOf(t *testing.T) {
	t.Parallel()
	c, _ := newHistory(t)
	c.send(copyTextMsg{turn: c.m.clipboard.takeTurn(), text: domain.History{Err: errors.New("disconnected")}})
	if c.m.notice != "nothing copied: disconnected" {
		t.Errorf("notice %q", c.m.notice)
	}
}

func TestTextThatComesLateDoesNotReplaceANewerCopy(t *testing.T) {
	t.Parallel()
	c, _ := newHistory(t)
	turn := c.m.clipboard.takeTurn()
	c.send(eventMsg{event: domain.ClipboardSet{Text: "newer"}})
	c.send(copyTextMsg{turn: turn, text: domain.History{Text: "older"}})
	if c.m.clipboard.next != nil || c.m.info != "" {
		t.Errorf("the older text was copied: %q", c.m.info)
	}
}

func TestWordsEndAtBlanksAndPunctuation(t *testing.T) {
	t.Parallel()
	g := gridOf(`cd ~/mux && ("quoted" x`, "", "  end")
	for _, tt := range []struct {
		a       input.Action
		x, y    int
		want    int
		noFound bool
	}{
		{input.ActionNextWord, 0, 0, 3, false},
		{input.ActionNextWord, 9, 0, 12, false},
		{input.ActionNextWord, 12, 0, 14, false}, // the quote belongs to the bracket
		{input.ActionNextWord, 22, 0, 0, true},
		{input.ActionNextWord, 0, 1, 0, true},
		{input.ActionNextWord, -1, 2, 2, false},
		{input.ActionWordEnd, 0, 0, 1, false},
		{input.ActionWordEnd, 1, 0, 7, false},
		{input.ActionPrevWord, 7, 0, 3, false},
		{input.ActionPrevWord, 3, 0, 0, false},
		{input.ActionPrevWord, 2, 2, 0, true},
		{input.ActionPrevWord, g.Size.W, 2, 2, false},
	} {
		got, found := wordFrom(g, tt.x, tt.y, tt.a)
		if got != tt.want || found == tt.noFound {
			t.Errorf("action %d from %d,%d: got %d %v, want %d", tt.a, tt.x, tt.y, got, found, tt.want)
		}
	}
}

func TestTypingAfterTurningToAnotherWindowLeavesTheOldOneScrolled(t *testing.T) {
	t.Parallel()
	c, _ := newHistory(t)
	c.change(func(s *domain.Snapshot) {
		s.Windows = append(s.Windows, domain.WindowView{ID: 2, Pane: 2, Title: "sh", Frame: domain.Rect{X: 60, Y: 5, W: 30, H: 12}, Content: domain.Rect{X: 61, Y: 6, W: 28, H: 10}})
	})
	c.m.setTop(1, 50)
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.keys("lx")
	if got := c.m.topOf(1); got != 50 {
		t.Errorf("the window left behind went to line %d", got)
	}
	// Nothing is to the left, so the keys stay here.
	c.change(func(*domain.Snapshot) {})
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.keys("hx")
	if got := c.m.topOf(1); got != domain.Live {
		t.Errorf("typing left the window at line %d", got)
	}
}

func TestTheStatusBarSaysCopyBesideAMessage(t *testing.T) {
	t.Parallel()
	c, _ := newHistory(t)
	c.copyMode()
	c.keys("y")
	line, spots := c.m.statusBar(100)
	if !strings.Contains(line, "COPY") || !strings.Contains(line, "nothing is selected: press v and move first") || spots.toggle == (span{}) {
		t.Errorf("%q", line)
	}
}
