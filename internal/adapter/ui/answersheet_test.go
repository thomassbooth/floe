package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// sheet opens the answer sheet with the agents of work:1, work:2 and so on, of
// which the first has waited longest.
func sheet(t *testing.T, w, h int, agents ...domain.Agent) (*client, *time.Time) {
	t.Helper()
	c, now := asking(t, w, h)
	c.m.overlay = nil
	for i, a := range agents {
		a.Since = now.Add(-time.Duration(len(agents)-i) * time.Minute)
		c.m.agents = append(c.m.agents, agentIn(1, "work", domain.WindowID(i+1), domain.PaneID(i+1), a))
	}
	c.m.runAction(input.ActionAnswer)
	if len(agents) > 0 && c.m.overlay == nil {
		t.Fatal("the sheet did not open")
	}
	return c, now
}

func (c *client) wants(texts ...string) {
	c.t.Helper()
	screen := c.text()
	for _, want := range texts {
		if !strings.Contains(screen, want) {
			c.t.Errorf("no %q:\n%s", want, screen)
		}
	}
}

// goes has the server say that an answer was typed.
func (c *client) goes(pane domain.PaneID, question string) {
	c.t.Helper()
	o := c.m.overlay.(*answerSheet)
	c.send(answeredMsg{by: &o.reading, of: readingOf{agent: paneAt{on: c.m.view, pane: pane}, question: question}})
}

func TestTheSheetGoesThroughTheQuestionsLongestWaitingFirst(t *testing.T) {
	t.Parallel()
	c, now := sheet(t, 120, 30, choice("a", "Which first?", "The test", "The docs"), choice("b", "Which limit?", "Per key"), working)
	c.wants("waiting 3m   1 of 2", "Which first?", "2  The docs", "1-2 answer", "Then  claude  Which limit?")
	c.typed("2")
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("answered %+v at once", got)
	}
	*now = now.Add(time.Second)
	c.typed("22")
	if got := c.answers(); len(got) != 1 || got[0].Pane != 1 || got[0].Answers[0].Picks[0] != 2 {
		t.Fatalf("sent %+v, want the second answer of the first agent once", got)
	}
	c.wants("Which first?", "Answering…")

	// It is on to the next though the list of agents still has the first.
	c.goes(1, "a")
	c.wants("Which limit?", "1 answer")
	if text := c.text(); strings.Contains(text, "Which first?") || strings.Contains(text, " of ") || strings.Contains(text, "Then ") {
		t.Errorf("only one is left:\n%s", text)
	}
	c.typed("1")
	if got := c.answers(); len(got) != 1 {
		t.Fatalf("a key meant for the last question answered this one: %+v", got)
	}
	c.m.agents[0].Agent = working
	*now = now.Add(time.Second)
	c.typed("1")
	c.goes(2, "b")
	if c.m.overlay != nil {
		t.Error("the sheet should close after the last question")
	}
}

func TestTabSkipsAQuestionWithoutAnsweringIt(t *testing.T) {
	t.Parallel()
	c, now := sheet(t, 120, 30, choice("a", "First?", "Yes"), choice("b", "Second?", "Yes"), choice("c", "Third?", "Yes"))
	c.key(tea.Key{Code: tea.KeyTab})
	c.wants("Second?", "2 of 3", "Then  claude  Third?")
	c.key(tea.Key{Code: tea.KeyTab, Mod: tea.ModShift})
	c.key(tea.Key{Code: tea.KeyTab, Mod: tea.ModShift})
	c.wants("Third?", "3 of 3", "Then  claude  First?")
	*now = now.Add(time.Second)
	c.typed("1")
	c.goes(3, "c")
	c.wants("First?", "1 of 2")
}

func TestTheSheetStaysWhenSomeoneElseAnswers(t *testing.T) {
	t.Parallel()
	c, _ := sheet(t, 120, 30, choice("a", "First?", "Yes"))
	c.text()
	c.m.agents[0].Agent = working
	c.wants("No agent is asking anything any more.", "esc close")
	c.typed("1") // must not reach the window
	if c.m.overlay == nil || len(sent[domain.SendKey](c.backend)) != 0 {
		t.Error("a key meant for the sheet got past it")
	}
	c.key(tea.Key{Code: tea.KeyEscape})
	if c.m.overlay != nil {
		t.Error("esc should close it")
	}
}

func TestTheSheetSaysWhyAnAnswerFailed(t *testing.T) {
	t.Parallel()
	c, now := sheet(t, 120, 30, choice("a", "First?", "Yes"))
	c.text()
	*now = now.Add(time.Second)
	c.typed("1")
	o := c.m.overlay.(*answerSheet)
	c.send(answeredMsg{by: &o.reading, of: o.of, result: domain.Result{Err: errors.New("someone is typing there")}})
	c.wants("First?", "✗ someone is typing there")
	c.typed("1")
	if got := c.answers(); len(got) != 2 {
		t.Errorf("sent %+v", got)
	}
}

func TestWhatCannotBeAnsweredInTheSheetLeadsToItsWindow(t *testing.T) {
	t.Parallel()
	c, now := sheet(t, 120, 30, blocked)
	c.wants("Allow rm -rf build?", "It has to be answered in its window.", "enter answer in its window")
	*now = now.Add(time.Second)
	c.typed("1")
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("sent %+v", got)
	}
	c.key(tea.Key{Code: tea.KeyEnter})
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0].Window != 1 || c.m.overlay != nil {
		t.Errorf("enter sent %v", got)
	}
}

func TestNoSheetOpensWithNothingToAnswer(t *testing.T) {
	t.Parallel()
	c, _ := sheet(t, 120, 30)
	if c.m.overlay != nil || !strings.Contains(c.m.info, "no agent is asking") {
		t.Errorf("overlay %v, info %q", c.m.overlay, c.m.info)
	}
}

func TestAClickOnAnAnswerPicksIt(t *testing.T) {
	t.Parallel()
	c, now := sheet(t, 120, 30, choice("a", "First?", "Yes", "No"), choice("b", "Second?", "Yes"))
	at := func(text string) (int, int) {
		t.Helper()
		for y, line := range strings.Split(c.text(), "\n") {
			if i := strings.Index(line, text); i >= 0 {
				return ansi.StringWidth(line[:i]), y
			}
		}
		t.Fatalf("no %q:\n%s", text, c.text())
		return 0, 0
	}
	x, y := at("2  No")
	*now = now.Add(time.Second)
	c.press(x+4, y, 0)
	if got := c.answers(); len(got) != 1 || got[0].Answers[0].Picks[0] != 2 {
		t.Fatalf("sent %+v", got)
	}
	x, y = at("Then  ")
	c.press(x, y, 0)
	c.wants("Second?", "2 of 2")

	// A click on a window goes there.
	c.press(testWindow.X+3, testWindow.Y+2, 0)
	if c.m.overlay != nil || len(sent[domain.FocusWindow](c.backend)) != 1 {
		t.Errorf("a click past the sheet: overlay %v, sent %v", c.m.overlay, c.backend.applied)
	}
}

func TestTheSheetLeavesTheWindowsAsTheyAre(t *testing.T) {
	t.Parallel()
	c, _ := sheet(t, 120, 40, choice("a", "First?", "Yes"))
	if c.m.dimmed() {
		t.Error("the windows are dimmed")
	}
	v := c.m.overlay.(*answerSheet).layout(c.m)
	if v.box.X != c.m.sessionX || v.box.Right() != 120 || v.box.Bottom() != 40 || v.box.H != minSheet {
		t.Errorf("the sheet is at %+v", v.box)
	}
}

func TestTheSheetFitsEverySizeAndCanAlwaysBeAnswered(t *testing.T) {
	t.Parallel()
	long := choice("a", strings.Repeat("make bench BASE=origin/main && ", 20)+"END", "Yes", "Yes, and don't ask again for commands like it", "No")
	for w := minOverlayWidth; w <= 170; w += 27 {
		for h := 1; h <= 46; h += 3 {
			c, now := sheet(t, w, h, long, choice("b", "Second?", "Yes"))
			for range 400 {
				screen := c.screen()
				v := c.m.overlay.(*answerSheet).layout(c.m)
				if v.box.Y < 0 || v.box.H > h || v.box.Bottom() != h || screen.Height() != h {
					t.Fatalf("%dx%d: the sheet is at %+v", w, h, v.box)
				}
				for _, l := range v.lines {
					if got := ansi.StringWidth(l); got != v.box.W {
						t.Fatalf("%dx%d: a line is %d wide, not %d: %q", w, h, got, v.box.W, ansi.Strip(l))
					}
				}
				if v.complete {
					break
				}
				*now = now.Add(pagePause)
				c.typed(" ")
			}
			*now = now.Add(time.Second)
			c.typed("1")
			if got := c.answers(); len(got) != 1 {
				t.Fatalf("%dx%d: sent %+v:\n%s", w, h, got, c.text())
			}
		}
	}
}

func TestAPhoneShowsAQuestionWholeIfItCan(t *testing.T) {
	t.Parallel()
	c, _ := sheet(t, 40, 20, choice("a", "make bench\nCompare the speed\nAnd more\nDo you want to proceed?", "Yes", "Yes, and don't ask again for make bench", "No, and tell Claude what to do differently"), choice("b", "Second?", "Yes"))
	c.wants("Do you want to proceed?", "1-3 answer   tab next   esc later")
	c, _ = sheet(t, 40, 20, choice("a", strings.Repeat("line\n", 30), "Yes"), choice("b", "Second?", "Yes"))
	c.wants("more lines", "space read on   tab next   esc later")
}

func TestOnlyTheQuestionTheSheetOpensOnHasItsKey(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	waits := choice("a", "First?", "Yes")
	waits.Since = now.Add(-time.Minute)
	withOtherWindow(c, waits)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, waits)}
	if got := row(c.screen(), otherWindow.Bottom()-1); !strings.Contains(got, " ctrl+b a answer ") {
		t.Errorf("the border says %q", got)
	}
	longer := blocked
	longer.Since = now.Add(-time.Hour)
	c.m.agents = append(c.m.agents, agentIn(2, "other", 5, 5, longer))
	if got := row(c.screen(), otherWindow.Bottom()-1); strings.Contains(got, "answer") {
		t.Errorf("both keys go to another agent first: %q", got)
	}
}

func TestTheStatusBarHasTheAnswerKeyWhileSomeoneAsks(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	bar := func() (string, barSpots) {
		line, spots := c.m.statusBar(c.m.width)
		return ansi.Strip(line), spots
	}
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 5, 7, failed)}
	if s, spots := bar(); strings.Contains(s, "answer") || spots.answer != (span{}) {
		t.Errorf("nobody asks anything: %q", s)
	}
	c.m.agents = append(c.m.agents, agentIn(1, "work", 2, 2, blocked))
	s, spots := bar()
	if got := strings.Index(s, "ctrl+b a answer"); got < spots.answer.x0 || got >= spots.answer.x1 {
		t.Fatalf("%q has it at %d, clicks at %+v", s, got, spots.answer)
	}
	c.press(spots.answer.x0, c.m.statusBarRow(), 0)
	if _, ok := c.m.overlay.(*answerSheet); !ok {
		t.Errorf("a click opened %s", fmt.Sprintf("%T", c.m.overlay))
	}
}

func TestTheStatusBarSaysWhatTheFirstToAnswerAsks(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	bar := func(w int) string { line, _ := c.m.statusBar(w); return ansi.Strip(line) }
	first := choice("a", "Which limit should come first,\nper key or per address, when a caller is over both of them at once?", "Per key")
	first.Since = c.m.now().Add(-time.Hour)
	second := choice("b", "Which font?", "Sans")
	second.Since = c.m.now().Add(-time.Minute)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 5, 7, second), agentIn(1, "work", 6, 8, first)}
	if got := bar(200); !strings.Contains(got, "2 need you   claude  Which limit should come first, per key or per address") || strings.Contains(got, "font") {
		t.Errorf("wide: %q", got)
	}
	was := false
	for w := 20; w <= 200; w++ {
		got := bar(w)
		if n := ansi.StringWidth(got); n != w {
			t.Fatalf("%d wide at %d: %q", n, w, got)
		}
		shows := strings.Contains(got, "Which")
		if was && !shows || shows && !strings.Contains(got, "ctrl+b a answer   ") {
			t.Fatalf("at %d the question takes room from the rest: %q", w, got)
		}
		was = shows
	}
	if !strings.Contains(bar(100), "Which limit") {
		t.Errorf("no question at 100: %q", bar(100))
	}
}
