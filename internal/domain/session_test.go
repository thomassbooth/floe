package domain

import (
	"maps"
	"slices"
	"testing"
)

var screen = Rect{W: 80, H: 24}

// newSession opens one window, then one more per split. Window n shows
// pane n.
func newSession(t *testing.T, splits ...Direction) *Session {
	t.Helper()
	s := NewSession(1, "test")
	s.SetArea(screen)
	for i, d := range append([]Direction{Right}, splits...) {
		if _, err := s.OpenWindow("sh", 0, d, PaneID(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func focusedID(t *testing.T, s *Session) WindowID {
	t.Helper()
	w, ok := s.Focused()
	if !ok {
		t.Fatal("expected a focused window")
	}
	return w.ID
}

func frames(s *Session) map[WindowID]Rect {
	out := map[WindowID]Rect{}
	for _, w := range s.Snapshot().Windows {
		out[w.ID] = w.Frame
	}
	return out
}

func order(s *Session) []WindowID {
	var out []WindowID
	for _, w := range s.Snapshot().Windows {
		out = append(out, w.ID)
	}
	return out
}

func TestSessionSplitHalvesTheFocusedWindow(t *testing.T) {
	tests := []struct {
		dir      Direction
		old, new Rect
	}{
		{Right, Rect{W: 41, H: 24}, Rect{X: 40, W: 40, H: 24}},
		{Left, Rect{X: 40, W: 40, H: 24}, Rect{W: 41, H: 24}},
		{Down, Rect{W: 80, H: 13}, Rect{Y: 12, W: 80, H: 12}},
		{Up, Rect{Y: 12, W: 80, H: 12}, Rect{W: 80, H: 13}},
	}
	for _, tt := range tests {
		t.Run(tt.dir.String(), func(t *testing.T) {
			s := newSession(t, tt.dir)
			got := frames(s)
			if got[1] != tt.old || got[2] != tt.new {
				t.Fatalf("got %v", got)
			}
			if focusedID(t, s) != 2 {
				t.Fatal("new window should have focus")
			}
		})
	}
}

func TestSessionSplitTooSmallOpensOffsetWindow(t *testing.T) {
	tests := []struct {
		name     string
		at, want Rect
	}{
		{"with room beside it", Rect{X: 10, Y: 5, W: 20, H: 10}, Rect{X: 12, Y: 6, W: 20, H: 10}},
		{"at the edge of the screen", Rect{X: 60, W: 20, H: 24}, Rect{X: 62, Y: 1, W: 18, H: 23}},
		{"smallest, in the corner", Rect{X: 68, Y: 21, W: 12, H: 3}, Rect{X: 66, Y: 20, W: 12, H: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSession(t)
			s.Place(1, tt.at)
			s.OpenWindow("sh", 0, Right, 2)
			if got := frames(s); got[1] != tt.at || got[2] != tt.want {
				t.Fatalf("got %v, want window 1 untouched and window 2 at %v", got, tt.want)
			}
		})
	}
}

func TestSessionClosingASplitUndoesItWhateverElseIsThere(t *testing.T) {
	for name, before := range map[string]func(*Session){
		"a window floats over it": func(s *Session) { s.OpenAt("sh", 3, Rect{}) },
		"it was maximized":        func(s *Session) { s.ToggleMaximize(2) },
		// Window 2 is then too narrow and shown wider than its place.
		"the terminal is small": func(s *Session) { s.Place(2, Rect{X: 60, W: 20, H: 24}); s.SetArea(Rect{W: 40, H: 11}) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSession(t, Down)
			before(s)
			s.Focus(2)
			want := frames(s)
			w, err := s.OpenWindow("sh", 0, Down, 9)
			if err != nil {
				t.Fatal(err)
			}
			if frames(s)[2] == want[2] {
				t.Fatal("window 2 should have been split")
			}
			s.CloseWindow(w.ID)
			if got := frames(s); !maps.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

func TestSessionClosingASplitWithNoRoomInASmallerTerminalLeavesNoTrace(t *testing.T) {
	// In the smaller terminal window 4 rounds to a place that lines up with window 2.
	s := newSession(t, Right, Right)
	before := frames(s)
	s.OpenWindow("sh", 0, Right, 4)
	s.SetArea(Rect{W: 40, H: 11})
	s.CloseWindow(4)
	s.SetArea(screen)
	if got := frames(s); !maps.Equal(got, before) {
		t.Fatalf("got %v, want %v", got, before)
	}
}

func TestSessionCloseGivesSpaceToALinedUpNeighbor(t *testing.T) {
	// 1 | (2 / 3): closing 3 gives its space to 2, then closing 2 gives the
	// right half to 1.
	s := newSession(t, Right, Down)
	s.CloseWindow(3)
	if got := frames(s)[2]; got != (Rect{X: 40, W: 40, H: 24}) {
		t.Fatalf("window 2 = %+v", got)
	}
	s.CloseWindow(2)
	if got := frames(s)[1]; got != screen {
		t.Fatalf("window 1 = %+v", got)
	}
}

func TestSessionCloseGivesSpaceToAGroupThatCoversTheSide(t *testing.T) {
	// 1 | (2 / 3): closing 1 hands the left half to 2 and 3 together.
	s := newSession(t, Right, Down)
	s.CloseWindow(1)
	got := frames(s)
	if got[2] != (Rect{W: 80, H: 13}) || got[3] != (Rect{Y: 12, W: 80, H: 12}) {
		t.Fatalf("got %v", got)
	}
}

func TestSessionCloseIgnoresANeighborThatStartsACellBefore(t *testing.T) {
	// 1 | 2, with 2 two rows down and 1 one row down, ending where 2 does. Window
	// 1 starts a row before window 2, so it does not take the space.
	s := newSession(t, Right)
	s.Place(2, Rect{X: 40, Y: 2, W: 40, H: 20})
	s.Place(1, Rect{Y: 1, W: 41, H: 21})
	s.CloseWindow(2)
	if got := frames(s)[1]; got != (Rect{Y: 1, W: 41, H: 21}) {
		t.Fatalf("window 1 should be untouched, got %+v", got)
	}
}

func TestSessionCloseIgnoresNeighborsThatStickOut(t *testing.T) {
	// (1 / 3) | 2, with 2 full height. Closing 1: window 2 touches its right
	// side but sticks out below it, so 3 underneath takes the space instead.
	s := newSession(t, Right)
	s.Focus(1)
	s.OpenWindow("sh", 0, Down, 3)
	s.CloseWindow(1)
	got := frames(s)
	if got[3] != (Rect{W: 41, H: 24}) {
		t.Fatalf("window 3 should grow up, got %+v", got[3])
	}
	if got[2] != (Rect{X: 40, W: 40, H: 24}) {
		t.Fatalf("window 2 should be untouched, got %+v", got[2])
	}
}

func TestSessionClosePrefersRecentNeighbor(t *testing.T) {
	// 1 | 2 | 3 in a row: closing 2 can merge with either side.
	s := newSession(t)
	s.Place(1, Rect{W: 20, H: 24})
	s.OpenWindow("sh", 0, Right, 2)
	s.OpenWindow("sh", 0, Right, 3)
	s.Place(2, Rect{X: 20, W: 20, H: 24})
	s.Place(3, Rect{X: 40, W: 20, H: 24})
	s.Focus(1)
	s.Focus(3)
	s.CloseWindow(2)
	if got := frames(s)[3]; got != (Rect{X: 20, W: 40, H: 24}) {
		t.Fatalf("window 3 should take the space, got %+v", got)
	}
}

func TestSessionCloseLeavesUnalignedWindowsAlone(t *testing.T) {
	s := newSession(t, Right)
	s.Place(1, Rect{X: 2, Y: 2, W: 20, H: 10})
	s.CloseWindow(2)
	if got := frames(s)[1]; got != (Rect{X: 2, Y: 2, W: 20, H: 10}) {
		t.Fatalf("window 1 = %+v", got)
	}
}

func TestSessionOpenAt(t *testing.T) {
	s := newSession(t)
	center := Rect{X: 20, Y: 6, W: 40, H: 12}
	w, err := s.OpenAt("sh", 2, center)
	if err != nil {
		t.Fatal(err)
	}
	got := frames(s)
	if got[w.ID] != center {
		t.Fatalf("new window = %+v", got[w.ID])
	}
	if got[1] != screen {
		t.Fatalf("existing window should be untouched, got %+v", got[1])
	}
	if focusedID(t, s) != w.ID || order(s)[1] != w.ID {
		t.Fatal("the new window should be focused and on top")
	}

	// A second one in the same spot steps aside instead of hiding the first.
	w3, _ := s.OpenAt("sh", 3, center)
	if got := frames(s)[w3.ID]; got != (Rect{X: 22, Y: 7, W: 40, H: 12}) {
		t.Fatalf("second window = %+v", got)
	}

	// Frames are kept on screen.
	w4, _ := s.OpenAt("sh", 4, Rect{X: 70, Y: 20, W: 40, H: 12})
	if got := frames(s)[w4.ID]; got != (Rect{X: 40, Y: 12, W: 40, H: 12}) {
		t.Fatalf("off-screen window = %+v", got)
	}
	if _, err := s.OpenAt("sh", 4, center); err == nil {
		t.Fatal("a pane may only be shown once")
	}
}

func TestSessionOpenWindowRejectsDuplicatePane(t *testing.T) {
	s := newSession(t)
	if _, err := s.OpenWindow("sh", 0, Right, 1); err == nil {
		t.Fatal("a pane may only be shown once")
	}
	if got, ok := s.WindowForPane(1); !ok || got.ID != 1 {
		t.Fatal("pane lookup failed")
	}
}

func TestSessionFocusBringsWindowToFront(t *testing.T) {
	s := newSession(t, Right, Down) // 1 | (2 / 3), 3 on top
	if !slices.Equal(order(s), []WindowID{1, 2, 3}) {
		t.Fatalf("order = %v", order(s))
	}
	if !s.Focus(1) || !slices.Equal(order(s), []WindowID{2, 3, 1}) {
		t.Fatalf("order = %v", order(s))
	}
	if s.Focus(1) {
		t.Fatal("focusing the top window again changes nothing")
	}
	if hit, ok := s.Snapshot().WindowAt(10, 10); !ok || hit.ID != 1 {
		t.Fatal("hit test should find window 1")
	}
}

func TestSessionCloseReturnsFocusToMostRecent(t *testing.T) {
	s := newSession(t, Right, Right) // windows 1, 2, 3; 3 focused
	s.Focus(1)
	s.Focus(3)

	if err := s.CloseWindow(3); err != nil {
		t.Fatal(err)
	}
	if got := focusedID(t, s); got != 1 {
		t.Fatalf("focus = %d, want 1", got)
	}
	if o := order(s); o[len(o)-1] != 1 {
		t.Fatalf("the newly focused window should be on top: %v", o)
	}

	s.CloseWindow(1)
	s.CloseWindow(2)
	if _, ok := s.Focused(); ok || s.Len() != 0 {
		t.Fatal("session should be empty")
	}
}

func TestSessionFocusDirectionPrefersRecentWindowOnTies(t *testing.T) {
	// 1 | (2 / 3)
	s := newSession(t, Right, Down)
	if !s.FocusDirection(0, Left) || focusedID(t, s) != 1 {
		t.Fatal("expected focus to move left to 1")
	}
	// 2 and 3 share the edge equally; 3 was focused more recently.
	if !s.FocusDirection(0, Right) || focusedID(t, s) != 3 {
		t.Fatalf("expected focus to return to 3, got %d", focusedID(t, s))
	}
	if !s.FocusDirection(0, Up) || focusedID(t, s) != 2 {
		t.Fatal("expected focus to move up to 2")
	}
	if s.FocusDirection(0, Up) {
		t.Fatal("nothing above 2, focus should not change")
	}
}

func TestSessionPlaceKeepsWindowOnScreen(t *testing.T) {
	s := newSession(t, Right)
	if !s.Place(2, Rect{X: 10, Y: 3, W: 30, H: 10}) {
		t.Fatal("expected a change")
	}
	if got := frames(s)[2]; got != (Rect{X: 10, Y: 3, W: 30, H: 10}) {
		t.Fatalf("got %+v", got)
	}
	if !s.Place(2, Rect{X: 70, Y: -4, W: 30, H: 10}) {
		t.Fatal("expected a change")
	}
	if got := frames(s)[2]; got != (Rect{X: 50, Y: 0, W: 30, H: 10}) {
		t.Fatalf("got %+v", got)
	}
	if s.Place(99, Rect{}) {
		t.Fatal("unknown window")
	}
}

func TestSessionResizeEdge(t *testing.T) {
	start := Rect{X: 20, Y: 5, W: 30, H: 10}
	tests := []struct {
		name string
		edge Direction
		pos  int
		want Rect
	}{
		{"right edge out", Right, 60, Rect{X: 20, Y: 5, W: 40, H: 10}},
		{"right edge stops at the screen", Right, 999, Rect{X: 20, Y: 5, W: 60, H: 10}},
		{"right edge stops at the minimum", Right, 0, Rect{X: 20, Y: 5, W: MinWindow.W, H: 10}},
		{"left edge out keeps the right edge", Left, 10, Rect{X: 10, Y: 5, W: 40, H: 10}},
		{"left edge in stops at the minimum", Left, 999, Rect{X: 50 - MinWindow.W, Y: 5, W: MinWindow.W, H: 10}},
		{"top edge up", Up, 0, Rect{X: 20, Y: 0, W: 30, H: 15}},
		{"bottom edge down stops at the screen", Down, 99, Rect{X: 20, Y: 5, W: 30, H: 19}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSession(t)
			s.Place(1, start)
			s.ResizeEdge(1, tt.edge, tt.pos)
			if got := frames(s)[1]; got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSessionKeyboardResize(t *testing.T) {
	s := newSession(t)
	s.Place(1, Rect{X: 10, Y: 5, W: 30, H: 10})

	s.Resize(0, Right, 4)
	s.Resize(0, Down, 2)
	if got := frames(s)[1]; got != (Rect{X: 10, Y: 5, W: 34, H: 12}) {
		t.Fatalf("grow: %+v", got)
	}
	s.Resize(0, Left, 4)
	s.Resize(0, Up, 2)
	if got := frames(s)[1]; got != (Rect{X: 10, Y: 5, W: 30, H: 10}) {
		t.Fatalf("shrink: %+v", got)
	}

	// Against the right and bottom edges, growing extends left and up.
	s.Place(1, Rect{X: 50, Y: 14, W: 30, H: 10})
	s.Resize(0, Right, 4)
	s.Resize(0, Down, 2)
	if got := frames(s)[1]; got != (Rect{X: 46, Y: 12, W: 34, H: 12}) {
		t.Fatalf("grow at the edge: %+v", got)
	}
}

func TestSessionMoveShiftsFocusedWindow(t *testing.T) {
	s := newSession(t)
	s.Place(1, Rect{X: 10, Y: 5, W: 30, H: 10})
	s.Move(0, Right, 4)
	s.Move(0, Down, 2)
	if got := frames(s)[1]; got != (Rect{X: 14, Y: 7, W: 30, H: 10}) {
		t.Fatalf("got %+v", got)
	}
	s.Move(0, Left, 99)
	if got := frames(s)[1]; got.X != 0 {
		t.Fatalf("should stop at the screen edge, got %+v", got)
	}
	if s.Move(0, Left, 1) {
		t.Fatal("already at the edge")
	}
}

func TestSessionCycleFocusWraps(t *testing.T) {
	s := newSession(t, Right, Right) // 3 focused
	if !s.CycleFocus(1) || focusedID(t, s) != 1 {
		t.Fatalf("next after 3 should wrap to 1, got %d", focusedID(t, s))
	}
	if !s.CycleFocus(-1) || focusedID(t, s) != 3 {
		t.Fatalf("previous from 1 should wrap to 3, got %d", focusedID(t, s))
	}
	if o := order(s); o[len(o)-1] != 3 {
		t.Fatalf("the focused window comes to the front: %v", o)
	}
}

func TestSessionToggleMaximize(t *testing.T) {
	s := newSession(t, Right)
	if !s.ToggleMaximize(2) {
		t.Fatal("expected a change")
	}
	snap := s.Snapshot()
	if w := snap.Windows[1]; w.Frame != screen || !w.Maximized {
		t.Fatalf("maximized window = %+v", w)
	}
	if !s.ToggleMaximize(2) {
		t.Fatal("expected a change")
	}
	if w := s.Snapshot().Windows[1]; w.Frame != (Rect{X: 40, W: 40, H: 24}) || w.Maximized {
		t.Fatalf("restored window = %+v", w)
	}

	// A nudge that cannot move it does not forget where it was.
	s.ToggleMaximize(2)
	if s.Move(2, Right, 2) || s.Resize(2, Down, 2) || s.Place(2, screen) {
		t.Fatal("a maximized window has nowhere to go")
	}
	s.ToggleMaximize(2)
	if w := s.Snapshot().Windows[1]; w.Frame != (Rect{X: 40, W: 40, H: 24}) {
		t.Fatalf("restored after a nudge = %+v", w)
	}

	// Moving a maximized window keeps it where it was moved to.
	s.ToggleMaximize(2)
	s.Place(2, Rect{X: 5, Y: 5, W: 20, H: 8})
	if s.Snapshot().Windows[1].Maximized {
		t.Fatal("a moved window is no longer maximized")
	}
}

func TestSessionScalesWindowsWithTheArea(t *testing.T) {
	s := newSession(t, Right)
	s.ToggleMaximize(1)
	s.SetArea(Rect{W: 160, H: 48})

	got := frames(s)
	if got[1] != (Rect{W: 160, H: 48}) {
		t.Fatalf("maximized window should fill the new area: %+v", got[1])
	}
	if got[2] != (Rect{X: 81, W: 79, H: 48}) {
		t.Fatalf("window 2 should keep its half: %+v", got[2])
	}
	s.ToggleMaximize(1)
	if got := frames(s)[1]; got != (Rect{W: 82, H: 48}) {
		t.Fatalf("restore frame should scale too: %+v", got)
	}
}

func TestSessionSnapshot(t *testing.T) {
	s := newSession(t, Right)
	snap := s.Snapshot()
	if snap.Focused != 2 || len(snap.Windows) != 2 || snap.Session != 1 || snap.Name != "test" {
		t.Fatalf("unexpected snapshot %+v", snap)
	}
	w := snap.Windows[1]
	if w.Content != (Rect{X: 41, Y: 1, W: 38, H: 22}) {
		t.Fatalf("content = %+v", w.Content)
	}
	if f, ok := snap.FocusedWindow(); !ok || f.ID != 2 {
		t.Fatal("focused window lookup failed")
	}
}

func TestSessionMarksBusyWindowsAndBellsOnUnfocusedOnes(t *testing.T) {
	s := newSession(t, Right) // window 2 focused
	if !s.SetBusy(2, true) || s.SetBusy(2, true) {
		t.Fatal("any window can be busy, and is marked once")
	}
	if s.MarkBell(2) {
		t.Fatal("the focused window never rings")
	}
	if !s.MarkBell(1) {
		t.Fatal("expected a bell")
	}
	if w := s.Snapshot().Windows[0]; !w.Bell || w.Busy {
		t.Fatalf("window 1 = %+v", w)
	}
	if !s.Focus(1) {
		t.Fatal("focusing changes the window")
	}
	snap := s.Snapshot()
	if w := snap.Windows[1]; w.Bell {
		t.Fatalf("focusing should clear the bell: %+v", w)
	}
	if w := snap.Windows[0]; !w.Busy {
		t.Fatalf("losing focus leaves a window busy: %+v", w)
	}
	if !s.SetBusy(2, false) || s.SetBusy(99, true) {
		t.Fatal("busy should clear, and unknown panes are ignored")
	}
}

func TestSessionSetTitle(t *testing.T) {
	s := newSession(t)
	if !s.SetTitle(1, "vim") || s.SetTitle(1, "vim") || s.SetTitle(9, "x") {
		t.Fatal("SetTitle should report changes only")
	}
	if got := s.Snapshot().Windows[0].Title; got != "vim" {
		t.Fatalf("title = %q", got)
	}
}

func TestKeyString(t *testing.T) {
	tests := map[string]Key{
		"ctrl+b":     {Code: 'b', Mod: ModCtrl},
		"|":          {Code: '|', Text: "|"},
		"shift+left": {Code: KeyLeft, Mod: ModShift},
		"esc":        {Code: KeyEscape},
	}
	for want, k := range tests {
		if got := k.String(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestSessionMinimizeHidesWindowAndMovesFocus(t *testing.T) {
	s := newSession(t, Right, Down) // 1 left, 2 top right, 3 bottom right, focused
	before := s.Snapshot()

	if !s.Minimize(3) || s.Minimize(3) || s.Minimize(99) {
		t.Fatal("a shown window minimizes once; unknown ones are ignored")
	}
	if got := focusedID(t, s); got != 2 {
		t.Fatalf("focus went to %d, want the last focused window 2", got)
	}
	snap := s.Snapshot()
	if w := snap.Windows[0]; w.ID != 3 || !w.Minimized || w.Focused {
		t.Fatalf("minimized windows come first, unfocused: %+v", w)
	}
	if w := snap.Windows[0]; w.Frame != before.Windows[2].Frame {
		t.Fatalf("a minimized window keeps its frame: %+v", w)
	}
	if _, ok := snap.WindowAt(70, 20); ok {
		t.Fatal("a minimized window is not under the mouse")
	}

	// Focus, cycling and tidying pass it by.
	if s.FocusDirection(0, Down) {
		t.Fatal("there is nothing shown below window 2")
	}
	s.CycleFocus(1)
	s.CycleFocus(1)
	if got := focusedID(t, s); got != 2 {
		t.Fatalf("cycling should skip window 3, focused %d", got)
	}
	s.Tidy()
	for _, w := range s.Snapshot().Windows {
		if w.ID != 3 && w.Frame.H != screen.H {
			t.Fatalf("two shown windows tidy into halves: %+v", w)
		}
	}

	// Focusing it shows it again, on top.
	if !s.Focus(3) {
		t.Fatal("focusing a minimized window changes it")
	}
	snap = s.Snapshot()
	if w := snap.Windows[len(snap.Windows)-1]; w.ID != 3 || w.Minimized || !w.Focused {
		t.Fatalf("window 3 should be back on top: %+v", w)
	}
}

func TestSessionRestoreMinimizedBringsBackTheLatest(t *testing.T) {
	s := newSession(t, Right, Right)
	s.Minimize(1)
	s.Minimize(3)
	s.Minimize(2)
	if _, ok := s.Focused(); ok {
		t.Fatal("with every window minimized, none has focus")
	}
	for _, want := range []WindowID{2, 3, 1} {
		if !s.RestoreMinimized() || focusedID(t, s) != want {
			t.Fatalf("expected window %d back", want)
		}
	}
	if s.RestoreMinimized() {
		t.Fatal("nothing is left to restore")
	}
}

func TestSessionClosingAMinimizedWindowLeavesTheLayout(t *testing.T) {
	s := newSession(t, Right) // 1 left half, 2 right half
	s.Minimize(2)
	if err := s.CloseWindow(2); err != nil {
		t.Fatal(err)
	}
	if w := s.Snapshot().Windows[0]; w.Frame.W != screen.W/2+1 {
		t.Fatalf("window 1 should keep its half, not take hidden space: %+v", w)
	}
	if s.RestoreMinimized() {
		t.Fatal("a closed window cannot be restored")
	}
}

// drawOrder returns the windows shown, back to front.
func drawOrder(s *Session) []WindowID {
	var ids []WindowID
	for _, w := range s.Snapshot().Windows {
		if !w.Minimized {
			ids = append(ids, w.ID)
		}
	}
	return ids
}

func TestSessionPinnedWindowStaysAboveTheFocusedOne(t *testing.T) {
	s := newSession(t, Right, Right)
	s.Focus(1)
	if !s.TogglePin(0) {
		t.Fatal("pinning should change the window")
	}
	s.Focus(2)
	s.Focus(3)
	if got := drawOrder(s); !slices.Equal(got, []WindowID{2, 3, 1}) {
		t.Fatalf("draw order = %v, want the pinned window 1 last", got)
	}
	if focusedID(t, s) != 3 {
		t.Fatalf("focused = %d, want 3: pinning does not take focus", focusedID(t, s))
	}

	s.Focus(1)
	s.TogglePin(0)
	s.Focus(2)
	if got := drawOrder(s); !slices.Equal(got, []WindowID{3, 1, 2}) {
		t.Fatalf("after unpinning, draw order = %v, want the focused window last", got)
	}
}

func TestSessionPinnedWindowsStackAmongThemselves(t *testing.T) {
	s := newSession(t, Right, Right)
	s.Focus(1)
	s.TogglePin(0)
	s.Focus(2)
	s.TogglePin(0)
	s.Focus(3)
	if got := drawOrder(s); !slices.Equal(got, []WindowID{3, 1, 2}) {
		t.Fatalf("draw order = %v", got)
	}
	s.Focus(1)
	if got := drawOrder(s); !slices.Equal(got, []WindowID{3, 2, 1}) {
		t.Fatalf("focusing a pinned window should raise it over the other: %v", got)
	}
}

func TestSessionPinnedWindowFillingTheScreenDoesNotHideOthers(t *testing.T) {
	s := newSession(t, Right)
	s.TogglePin(0)
	s.ToggleMaximize(2)
	s.Focus(1)
	if got := drawOrder(s); !slices.Equal(got, []WindowID{2, 1}) {
		t.Fatalf("draw order = %v, want the focused window in front", got)
	}
	// It stays pinned, and floats again once it is put back.
	s.ToggleMaximize(2)
	if got := drawOrder(s); !slices.Equal(got, []WindowID{1, 2}) {
		t.Fatalf("draw order = %v, want the pinned window in front", got)
	}
}

func TestSessionTidyPassesPinnedWindowsBy(t *testing.T) {
	s := newSession(t, Right, Right)
	s.Place(3, Rect{X: 5, Y: 5, W: 20, H: 10})
	s.TogglePin(0)
	s.Tidy()
	got := frames(s)
	if got[3] != (Rect{X: 5, Y: 5, W: 20, H: 10}) {
		t.Fatalf("the pinned window moved to %+v", got[3])
	}
	if got[1].W+got[2].W != screen.W+1 || got[1].H != screen.H {
		t.Fatalf("the others should fill the screen: %+v", got)
	}
}

func TestSessionPinnedNeighborKeepsItsSizeWhenAWindowCloses(t *testing.T) {
	s := newSession(t, Right)
	before := frames(s)[1]
	s.Focus(1)
	s.TogglePin(0)
	if err := s.CloseWindow(2); err != nil {
		t.Fatal(err)
	}
	if got := frames(s)[1]; got != before {
		t.Fatalf("the pinned window went from %+v to %+v", before, got)
	}
}

func TestSessionMinimizedWindowStaysPinned(t *testing.T) {
	s := newSession(t, Right)
	s.TogglePin(0)
	s.Minimize(2)
	if s.TogglePin(0) && focusedID(t, s) != 1 {
		t.Fatal("minimizing should move focus to window 1")
	}
	s.TogglePin(0) // window 1 back as it was
	s.RestoreMinimized()
	view, _ := s.Snapshot().FocusedWindow()
	if view.ID != 2 || !view.Pinned {
		t.Fatalf("window 2 should come back pinned: %+v", view)
	}
}

func TestSessionRenameWindow(t *testing.T) {
	s := newSession(t, Right)
	s.SetTitle(1, "sh")
	if !s.RenameWindow(1, "  build ") {
		t.Fatal("renaming should change the window")
	}
	s.SetTitle(1, "make")
	view := s.Snapshot().Windows
	var w WindowView
	for _, v := range view {
		if v.ID == 1 {
			w = v
		}
	}
	if w.Name != "build" || w.Title != "make" {
		t.Fatalf("name = %q, title = %q: the title should go on following the program", w.Name, w.Title)
	}

	if !s.RenameWindow(1, "   ") {
		t.Fatal("clearing the name should change the window")
	}
	if got := s.windows[1].Name; got != "" {
		t.Fatalf("a blank name should clear it, got %q", got)
	}
	if s.RenameWindow(9, "x") {
		t.Fatal("there is no window 9 to rename")
	}
}

func TestSessionTogglePinWithoutWindows(t *testing.T) {
	s := NewSession(1, "empty")
	s.SetArea(screen)
	if s.TogglePin(0) {
		t.Fatal("there is nothing to pin")
	}
}

func TestSessionReturnsWindowsWhenTheAreaComesBack(t *testing.T) {
	s := newSession(t, Right, Down)
	s.OpenAt("sh", 4, Rect{X: 7, Y: 3, W: 33, H: 11})
	s.OpenAt("sh", 5, Rect{X: 13, Y: 5, W: 31, H: 9})
	s.ToggleMaximize(5)
	before := frames(s)

	for _, a := range []Rect{{W: 37, H: 11}, {W: 5, H: 2}, {}, {W: 211, H: 59}, {W: 79, H: 23}} {
		s.SetArea(a)
	}
	s.SetArea(screen)
	if got := frames(s); !maps.Equal(got, before) {
		t.Fatalf("got %v, want %v", got, before)
	}
	s.ToggleMaximize(5)
	if got := frames(s)[5]; got != (Rect{X: 13, Y: 5, W: 31, H: 9}) {
		t.Fatalf("where it was before it was maximized: %+v", got)
	}
}

func TestSessionKeepsWhatWasDoneWhileTheAreaWasSmall(t *testing.T) {
	small := Rect{W: 47, H: 13}

	t.Run("a moved window stays moved, the others return", func(t *testing.T) {
		s := newSession(t, Right)
		s.OpenAt("sh", 3, Rect{X: 7, Y: 3, W: 33, H: 11})
		before := frames(s)
		s.SetArea(small)
		s.Place(3, Rect{X: 0, Y: 0, W: 20, H: 6})
		s.SetArea(screen)
		got := frames(s)
		if got[1] != before[1] || got[2] != before[2] {
			t.Fatalf("got %v, want 1 and 2 as in %v", got, before)
		}
		if got[3] != (Rect{W: 34, H: 11}) {
			t.Fatalf("window 3 = %+v", got[3])
		}
	})

	t.Run("resizing moves only the edge that was dragged", func(t *testing.T) {
		s := newSession(t)
		s.OpenAt("sh", 2, Rect{X: 7, Y: 3, W: 33, H: 11})
		s.SetArea(small)
		s.ResizeEdge(2, Right, 40)
		s.SetArea(screen)
		if got := frames(s)[2]; got != (Rect{X: 7, Y: 3, W: 61, H: 11}) {
			t.Fatalf("window 2 = %+v", got)
		}
	})

	t.Run("a split undone leaves no trace", func(t *testing.T) {
		s := newSession(t, Right)
		before := frames(s)
		small := Rect{W: 61, H: 13}
		s.SetArea(small)
		s.OpenWindow("sh", 2, Right, 3)
		s.SetArea(screen)
		if got := frames(s); got[2].Right()-1 != got[3].X || got[3].Right() != screen.W || got[1].Right()-1 != got[2].X {
			t.Fatalf("the windows should still line up: %v", got)
		}
		s.SetArea(small)
		s.CloseWindow(3)
		s.SetArea(screen)
		if got := frames(s); !maps.Equal(got, before) {
			t.Fatalf("got %v, want %v", got, before)
		}
	})
}
