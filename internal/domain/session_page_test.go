package domain

import (
	"errors"
	"slices"
	"testing"
)

// twoPages has windows 1 and 2 side by side on page 1, and 3 and 4 on page 2, which
// is on screen with 4 focused.
func twoPages(t *testing.T) *Session {
	t.Helper()
	s := newSession(t, Right)
	openOn(t, s, 3, ToPage{New: true})
	if _, err := s.OpenWindow("sh", 3, Right, 4); err != nil {
		t.Fatal(err)
	}
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2})
	return s
}

func openOn(t *testing.T, s *Session, pane PaneID, to ToPage) WindowID {
	t.Helper()
	w, err := s.OpenOn("sh", pane, to)
	if err != nil {
		t.Fatal(err)
	}
	return w.ID
}

func moveTo(t *testing.T, s *Session, id WindowID, to ToPage) {
	t.Helper()
	if changed, err := s.Apply(MoveToPage{ID: id, Page: to}); err != nil || !changed {
		t.Fatalf("moving window %d to %+v: changed %v, err %v", id, to, changed, err)
	}
}

func requirePages(t *testing.T, s *Session, current PageID, want map[WindowID]PageID) {
	t.Helper()
	snap := s.Snapshot()
	if snap.Page != current {
		t.Errorf("page %d is on screen, want %d", snap.Page, current)
	}
	if len(snap.Windows) != len(want) {
		t.Errorf("%d windows, want %d", len(snap.Windows), len(want))
	}
	for _, w := range snap.Windows {
		if w.Page != want[w.ID] {
			t.Errorf("window %d is on page %d, want %d", w.ID, w.Page, want[w.ID])
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

func requireShown(t *testing.T, s *Session, focused WindowID, want ...WindowID) {
	t.Helper()
	snap := s.Snapshot()
	var got []WindowID
	for i, w := range snap.Windows {
		if snap.Shows(w) {
			got = append(got, w.ID)
		} else if len(got) > 0 {
			t.Errorf("window %d, which is not drawn, comes after %d at %d", w.ID, got, i)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) || snap.Focused != focused {
		t.Fatalf("shown %v with %d focused, want %v with %d", got, snap.Focused, want, focused)
	}
}

func viewOf(t *testing.T, s *Session, id WindowID) WindowView {
	t.Helper()
	for _, w := range s.Snapshot().Windows {
		if w.ID == id {
			return w
		}
	}
	t.Fatalf("there is no window %d", id)
	return WindowView{}
}

func TestOnlyTheWindowsOfTheCurrentPageAreShown(t *testing.T) {
	s := twoPages(t)
	requireShown(t, s, 4, 3, 4)
	if w, ok := s.Snapshot().WindowAt(5, 5); !ok || w.ID != 3 {
		t.Fatalf("window %d is at the left, want 3", w.ID)
	}
	if f := viewOf(t, s, 1).Frame; f != (Rect{W: 41, H: 24}) {
		t.Fatalf("window 1 became %+v on its page", f)
	}
}

func TestCyclePageWrapsAndGivesFocusBack(t *testing.T) {
	s := twoPages(t)
	moveTo(t, s, 4, ToPage{New: true}) // so there are three
	s.Focus(1)
	for _, want := range []struct {
		delta   int
		focused WindowID
	}{{1, 3}, {1, 4}, {1, 1}, {-1, 4}, {-1, 3}, {-1, 1}} {
		if changed, err := s.Apply(CyclePage{Delta: want.delta}); err != nil || !changed || focusedID(t, s) != want.focused {
			t.Fatalf("%+d: changed %v, err %v, focus %d, want %d", want.delta, changed, err, focusedID(t, s), want.focused)
		}
	}
}

func TestAPageWithAllMinimizedCanBeGoneTo(t *testing.T) {
	s := twoPages(t)
	s.Minimize(1)
	s.Minimize(2)
	if !s.CyclePage(1) {
		t.Fatal("page 1 still has windows")
	}
	requireShown(t, s, 0)
	if !s.RestoreMinimized() || focusedID(t, s) != 2 {
		t.Fatal("the last minimized of the page should be back")
	}
}

func TestFocusingAWindowGoesToItsPage(t *testing.T) {
	s := twoPages(t)
	if changed, err := s.Apply(FocusWindow{ID: 1}); err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	requirePages(t, s, 1, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2})
	requireShown(t, s, 1, 1, 2)
	if s.Focus(1) {
		t.Fatal("it has focus already")
	}

	s.Minimize(3)
	s.Focus(3)
	requireShown(t, s, 3, 3, 4)
}

func TestTheLastWindowFocusedOnAnotherPageStillChangesPage(t *testing.T) {
	s := twoPages(t)
	s.Minimize(1)
	s.Minimize(2)
	s.CyclePage(1) // where nothing takes focus, so 4 had it last
	if !s.Focus(4) {
		t.Fatal("focusing 4 changes the page")
	}
	requireShown(t, s, 4, 3, 4)
}

func TestFocusKeysStayOnThePage(t *testing.T) {
	s := twoPages(t)
	for _, want := range []WindowID{3, 4, 3} {
		if !s.CycleFocus(1) || focusedID(t, s) != want {
			t.Fatalf("focus is on %d, want %d", focusedID(t, s), want)
		}
	}
	if s.FocusDirection(0, Left) {
		t.Fatal("window 1 is not to the left of 3, as it is on another page")
	}
	// From a window that is named, as a script does, it goes by the page of that one.
	if !s.FocusDirection(1, Right) || focusedID(t, s) != 2 {
		t.Fatal("window 2 is to the right of 1")
	}
}

func TestTidyLeavesOtherPagesAlone(t *testing.T) {
	s := twoPages(t)
	s.Place(1, Rect{X: 3, Y: 3, W: 20, H: 8})
	s.Place(3, Rect{X: 3, Y: 3, W: 20, H: 8})
	before := viewOf(t, s, 1).Frame
	if !s.Tidy() {
		t.Fatal("window 3 was out of place")
	}
	if got := viewOf(t, s, 1).Frame; got != before {
		t.Fatalf("window 1 went to %+v", got)
	}
	if a, b := viewOf(t, s, 3).Frame, viewOf(t, s, 4).Frame; a.W+b.W != 81 || a.H != 24 || b.H != 24 {
		t.Fatalf("the two of the page should fill it: %+v and %+v", a, b)
	}
	if !s.TidyPage(1) || viewOf(t, s, 1).Frame == before || s.Page() != 2 {
		t.Fatal("a page can be tidied without going to it")
	}
}

func TestRestoreMinimizedStaysOnThePage(t *testing.T) {
	s := twoPages(t)
	s.Minimize(3)
	s.Minimize(1)
	if !s.RestoreMinimized() || focusedID(t, s) != 3 {
		t.Fatal("window 3 is the last minimized here")
	}
	if s.RestoreMinimized() {
		t.Fatal("window 1 is minimized on another page")
	}
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2})
}

func TestClosingAWindowGivesItsSpaceToItsPageOnly(t *testing.T) {
	s := twoPages(t)
	if err := s.CloseWindow(2); err != nil {
		t.Fatal(err)
	}
	if got := viewOf(t, s, 1).Frame; got != screen {
		t.Fatalf("window 1 should fill its page, got %+v", got)
	}
	if got := viewOf(t, s, 3).Frame; got != (Rect{W: 41, H: 24}) {
		t.Fatalf("window 3 became %+v", got)
	}
	requireShown(t, s, 4, 3, 4)
}

func TestAPageGoesAwayWithItsLastWindow(t *testing.T) {
	s := twoPages(t)
	s.Focus(1)
	s.Focus(4)
	s.CloseWindow(4)
	requireShown(t, s, 3, 3)
	s.CloseWindow(3)
	requirePages(t, s, 1, map[WindowID]PageID{1: 1, 2: 1})
	requireShown(t, s, 1, 1, 2)
	if s.CyclePage(1) {
		t.Fatal("the page that lost its last window is still there")
	}
	// Its number does not come back.
	openOn(t, s, 5, ToPage{New: true})
	requirePages(t, s, 3, map[WindowID]PageID{1: 1, 2: 1, 5: 3})
}

func TestAPageOnScreenGoesAwayWithItsLastMinimizedWindow(t *testing.T) {
	s := twoPages(t)
	s.Minimize(3)
	s.Minimize(4)
	s.CloseWindow(3)
	requireShown(t, s, 0)
	s.CloseWindow(4)
	requireShown(t, s, 2, 1, 2)
}

func TestTheNextPageShownIsTheOneUsedLastThatShowsSomething(t *testing.T) {
	s := twoPages(t)
	openOn(t, s, 5, ToPage{New: true})
	s.Focus(1)
	s.Focus(3)
	s.Minimize(3)
	s.Minimize(4)
	s.Focus(5)
	s.CloseWindow(5)
	requireShown(t, s, 1, 1, 2)
}

func TestClosingTheLastWindowOfAnotherPageStaysHere(t *testing.T) {
	s := twoPages(t)
	s.CloseWindow(1)
	s.CloseWindow(2)
	requirePages(t, s, 2, map[WindowID]PageID{3: 2, 4: 2})
	requireShown(t, s, 4, 3, 4)
}

func TestTheOnlyPageCanLoseAllItsWindows(t *testing.T) {
	s := newSession(t)
	s.CloseWindow(1)
	if s.CyclePage(1) {
		t.Fatal("there is no page to go to")
	}
	openOn(t, s, 2, ToPage{New: true})
	requirePages(t, s, 1, map[WindowID]PageID{2: 1})
}

func TestMovingAWindowToAnotherPageStaysOnThisOne(t *testing.T) {
	s := twoPages(t)
	moveTo(t, s, 0, ToPage{Of: 1}) // 4, which has focus
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 1})
	requireShown(t, s, 3, 3)
	if got := viewOf(t, s, 3).Frame; got != screen {
		t.Fatalf("window 3 should have the space that 4 left, got %+v", got)
	}
	// Window 2 is at the very place that 4 had, at the edge, so there is no step past it.
	if a, b := viewOf(t, s, 2).Frame, viewOf(t, s, 4).Frame; a == b {
		t.Fatalf("both are at %+v", a)
	}
	s.CyclePage(1)
	requireShown(t, s, 4, 1, 2, 4)
}

func TestMovingAWindowByPages(t *testing.T) {
	s := twoPages(t)
	moveTo(t, s, 1, ToPage{New: true})
	requirePages(t, s, 2, map[WindowID]PageID{1: 3, 2: 1, 3: 2, 4: 2})
	moveTo(t, s, 1, ToPage{Delta: 1}) // from the last around to the first
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2})
	moveTo(t, s, 1, ToPage{Delta: -1})
	requirePages(t, s, 2, map[WindowID]PageID{1: 2, 2: 1, 3: 2, 4: 2})
}

func TestMovingTheLastWindowOffAPageFollowsIt(t *testing.T) {
	s := twoPages(t)
	s.CloseWindow(3)
	moveTo(t, s, 4, ToPage{Of: 1})
	requirePages(t, s, 1, map[WindowID]PageID{1: 1, 2: 1, 4: 1})
	requireShown(t, s, 4, 1, 2, 4)
}

func TestAWindowThatFocusFellToKeepsIt(t *testing.T) {
	t.Parallel()
	fell := func() *Session {
		s := newSession(t, Right)
		moveTo(t, s, 2, ToPage{New: true})
		requireShown(t, s, 1, 1)
		return s
	}
	s := fell()
	moveTo(t, s, 1, ToPage{Of: 2})
	requireShown(t, s, 1, 1, 2)

	s = fell()
	s.CloseWindow(openOn(t, s, 3, ToPage{New: true}))
	requireShown(t, s, 1, 1)
}

func TestMovesThatChangeNothing(t *testing.T) {
	s := twoPages(t)
	s.CloseWindow(3)
	for _, to := range []ToPage{{}, {New: true}, {Of: 4}, {Delta: 2}} {
		if changed, err := s.MoveToPage(4, to); changed || err != nil {
			t.Errorf("%+v: changed %v, err %v", to, changed, err)
		}
	}
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 4: 2})
}

func TestMovesThatAreRefused(t *testing.T) {
	s := twoPages(t)
	if _, err := s.Apply(MoveToPage{ID: 9, Page: ToPage{New: true}}); !errors.Is(err, ErrUnknownWindow) {
		t.Errorf("window 9: %v", err)
	}
	if _, err := s.Apply(MoveToPage{ID: 1, Page: ToPage{Of: 9}}); !errors.Is(err, ErrUnknownWindow) {
		t.Errorf("the page of window 9: %v", err)
	}
	if _, err := s.Apply(MoveToPage{ID: 1, Page: ToPage{New: true, Of: 3}}); !errors.Is(err, errWhichPage) {
		t.Errorf("two pages at once: %v", err)
	}
	if _, err := s.OpenOn("sh", 9, ToPage{Of: 9}); !errors.Is(err, ErrUnknownWindow) {
		t.Errorf("opening on the page of window 9: %v", err)
	}
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2})
}

func TestAMinimizedWindowIsMovedMinimized(t *testing.T) {
	s := twoPages(t)
	s.Minimize(4)
	moveTo(t, s, 4, ToPage{Of: 1})
	requireShown(t, s, 3, 3)
	if got := viewOf(t, s, 3).Frame; got != (Rect{W: 41, H: 24}) {
		t.Fatalf("a minimized window gives up no space, but 3 became %+v", got)
	}
	s.CyclePage(1)
	requireShown(t, s, 2, 1, 2)
	if !s.RestoreMinimized() {
		t.Fatal("window 4 is minimized on this page now")
	}
	requireShown(t, s, 4, 1, 2, 4)
}

func TestAMaximizedWindowIsMovedMaximized(t *testing.T) {
	s := twoPages(t)
	before := viewOf(t, s, 4).Frame
	s.ToggleMaximize(4)
	moveTo(t, s, 4, ToPage{Of: 1})
	if got := viewOf(t, s, 3).Frame; got != (Rect{W: 41, H: 24}) {
		t.Fatalf("window 3 became %+v", got)
	}
	if w := viewOf(t, s, 4); !w.Maximized || w.Frame != screen {
		t.Fatalf("window 4 is no longer maximized: %+v", w)
	}
	s.ToggleMaximize(4)
	if got := viewOf(t, s, 4).Frame; got != before {
		t.Fatalf("it went back to %+v, want %+v", got, before)
	}
}

func TestAPinnedWindowStaysOnItsPage(t *testing.T) {
	s := twoPages(t)
	s.Place(4, Rect{X: 20, Y: 5, W: 30, H: 10})
	s.TogglePin(4)
	s.CyclePage(1)
	requireShown(t, s, 2, 1, 2)

	moveTo(t, s, 4, ToPage{Of: 1})
	requireShown(t, s, 2, 1, 2, 4)
	if o := drawOrder(s); o[len(o)-1] != 4 {
		t.Fatalf("a pinned window should be on top of its new page: %v", o)
	}
}

func TestOpeningOnAnotherPageInTheBackground(t *testing.T) {
	s := twoPages(t)
	back := func(id WindowID) {
		t.Helper()
		if !s.Background(id, 4, 2) {
			t.Fatalf("window %d should go to the back", id)
		}
		requireShown(t, s, 4, 3, 4)
	}
	first := openOn(t, s, 5, ToPage{New: true})
	back(first)
	if got := viewOf(t, s, first).Frame; got != screen {
		t.Fatalf("the first window of a page should fill it, got %+v", got)
	}
	second := openOn(t, s, 6, ToPage{Of: first})
	back(second)
	requirePages(t, s, 2, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2, 5: 3, 6: 3})
	s.CyclePage(1)
	requireShown(t, s, first, first, second)
}

func TestOpeningInTheBackgroundWhereNothingHasFocus(t *testing.T) {
	s := twoPages(t)
	s.Minimize(3)
	s.Minimize(4)
	if id := openOn(t, s, 5, ToPage{Of: 1}); !s.Background(id, 0, 2) {
		t.Fatal("the page should be back")
	}
	requireShown(t, s, 0)
	if id := openOn(t, s, 6, ToPage{Of: 1}); !s.StartMinimized(id, 2) {
		t.Fatal("the window should be minimized")
	}
	requireShown(t, s, 0)
	// On the same page there is nothing to give focus back to.
	if id := openOn(t, s, 7, ToPage{}); s.Background(id, 0, 2) || focusedID(t, s) != id {
		t.Fatal("the window should have kept focus")
	}
}

func TestASplitOpensOnThePageOfTheWindowItSplits(t *testing.T) {
	s := twoPages(t)
	if _, err := s.OpenWindow("sh", 1, Down, 5); err != nil {
		t.Fatal(err)
	}
	requirePages(t, s, 1, map[WindowID]PageID{1: 1, 2: 1, 3: 2, 4: 2, 5: 1})
	requireShown(t, s, 5, 1, 2, 5)
}

func TestPagesAreKeptOverARestart(t *testing.T) {
	srv := NewServer()
	s := mustCreate(t, srv, "work")
	s.SetArea(screen)
	for _, to := range []ToPage{{}, {New: true}, {New: true}, {Of: 3}} {
		openOn(t, s, srv.NewPaneID(), to)
	}
	s.CloseWindow(2) // so that the numbers of the pages have a gap
	want := map[WindowID]PageID{1: 1, 3: 3, 4: 3}

	restored := func() *Session {
		t.Helper()
		got, err := NewServer().RestoreSession(srv.Save()[0], "sh")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := restored()
	requirePages(t, got, 3, want)
	requireShown(t, got, 4, 3, 4)

	// Without a focused window to tell which page was on screen.
	s.Minimize(3)
	s.Minimize(4)
	got = restored()
	requirePages(t, got, 3, want)
	requireShown(t, got, 0)
	openOn(t, got, 99, ToPage{New: true})
	if got.Page() != 4 {
		t.Fatalf("the new page is %d, want one after those that were there", got.Page())
	}
}

func TestASavedPageWithNoWindowsIsNotShown(t *testing.T) {
	got, err := NewServer().RestoreSession(SavedSession{Name: "work", Area: screen, Page: 7, Windows: []SavedWindow{
		{ID: 1, Page: 2, Frame: screen},
	}}, "sh")
	if err != nil {
		t.Fatal(err)
	}
	requireShown(t, got, 1, 1)
}

func TestEveryWindowIsListedWithItsPage(t *testing.T) {
	srv := NewServer()
	s := mustCreate(t, srv, "work")
	s.SetArea(screen)
	openOn(t, s, srv.NewPaneID(), ToPage{})
	openOn(t, s, srv.NewPaneID(), ToPage{New: true})
	before := srv.Windows()
	if len(before) != 2 || before[0].Page != 1 || before[1].Page != 2 {
		t.Fatalf("listed %+v", before)
	}
	moveTo(t, s, 2, ToPage{Of: 1})
	if after := srv.Windows(); after[1].Page != 1 || after[1].Equal(before[1]) {
		t.Fatalf("listed %+v", after)
	}
}

func TestAJobHasAPageForAsLongAsThatIsThere(t *testing.T) {
	srv := NewServer()
	s := mustCreate(t, srv, "work")
	s.SetArea(screen)
	openOn(t, s, srv.NewPaneID(), ToPage{})
	if got := s.PageOfJob(7); got != (ToPage{New: true}) {
		t.Fatalf("a job without a page opens on %+v", got)
	}
	openOn(t, s, srv.NewPaneID(), s.PageOfJob(7))
	s.SetJobPage(7, s.Page())
	s.SetJobPage(8, 9) // which is not there
	if got := s.PageOfJob(8); got != (ToPage{New: true}) {
		t.Fatalf("job 8 opens on %+v", got)
	}

	restored, err := NewServer().RestoreSession(srv.Save()[0], "sh")
	if err != nil {
		t.Fatal(err)
	}
	if got := restored.PageOfJob(7); got != (ToPage{Of: 2}) {
		t.Fatalf("after a restart the job opens on %+v", got)
	}

	// Its windows may be gone while one that was moved there keeps the page.
	moveTo(t, s, 1, ToPage{Of: 2})
	s.CloseWindow(2)
	if got := s.PageOfJob(7); got != (ToPage{Of: 1}) {
		t.Fatalf("the job opens on %+v", got)
	}
	s.CloseWindow(1)
	openOn(t, s, srv.NewPaneID(), ToPage{})
	if got := s.PageOfJob(7); got != (ToPage{New: true}) || len(srv.Save()[0].JobPages) != 0 {
		t.Fatalf("its page is gone, and it opens on %+v", got)
	}

	s.SetJobPage(7, s.Page())
	srv.ForgetJobPages(7)
	if got := s.PageOfJob(7); got != (ToPage{New: true}) {
		t.Fatalf("a new job with the number of an old one opens on %+v", got)
	}
}

func TestTilingWithANewWindow(t *testing.T) {
	s := twoPages(t)
	add := func(pane PaneID) WindowID {
		t.Helper()
		id := openOn(t, s, pane, ToPage{Of: 3})
		s.TileWith(id)
		return id
	}
	requireTiled := func(ids ...WindowID) {
		t.Helper()
		for i, tile := range Tile(len(ids), screen) {
			if got := viewOf(t, s, ids[i]).Frame; got != tile {
				t.Errorf("window %d is at %+v, want %+v", ids[i], got, tile)
			}
		}
	}
	other := viewOf(t, s, 1).Frame
	add(5)
	requireTiled(3, 4, 5)
	add(6)
	requireTiled(3, 4, 5, 6)
	if got := viewOf(t, s, 1).Frame; got != other {
		t.Errorf("window 1 is on another page, and went to %+v", got)
	}

	// What the user did with the windows holds: their order, and which one is maximized,
	// pinned or minimized.
	a, b := viewOf(t, s, 3).Frame, viewOf(t, s, 4).Frame
	s.Place(3, b)
	s.Place(4, a)
	s.ToggleMaximize(5)
	pin := Rect{X: 20, Y: 5, W: 30, H: 10}
	s.Place(6, pin)
	s.TogglePin(6)
	add(7)
	if w := viewOf(t, s, 5); !w.Maximized {
		t.Errorf("window 5 is no longer maximized: %+v", w)
	}
	s.ToggleMaximize(5)
	requireTiled(4, 3, 5, 7)
	if got := viewOf(t, s, 6).Frame; got != pin {
		t.Errorf("the pinned window went to %+v", got)
	}
	s.Minimize(4)
	add(8)
	requireTiled(3, 5, 7, 8)
}

func TestAWindowThatFocusFallsToHasNoBell(t *testing.T) {
	for what, leave := range map[string]func(*Session){
		"closing":    func(s *Session) { s.CloseWindow(4); s.CloseWindow(3) },
		"minimizing": func(s *Session) { s.Focus(1); s.MarkBell(2); s.Minimize(1) },
		"moving":     func(s *Session) { s.Focus(1); s.MarkBell(2); s.MoveToPage(1, ToPage{Of: 3}) },
	} {
		s := twoPages(t)
		s.MarkBell(1)
		s.MarkBell(2)
		leave(s)
		if w, ok := s.Focused(); !ok || w.Bell {
			t.Errorf("%s: window %d has focus: %v, and a bell: %v", what, w.ID, ok, w.Bell)
		}
	}
}
