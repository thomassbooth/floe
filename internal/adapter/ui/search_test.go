package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// searcher is a client whose timers run out only when the test says so.
type searcher struct {
	*client
	b      *historyBackend
	timers map[time.Duration][]tea.Msg
}

func newSearcher(t *testing.T) *searcher {
	t.Helper()
	c, b := newHistory(t)
	s := &searcher{client: c, b: b, timers: map[time.Duration][]tea.Msg{}}
	c.m.after = func(d time.Duration, msg tea.Msg) tea.Cmd {
		s.timers[d] = append(s.timers[d], msg)
		return nil
	}
	// Time stands still, so a frame comes only when a test says so, however
	// slow the machine is.
	now := time.Now()
	c.m.now = func() time.Time { return now }
	c.copyMode()
	c.waiting = nil
	return s
}

func (s *searcher) pass(d time.Duration) {
	s.t.Helper()
	msgs := s.timers[d]
	s.timers[d] = nil
	for _, msg := range msgs {
		s.send(msg)
	}
}

func (s *searcher) press(code rune) {
	s.t.Helper()
	s.key(tea.Key{Code: code})
}

// answers has the server answer the oldest search left.
func (s *searcher) answers(h domain.History) {
	s.t.Helper()
	if len(s.b.histories) == 0 {
		s.t.Fatal("nothing was searched for")
	}
	s.b.histories[0] <- h
	s.b.histories = s.b.histories[1:]
	s.settle()
}

func (s *searcher) asked(want ...string) {
	s.t.Helper()
	for i := range want {
		want[i] = "search 1 " + want[i]
	}
	if !slices.Equal(s.b.asked, want) {
		s.t.Fatalf("asked for %q, want %q", s.b.asked, want)
	}
}

func (s *searcher) is(line, x int, count string) {
	s.t.Helper()
	if c := s.m.copyMode; c.at != (domain.Place{Line: line, X: x}) || c.matchCount(s.m) != count {
		s.t.Fatalf("at %v with %q, want %d,%d with %q", c.at, c.matchCount(s.m), line, x, count)
	}
}

func matchesOn(lines ...int) domain.History {
	var h domain.History
	for _, line := range lines {
		h.Matches = append(h.Matches, domain.Match{Line: line, From: 5, To: 6})
	}
	return h
}

func TestABurstOfKeysSearchesOnce(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?1")
	s.keys("2")
	first := s.timers[searchPause]
	s.timers[searchPause] = nil
	s.keys("3")
	for _, msg := range first {
		s.send(msg)
	}
	s.asked()
	s.pass(searchPause)
	s.asked("123")
	s.answers(matchesOn(50, 60))
	s.is(60, 5, "2 of 2")
	if s.m.topOf(1) != 55 {
		t.Errorf("the match is shown from line %d on", s.m.topOf(1))
	}
}

func TestAnAnswerToAnOlderQueryIsIgnored(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?1")
	s.pass(searchPause)
	s.keys("2")
	s.answers(matchesOn(50))
	s.is(99, 0, "…")
	s.pass(searchPause)
	s.asked("1", "12")
	s.answers(matchesOn(60, 61))
	s.is(61, 5, "2 of 2")
	s.keys("3") // what is known is not of this query
	s.is(61, 5, "…")

	s.press(tea.KeyBackspace)
	s.press(tea.KeyBackspace)
	s.press(tea.KeyBackspace) // empty clears at once
	s.is(99, 0, "")
	if s.m.topOf(1) != 90 {
		t.Errorf("it shows line %d on", s.m.topOf(1))
	}
	s.pass(searchPause)
	s.asked("1", "12")
}

func TestEnterSearchesWithoutAPauseAndKeysWaitForTheMatch(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?ab")
	s.press(tea.KeyEnter)
	s.asked("ab")
	s.keys("nvh")
	s.pass(searchPause)
	s.asked("ab")
	s.is(99, 0, "…")
	s.answers(matchesOn(70, 80, 90))
	s.is(80, 4, "3 matches")
	if from, to, ok := s.m.copyMode.selected(); !ok || from != (domain.Place{Line: 80, X: 4}) || to != (domain.Place{Line: 80, X: 5}) {
		t.Errorf("selected %v to %v", from, to)
	}
	if len(sent[domain.SendKey](s.b.fakeBackend)) != 0 {
		t.Error("keys reached the program")
	}
}

func TestKeysDoNotWaitForever(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("/ab")
	s.press(tea.KeyEnter)
	s.keys("0k")
	s.pass(searchPatience)
	s.is(98, 0, "…")
	if s.m.notice != "the search takes long" {
		t.Errorf("notice %q", s.m.notice)
	}
	s.answers(matchesOn(70)) // it counts, but the cursor has moved on
	s.is(98, 0, "1 match")

	s.keys("/cd")
	s.press(tea.KeyEnter)
	s.keys("v")
	s.press(tea.KeyEscape) // never waits
	if s.m.copyMode != nil {
		t.Fatal("still in copy mode")
	}
	s.answers(matchesOn(70))
	if s.m.copyMode != nil || s.m.topOf(1) != domain.Live {
		t.Error("a late answer did something")
	}
}

func TestSteppingThroughMatches(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?ab")
	s.press(tea.KeyEnter)
	s.answers(matchesOn(41, 60, 95))
	s.is(95, 5, "3 of 3")
	s.keys("n")
	s.is(60, 5, "2 of 3")
	s.keys("nn")
	s.is(95, 5, "3 of 3") // round
	s.keys("N")
	s.is(41, 5, "1 of 3")
	s.asked("ab")

	// Line 41 goes as more is printed.
	s.b.print(s.client, 5)
	s.keys("N")
	s.is(60, 5, "1 of 2")
	s.keys("N")
	s.is(95, 5, "2 of 2")
	// There may be more past the last one now.
	s.keys("Nh")
	s.asked("ab", "ab")
	s.is(95, 5, "2 of 2")
	s.answers(matchesOn(60, 95, 103))
	s.is(103, 4, "3 matches")
}

func TestMatchesKeepUpWithTheProgram(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?ab")
	s.press(tea.KeyEnter)
	s.answers(matchesOn(60))
	s.pass(searchPatience) // as long as searchRefresh
	draw := func() {
		waiting := s.waiting
		s.m.nextFrame = time.Time{}
		s.send(frameMsg{})
		s.waiting = waiting // without that for the next change, which never comes
	}
	for range 5 {
		s.b.print(s.client, 1)
		draw()
	}
	s.asked("ab")
	if n := len(s.timers[searchRefresh]); n != 1 {
		t.Fatalf("%d timers", n)
	}
	s.pass(searchRefresh)
	s.asked("ab", "ab")
	s.is(60, 5, "1 of 1") // until the answer is here
	s.b.print(s.client, 1)
	draw()
	if n := len(s.timers[searchRefresh]); n != 0 {
		t.Fatal("another search is due before the last was answered")
	}
	h := matchesOn(60, 104)
	h.More = true
	s.answers(h)
	s.is(60, 5, "1 of 2+")
}

func TestEscapeInThePromptGoesBack(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?ab")
	s.press(tea.KeyEnter)
	s.answers(matchesOn(60, 70))
	s.is(70, 5, "2 of 2")
	top := s.m.topOf(1)
	s.keys("/zz")
	s.pass(searchPause)
	s.answers(domain.History{Matches: []domain.Match{{Line: 45}}})
	s.is(45, 0, "1 of 1")
	s.press(tea.KeyEscape)
	s.is(70, 5, "2 of 2")
	if s.m.topOf(1) != top || s.m.overlay != nil {
		t.Errorf("it shows line %d on", s.m.topOf(1))
	}
	s.keys("n") // up still
	s.is(60, 5, "1 of 2")
}

func TestASearchThatFindsNothingOrFails(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("n")
	if s.m.notice != "nothing to search for: press / first" {
		t.Errorf("notice %q", s.m.notice)
	}
	s.keys("/ab")
	s.pass(searchPause)
	s.answers(domain.History{})
	s.press(tea.KeyEnter)
	s.is(99, 0, "no matches")
	s.keys("n")
	if s.m.notice != "no matches for ab" {
		t.Errorf("notice %q", s.m.notice)
	}

	s.keys("/cd")
	s.press(tea.KeyEnter)
	s.keys("0")
	s.answers(domain.History{Err: errors.New("lost")})
	s.is(99, 0, "search failed")
	s.keys("n") // asks again
	s.asked("ab", "cd", "cd")
	s.b.away = true
	s.answers(matchesOn(98))
	s.is(98, 5, "1 of 1")
	s.keys("n")
	if s.m.notice != "no search, as the server does not answer" {
		t.Errorf("notice %q", s.m.notice)
	}
}

func TestThePromptEndsWithCopyMode(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("/ab")
	s.change(func(snap *domain.Snapshot) { snap.Windows[0].Minimized = true })
	if s.m.copyMode != nil || s.m.overlay != nil {
		t.Error("something is still open")
	}
	s.pass(searchPause)
	s.asked()
}

func TestPastedTextIsSearchedFor(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("/")
	s.send(tea.PasteMsg{Content: "a b\n"})
	s.pass(searchPause)
	s.asked("a b")
}

func TestTheCountFitsANarrowPrompt(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?line")
	s.press(tea.KeyEnter)
	s.answers(domain.History{Matches: slices.Repeat([]domain.Match{{Line: 95, To: 3}}, 1), More: true})
	for _, width := range []int{100, 40, 26} {
		if line, _ := s.m.statusBar(width); !strings.Contains(line, "COPY") || !strings.Contains(line, "1 of 1+") {
			t.Errorf("at width %d: %q", width, line)
		}
	}
}

func TestAfterAResizeTheNextMatchIsSearchedForAgain(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("?ab")
	s.press(tea.KeyEnter)
	s.answers(matchesOn(60, 70))
	s.m.copyMode.search.width++
	s.keys("n")
	s.asked("ab", "ab")
	s.answers(matchesOn(50, 70))
	s.is(50, 5, "1 of 2")
}

func TestTheNextMatchIsFoundFromAnywhere(t *testing.T) {
	t.Parallel()
	s := newSearcher(t)
	s.keys("/ab")
	s.press(tea.KeyEnter)
	s.answers(domain.History{Matches: []domain.Match{{Line: 60, From: 2, To: 3}, {Line: 60, From: 5, To: 8}, {Line: 80, From: 0, To: 1}}})
	for _, c := range []struct {
		from       domain.Place
		next, prev int // which match
	}{
		{domain.Place{Line: 50}, 0, 2},
		{domain.Place{Line: 60, X: 2}, 1, 2},
		{domain.Place{Line: 60, X: 3}, 1, 0},
		{domain.Place{Line: 60, X: 7}, 2, 1},
		{domain.Place{Line: 80}, 0, 1},
		{domain.Place{Line: 90}, 0, 2},
	} {
		matches := s.m.copyMode.search.matches
		if got, _ := s.m.matchFrom(c.from, 1); got != matches[c.next] {
			t.Errorf("after %v comes %v", c.from, got)
		}
		if got, _ := s.m.matchFrom(c.from, -1); got != matches[c.prev] {
			t.Errorf("before %v comes %v", c.from, got)
		}
	}
}

// wideBackend has a full history behind a large window, and costs nothing itself.
type wideBackend struct {
	*fakeBackend
	grid domain.Grid
}

func (b *wideBackend) State(domain.PaneID) (domain.PaneState, bool) {
	return domain.PaneState{Scrollback: domain.MaxMatches}, true
}

func (b *wideBackend) Grid(_ domain.PaneID, top int) (domain.Grid, bool) {
	g := b.grid
	g.Top = min(max(top, 0), domain.MaxMatches)
	return g, true
}

// BenchmarkSearching shows that what the UI does does not grow with the matches.
func BenchmarkSearching(b *testing.B) {
	const w, h = 200, 50
	rows := slices.Repeat([]string{strings.Repeat("some needle text ", 12)[:w-2]}, h-3)
	open := func(query string, count int) Model {
		back := &wideBackend{fakeBackend: &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}, grid: gridOf(rows...)}
		m := New(back, Options{Config: Config{Keymap: input.DefaultKeymap()}})
		frame := domain.Rect{W: w, H: h - 1}
		for _, msg := range []tea.Msg{
			tea.WindowSizeMsg{Width: w, Height: h},
			eventMsg{from: back, event: domain.LayoutChanged{Snapshot: domain.Snapshot{
				Session: 1, Name: "work", Area: frame, Focused: 1,
				Windows: []domain.WindowView{{ID: 1, Pane: 1, Title: "sh", Focused: true, Frame: frame, Content: frame.Inset(1)}},
			}}},
		} {
			next, _ := m.Update(msg)
			m = next.(Model)
		}
		m.after = func(time.Duration, tea.Msg) tea.Cmd { return nil }
		m.enterCopyMode()
		if m.copyMode == nil {
			b.Fatal(m.notice)
		}
		if query != "" {
			s := &textSearch{query: query, finder: domain.NewFinder(query), known: true, asked: true, width: w - 2}
			for line := range count {
				s.matches = append(s.matches, domain.Match{Line: line, From: 5, To: 10})
			}
			m.copyMode.search = s
		}
		return m
	}
	for _, c := range []struct {
		name, query string
		count       int
	}{
		{"no search", "", 0},
		{"1 match, none on screen", "absent", 1},
		{"10000 matches, none on screen", "absent", domain.MaxMatches},
		{"10000 matches, 517 on screen", "needle", domain.MaxMatches},
	} {
		m := open(c.query, c.count)
		b.Run("frame/"+c.name, func(b *testing.B) {
			for b.Loop() {
				m.draw()
			}
		})
		b.Run("output/"+c.name, func(b *testing.B) {
			for b.Loop() {
				next, _ := m.Update(changedMsg{from: m.backend})
				m = next.(Model)
			}
		})
		if c.count > 0 {
			b.Run("next/"+c.name, func(b *testing.B) {
				for b.Loop() {
					m.stepMatch(1)
				}
			})
		}
	}
}
