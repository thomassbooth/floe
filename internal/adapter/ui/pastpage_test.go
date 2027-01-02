package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/input"
)

var pastNoon = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// did is an agent that changed so many minutes after noon.
func did(window domain.WindowID, name string, changes ...any) domain.PastAgent {
	a := domain.PastAgent{WindowInfo: agentIn(1, "floe", window, domain.PaneID(window), domain.Agent{Kind: "claude", Branch: heard.Outside("fix/" + name)})}
	a.Label = heard.Outside(name)
	for i := 0; i < len(changes); i += 2 {
		s := changes[i+1].(domain.AgentSpan)
		s.At = pastNoon.Add(time.Duration(changes[i].(int)) * time.Minute)
		a.Spans = append(a.Spans, s)
	}
	return a
}

var (
	works    = domain.AgentSpan{State: domain.AgentWorking}
	rests    = domain.AgentSpan{State: domain.AgentIdle}
	gone     = domain.AgentSpan{}
	crashes  = domain.AgentSpan{State: domain.AgentIdle, Failed: true, Message: heard.Outside("API error 529, overloaded.")}
	asksThis = domain.AgentSpan{State: domain.AgentBlocked, Message: heard.Outside("Run make bench?")}
)

// pastClient has been away from noon for two hours, and opens the page.
func pastClient(t *testing.T, w, h int, agents ...domain.PastAgent) *client {
	t.Helper()
	c := newClient(t)
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	c.m.now = func() time.Time { return pastNoon.Add(2 * time.Hour) }
	c.m.missed = agentCounts{done: 1}
	c.tellPast(c.m.runAction(input.ActionPast), domain.AgentPast{From: pastNoon, Agents: agents})
	return c
}

// tellPast answers what cmd asks the server.
func (c *client) tellPast(cmd tea.Cmd, p domain.AgentPast) {
	c.t.Helper()
	if len(c.backend.replies) != 1 {
		c.t.Fatalf("%d questions to the server, want one about the past", len(c.backend.replies))
	}
	c.backend.answer(domain.Result{Past: &p})
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	c.send(msg)
}

func (c *client) lineWith(text string) string {
	c.t.Helper()
	for _, l := range strings.Split(c.text(), "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	c.t.Fatalf("no %q:\n%s", text, c.text())
	return ""
}

func TestThePageShowsWhatHappenedWhileTheUserWasAway(t *testing.T) {
	t.Parallel()
	c := pastClient(t, 160, 45,
		did(1, "scroll", 0, works, 60, rests),
		did(2, "ages", -30, works, 30, asksThis),
		did(3, "checkout", 0, works, 90, crashes),
		did(4, "asleep", -60, rests),
		did(5, "closed", 0, works, 30, gone),
	)
	c.lineWith("Away for 2h")
	c.lineWith("1 agent waited 1h 30m for you.")
	c.lineWith("working   ╌╌ waiting   ✓ done   ✗ failed")
	for _, tc := range []struct{ name, line, says string }{
		{"✓ scroll", "━✓ ", "fix/scroll"},
		{"? ages", "━?╌", "Run make bench?"},
		{"✗ checkout", "━✗ ", "API error 529"},
		{"closed", "━ ", "gone"},
	} {
		l := c.lineWith(tc.name)
		if !strings.Contains(l, tc.line) || !strings.Contains(l, tc.says) {
			t.Errorf("%s: %q", tc.name, l)
		}
	}
	if strings.Contains(c.text(), "asleep") {
		t.Errorf("an agent that did nothing is listed:\n%s", c.text())
	}
	if c.m.missed != (agentCounts{}) {
		t.Error("the status bar should stop saying that there is something to see")
	}
}

func TestEnterOnThePageGoesToThatAgentAndEscapeNowhere(t *testing.T) {
	t.Parallel()
	agents := []domain.PastAgent{did(1, "scroll", 0, works), did(2, "ages", 0, works)}
	c := pastClient(t, 120, 30, agents...)
	c.typed("j")
	c.key(tea.Key{Code: tea.KeyEnter})
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0].Window != 2 || c.m.overlay != nil {
		t.Fatalf("sent %v", got)
	}

	c = pastClient(t, 120, 30, agents...)
	c.key(tea.Key{Code: tea.KeyEscape})
	if c.m.overlay != nil || len(sent[domain.ShowWindow](c.backend)) != 0 {
		t.Error("esc should only close the page")
	}

	c = pastClient(t, 120, 30, agents...)
	for y, l := range strings.Split(c.text(), "\n") {
		if strings.Contains(l, "ages") {
			c.press(10, y, 0)
			break
		}
	}
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0].Window != 2 {
		t.Errorf("a click sent %v", got)
	}
}

func TestThePageFitsEverySizeWithTheSelectedAgentOnIt(t *testing.T) {
	t.Parallel()
	var many []domain.PastAgent
	for i := range 40 {
		a := did(domain.WindowID(i+1), fmt.Sprintf("agent%02d-with-a-name-that-goes-on", i), 0, works, i+1, asksThis, i+40, crashes)
		a.Session = domain.SessionID(i/7 + 1)
		many = append(many, a)
	}
	for w := minOverlayWidth; w <= 220; w += 52 {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			t.Parallel()
			for h := 1; h <= 50; h++ {
				c := pastClient(t, w, h, many...)
				page := c.m.overlay.(*pastPage)
				page.selected = page.layout(c.m).rows[25].paneAt()
				v := page.layout(c.m)
				if len(v.lines) != h {
					t.Fatalf("%dx%d: %d lines", w, h, len(v.lines))
				}
				seen := false
				for _, l := range v.lines {
					if got := ansi.StringWidth(l.text); got != w {
						t.Fatalf("%dx%d: a line is %d wide: %q", w, h, got, ansi.Strip(l.text))
					}
					seen = seen || l.row == 25 && strings.Contains(ansi.Strip(l.text), "?") || l.row == 25 && strings.Contains(ansi.Strip(l.text), "✗")
				}
				if !seen {
					t.Fatalf("%dx%d does not show the selected agent:\n%s", w, h, c.text())
				}
			}
		})
	}
}

func TestWithoutATimeAwayThePageHasTheLastHour(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.now = func() time.Time { return pastNoon.Add(time.Hour) }
	c.tellPast(c.m.runAction(input.ActionPast), domain.AgentPast{})
	c.lineWith("The last hour")
	c.lineWith("No agent did anything.")
}

func TestTheStatusBarSaysWhatTheUserMissedWhenTheyComeBack(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	now := pastNoon.Add(2 * time.Hour)
	c.m.now = func() time.Time { return now }
	bar := func() string { line, _ := c.m.statusBar(120); return ansi.Strip(line) }
	c.tellPast(c.m.event(domain.CameBack{}), domain.AgentPast{From: pastNoon, To: now, Agents: []domain.PastAgent{
		did(1, "scroll", 0, works, 60, rests), did(2, "ages", 0, works, 30, asksThis), did(3, "busy", 0, works),
	}})
	if got := bar(); !strings.Contains(got, "while away ? 1  ✓ 1  ctrl+b e") {
		t.Fatalf("status bar %q", got)
	}
	_, spots := c.m.statusBar(c.m.width)
	if spots.missed == (span{}) {
		t.Error("nothing to click")
	}
	now = now.Add(missedFor + time.Second)
	if got := bar(); strings.Contains(got, "while away") {
		t.Errorf("it is old news: %q", got)
	}

	// Time spent on another machine is not time away.
	c.m.turnedAt = now
	c.send(eventMsg{event: domain.CameBack{}})
	if len(c.backend.replies) != 0 {
		t.Error("it asked all the same")
	}
}

func TestOfSeveralMachinesTheShortestTimeAwayCounts(t *testing.T) {
	t.Parallel()
	at := func(minutes int) time.Time { return pastNoon.Add(time.Duration(minutes) * time.Minute) }
	l := &pastLook{of: map[*view]domain.AgentPast{
		{id: "a"}: {From: at(-300)},
		{id: "b"}: {From: at(0), To: at(90)},
		{id: "c"}: {},
	}}
	if from, to, away := l.period(at(100)); !away || !from.Equal(at(0)) || !to.Equal(at(90)) {
		t.Errorf("from %v to %v, %v", from, to, away)
	}
}

func TestWhatTheUserMissedAndWhoAsksShareTheStatusBar(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked)}
	c.m.missed, c.m.missedAt = agentCounts{done: 2}, c.m.now()
	for w := 20; w <= 200; w++ {
		line, spots := c.m.statusBar(w)
		bar := ansi.Strip(line)
		at := func(s span) string { return ansi.Strip(ansi.Cut(line, s.x0, s.x1)) }
		if got := ansi.StringWidth(bar); got != w {
			t.Fatalf("%d wide at %d: %q", got, w, bar)
		}
		answer, missed, asks := strings.Contains(bar, "ctrl+b a answer"), strings.Contains(bar, "while away"), strings.Contains(bar, "Allow rm")
		if missed && !answer || asks && !missed {
			t.Fatalf("at %d the wrong one went first: %q", w, bar)
		}
		if missed && at(spots.missed) != "while away ✓ 2  ctrl+b e" || answer && !strings.HasSuffix(at(spots.answer), "ctrl+b a answer") {
			t.Fatalf("at %d clicks land on %q and %q: %q", w, at(spots.missed), at(spots.answer), bar)
		}
	}
	if line, _ := c.m.statusBar(200); !strings.Contains(ansi.Strip(line), "while away ✓ 2  ctrl+b e   1 needs you   claude  Allow rm -rf build?   ctrl+b a answer") {
		t.Errorf("wide: %q", ansi.Strip(line))
	}
}
