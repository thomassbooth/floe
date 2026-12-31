package domain

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

// sessStep is plain data. N and M pick a window, a direction and so on when the step
// runs, so that any step can be left out and the rest still makes sense.
type sessStep struct {
	Kind string
	N, M int
}

// sessAreas are ordinary sizes of a terminal less the status bar, and two small ones.
var sessAreas = []Size{{80, 23}, {100, 29}, {120, 39}, {211, 58}, {61, 16}, {40, 11}}

// sessKinds are what a user or a script does, those that build a layout more often.
var sessKinds = []string{
	"split", "split", "split", "new", "new", "newpage", "newpage", "openon", "back", "helper", "tiled",
	"close", "focus", "focus", "dir", "cycle", "page", "move", "resize", "place", "edge", "snap", "max",
	"min", "min", "unmin", "pin", "tidy", "topage", "topage", "area", "bell", "name",
}

type sessWorld struct {
	server *Server
	s      *Session
}

func newSessWorld() sessWorld {
	server := NewServer()
	s, err := server.CreateSession("work")
	if err != nil {
		panic(err)
	}
	s.SetArea(Rect{W: 80, H: 23})
	w := sessWorld{server, s}
	w.do(sessStep{Kind: "split"})
	return w
}

func (w sessWorld) ids() []WindowID {
	ids := w.s.stack.IDs()
	slices.Sort(ids)
	return ids
}

func (w sessWorld) pick(n int) WindowID {
	ids := w.ids()
	return ids[n%len(ids)]
}

// shownNow are the windows on screen, back to front.
func (w sessWorld) shownNow() []WindowID { return w.s.visible(w.s.page) }

// command is what a step sends to the session, or nil if it is no command of its own.
func (w sessWorld) commandOf(st sessStep) Command {
	id, dir := w.pick(st.N), Direction(st.M%4)
	switch st.Kind {
	case "focus":
		return FocusWindow{ID: id}
	case "dir":
		return FocusDirection{Dir: dir}
	case "cycle":
		return CycleFocus{Delta: st.M%3 - 1}
	case "page":
		return CyclePage{Delta: st.M%3 - 1}
	case "move":
		return MoveWindow{ID: id, Dir: dir, Amount: 1 + st.M%9}
	case "resize":
		return ResizeWindow{ID: id, Dir: dir, Amount: 1 + st.M%9}
	case "place":
		return PlaceWindow{ID: id, Frame: Rect{X: st.M % 71, Y: st.M % 19, W: 12 + st.M%47, H: 3 + st.M%17}}
	case "edge":
		return ResizeWindowEdge{ID: id, Edge: dir, Position: st.M % 90}
	case "snap":
		return SnapWindow{ID: id, Zone: Zone(1 + st.M%6)}
	case "max":
		return ToggleMaximize{ID: id}
	case "min":
		return MinimizeWindow{ID: id}
	case "unmin":
		return RestoreMinimized{}
	case "pin":
		return TogglePin{ID: id}
	case "tidy":
		return Tidy{}
	case "name":
		return RenameWindow{ID: id, Name: strconv.Itoa(st.M % 3)}
	case "topage":
		return MoveToPage{ID: id, Page: w.to(st.M)}
	}
	return nil
}

func (w sessWorld) to(m int) ToPage {
	switch m % 4 {
	case 0:
		return ToPage{New: true}
	case 1:
		return ToPage{Delta: 1}
	case 2:
		return ToPage{Delta: -1}
	default:
		return ToPage{Of: w.pick(m / 4)}
	}
}

func (w sessWorld) do(st sessStep) {
	s := w.s
	pane := w.server.NewPaneID()
	prev, _ := s.Focused()
	page := s.Page()
	var err error
	switch st.Kind {
	case "split":
		_, err = s.OpenWindow("sh", 0, []Direction{Right, Down}[st.M%2], pane)
	case "new":
		_, err = s.OpenAt("sh", pane, Rect{})
	case "newpage":
		_, err = s.OpenOn("sh", pane, ToPage{New: true})
	case "openon":
		_, err = s.OpenOn("sh", pane, w.to(st.M))
	case "back", "helper", "tiled":
		var win Window
		if win, err = s.OpenOn("sh", pane, []ToPage{{}, w.to(st.M)}[st.N%2]); err != nil {
			break
		}
		if st.Kind == "tiled" {
			s.TileWith(win.ID)
		}
		if st.Kind == "helper" {
			s.StartMinimized(win.ID, page)
		} else {
			s.Background(win.ID, prev.ID, page)
		}
	case "close":
		// A session ends with its last window.
		if id := w.pick(st.N); len(s.windows) > 1 {
			err = s.CloseWindow(id)
		}
	case "area":
		size := sessAreas[st.M%len(sessAreas)]
		s.SetArea(Rect{W: size.W, H: size.H})
	case "bell":
		if win, ok := s.Window(w.pick(st.N)); ok {
			s.MarkBell(win.Pane)
		}
	default:
		cmd := w.commandOf(st)
		if cmd == nil {
			panic("no such step: " + st.Kind)
		}
		_, err = s.Apply(cmd)
	}
	if err != nil {
		panic(fmt.Sprintf("%+v: %v", st, err))
	}
}

func playSess(steps []sessStep) sessWorld {
	w := newSessWorld()
	for _, st := range steps {
		w.do(st)
	}
	return w
}

// checkSess tries random steps for ones after which broken says what is wrong, and
// reports the fewest steps that still do. The last step is one of last, if there are any.
func checkSess(t *testing.T, runs, longest int, last []string, broken func([]sessStep) string) {
	t.Helper()
	why := func(steps []sessStep) (msg string) {
		defer func() {
			if p := recover(); p != nil {
				msg = fmt.Sprint("panic: ", p)
			}
		}()
		return broken(steps)
	}
	failed, all := 0, uint64(runs)
	for seed := range all {
		r := rand.New(rand.NewPCG(seed, 2))
		steps := make([]sessStep, r.IntN(longest+1))
		for i := range steps {
			steps[i] = sessStep{sessKinds[r.IntN(len(sessKinds))], r.IntN(1000), r.IntN(1000)}
		}
		if len(last) > 0 {
			steps = append(steps, sessStep{last[r.IntN(len(last))], r.IntN(1000), r.IntN(1000)})
		}
		if why(steps) == "" {
			continue
		}
		if failed++; failed > 3 {
			continue
		}
		for i := 0; i < len(steps); {
			if less := slices.Delete(slices.Clone(steps), i, i+1); (len(last) == 0 || i < len(steps)-1) && why(less) != "" {
				steps, i = less, 0
			} else {
				i++
			}
		}
		t.Errorf("seed %d: %+v: %s", seed, steps, why(steps))
	}
	if failed > 0 {
		t.Errorf("%d of %d failed", failed, all)
	}
}

// diffSnap says how two snapshots differ, or "".
func diffSnap(a, b Snapshot) string {
	if reflect.DeepEqual(a, b) {
		return ""
	}
	if a.Focused != b.Focused || a.Page != b.Page || a.Area != b.Area {
		return fmt.Sprintf("focus, page %d, %d, then %d, %d", a.Focused, a.Page, b.Focused, b.Page)
	}
	for i := range min(len(a.Windows), len(b.Windows)) {
		if !reflect.DeepEqual(a.Windows[i], b.Windows[i]) {
			short := func(w WindowView) string {
				return fmt.Sprintf("{window %d page %d frame %v restore %v max %v min %v pin %v bell %v name %q}", w.ID, w.Page, w.Frame, w.Restore, w.Maximized, w.Minimized, w.Pinned, w.Bell, w.Name)
			}
			return fmt.Sprintf("in place %d %s, then %s", i, short(a.Windows[i]), short(b.Windows[i]))
		}
	}
	return fmt.Sprintf("%d windows, then %d", len(a.Windows), len(b.Windows))
}

// onScreen is a snapshot of only the windows on screen, without their panes and bells.
func onScreen(s Snapshot) Snapshot {
	var shown []WindowView
	for _, w := range s.Windows {
		if s.Shows(w) {
			w.Pane, w.Bell = 0, false
			shown = append(shown, w)
		}
	}
	s.Session, s.Windows = 0, shown
	return s
}

func byID(s Snapshot) map[WindowID]WindowView {
	out := make(map[WindowID]WindowView, len(s.Windows))
	for _, w := range s.Windows {
		out[w.ID] = w
	}
	return out
}

// beforeLast has all steps but the last carried out, and that one.
func beforeLast(steps []sessStep) (sessWorld, sessStep) {
	last := len(steps) - 1
	return playSess(steps[:last]), steps[last]
}

func TestASessionIsAlwaysWhole(t *testing.T) {
	t.Parallel()
	checkSess(t, 2000, 30, nil, func(steps []sessStep) string {
		s := playSess(steps).s
		snap := s.Snapshot()
		var front WindowID
		for _, w := range snap.Windows {
			f := w.Frame
			if f != fit(f, snap.Area) {
				return fmt.Sprintf("window %d is at %v in %v", w.ID, f, snap.Area)
			}
			if w.Focused && (!snap.Shows(w) || w.Bell) {
				return fmt.Sprintf("window %d has focus, but shown is %v and bell %v", w.ID, snap.Shows(w), w.Bell)
			}
			if snap.Shows(w) && !s.floats(w.ID) {
				front = w.ID
			}
		}
		if !s.hasPage(snap.Page) {
			return fmt.Sprintf("page %d is on screen and has no window", snap.Page)
		}
		focused := byID(snap)[snap.Focused]
		if focused.ID == 0 && len(onScreen(snap).Windows) > 0 {
			return "a window is on screen and none has focus"
		}
		if focused.ID != 0 && !focused.Pinned && front != focused.ID {
			return fmt.Sprintf("window %d has focus, but %d is on top", focused.ID, front)
		}
		return ""
	})
}

func TestWhatSaysNothingChangedChangedNothing(t *testing.T) {
	t.Parallel()
	kinds := []string{"focus", "dir", "cycle", "page", "move", "resize", "place", "edge", "snap", "max", "min", "unmin", "pin", "tidy", "name", "topage"}
	checkSess(t, 4000, 12, kinds, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		cmd := w.commandOf(last)
		before := w.s.Snapshot()
		if c, ok := cmd.(ToggleMaximize); ok && byID(before)[c.ID].Maximized && byID(before)[c.ID].Restore == before.Area {
			return "" // TestFoundPuttingBackAWindowThatWasAsLargeSaysNothingChanged has this one.
		}
		changed, err := w.s.Apply(cmd)
		if err != nil {
			return err.Error()
		}
		if diff := diffSnap(before, w.s.Snapshot()); !changed && diff != "" {
			return fmt.Sprintf("%#v: %s", cmd, diff)
		}
		return ""
	})
}

func TestACommandLeavesOtherWindowsWhereTheyAre(t *testing.T) {
	t.Parallel()
	kinds := []string{"focus", "dir", "cycle", "page", "move", "resize", "place", "edge", "snap", "max", "min", "unmin", "pin", "name"}
	checkSess(t, 3000, 12, kinds, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		id := w.pick(last.N)
		before := byID(w.s.Snapshot())
		w.do(last)
		for _, now := range w.s.Snapshot().Windows {
			was := before[now.ID]
			if now.ID != id && (now.Frame != was.Frame || now.Restore != was.Restore || now.Pinned != was.Pinned || now.Name != was.Name || now.Page != was.Page) {
				return fmt.Sprintf("window %d, not %d, was %+v and is %+v", now.ID, id, was, now)
			}
		}
		return ""
	})
}

// inOtherAreas is where the windows would be in terminals of other sizes, by number.
func inOtherAreas(s *Session) []Rect {
	area := s.Area()
	var out []Rect
	for _, size := range sessAreas {
		s.SetArea(Rect{W: size.W, H: size.H})
		for _, id := range slices.Sorted(maps.Keys(s.windows)) {
			f, _ := s.frame(id)
			out = append(out, f)
		}
	}
	s.SetArea(area)
	return out
}

func TestClosingASplitPutsTheOthersBack(t *testing.T) {
	t.Parallel()
	checkSess(t, 3000, 12, []string{"split"}, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		cur, ok := w.s.Focused()
		before, elsewhere := w.s.Snapshot(), inOtherAreas(w.s)
		if !ok || cur.Pinned { // a pinned one keeps the size it has
			return ""
		}
		w.do(last)
		opened, _ := w.s.Focused()
		// The terminal can have another size by then.
		size := sessAreas[last.N%len(sessAreas)]
		w.s.SetArea(Rect{W: size.W, H: size.H})
		if err := w.s.CloseWindow(opened.ID); err != nil {
			return err.Error()
		}
		w.s.SetArea(before.Area)
		after := w.s.Snapshot()
		if after.Focused != cur.ID {
			return fmt.Sprintf("focus went from %d to %d", cur.ID, after.Focused)
		}
		for _, was := range before.Windows {
			if now := byID(after)[was.ID]; now.Frame != was.Frame {
				return fmt.Sprintf("window %d was at %v and is at %v", was.ID, was.Frame, now.Frame)
			}
		}
		if now := inOtherAreas(w.s); !slices.Equal(elsewhere, now) {
			return fmt.Sprintf("in terminals of other sizes the windows were at %v and are at %v", elsewhere, now)
		}
		return ""
	})
}

func TestWhatIsDoneAndUndoneLeavesNoTrace(t *testing.T) {
	t.Parallel()
	same := func(before, after Snapshot) string {
		if before.Focused != after.Focused || before.Page != after.Page {
			return diffSnap(before, after)
		}
		now := byID(after)
		for _, was := range before.Windows {
			if now[was.ID].Frame != was.Frame || now[was.ID].Minimized != was.Minimized || now[was.ID].Page != was.Page {
				return fmt.Sprintf("window %d was %+v and is %+v", was.ID, was, now[was.ID])
			}
		}
		return ""
	}
	for name, there := range map[string]func(*Session){
		"minimize": func(s *Session) {
			s.Minimize(0)
			s.RestoreMinimized()
		},
		"next page": func(s *Session) {
			s.CyclePage(1)
			s.CyclePage(-1)
		},
		"open": func(s *Session) {
			// On this page a window that lines up with it by chance would take its space.
			w, _ := s.OpenOn("sh", 9999, ToPage{New: true})
			_ = s.CloseWindow(w.ID)
		},
		"maximize": func(s *Session) {
			// One that was snapped goes back to where it was before that.
			if w, _ := s.Snapshot().FocusedWindow(); w.Restore.Empty() {
				s.ToggleMaximize(0)
				s.ToggleMaximize(0)
			}
		},
		"another terminal": func(s *Session) {
			area := s.Area()
			for h := 60; h > 0; h -= 7 {
				s.SetArea(Rect{W: 3 * h, H: h})
			}
			s.SetArea(area)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkSess(t, 1000, 14, nil, func(steps []sessStep) string {
				s := playSess(steps).s
				before := s.Snapshot()
				if _, ok := s.Focused(); !ok && name != "another terminal" {
					return ""
				}
				there(s)
				return same(before, s.Snapshot())
			})
		})
	}
}

func TestAWindowThatOpensHidesNoOther(t *testing.T) {
	t.Parallel()
	broken := func(steps []sessStep) string {
		w, last := beforeLast(steps)
		id := w.pick(last.N)
		was := w.s.windows[id].Page
		w.do(last)
		if last.Kind != "topage" {
			id = w.s.lastWindow
		} else if w.s.windows[id].Page == was {
			return ""
		}
		snap := w.s.Snapshot()
		me, others := byID(snap)[id], 0
		for _, o := range snap.Windows {
			if o.Page == me.Page {
				others++
			}
		}
		for _, o := range snap.Windows {
			// With many windows there is no room left to step to.
			if others < 6 && o.ID != id && o.Page == me.Page && o.Frame == me.Frame && me.Frame != snap.Area {
				return fmt.Sprintf("windows %d and %d are both at %v in %v", o.ID, id, me.Frame, snap.Area)
			}
		}
		return ""
	}
	checkSess(t, 3000, 10, []string{"new", "openon", "back"}, broken)
	checkSess(t, 5000, 10, []string{"topage"}, broken)
}

func TestASplitWithNoRoomHidesNoWindow(t *testing.T) {
	t.Parallel()
	checkSess(t, 5000, 12, []string{"split"}, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		before := w.s.Snapshot()
		cur, ok := w.s.Focused()
		if _, _, fits := split(byID(before)[cur.ID].Frame, []Direction{Right, Down}[last.M%2]); !ok || fits {
			return ""
		}
		w.do(last)
		after := w.s.Snapshot()
		opened, _ := after.FocusedWindow()
		for _, o := range before.Windows {
			switch now := byID(after)[o.ID]; {
			case now.Frame != o.Frame:
				return fmt.Sprintf("window %d went from %v to %v", o.ID, o.Frame, now.Frame)
			case !before.Shows(o):
			case opened.Frame.covers(o.Frame), w.s.floats(o.ID) && o.Frame.covers(opened.Frame):
				return fmt.Sprintf("window %d is at %v and the new one at %v in %v", o.ID, o.Frame, opened.Frame, after.Area)
			}
		}
		return ""
	})
}

func TestAWindowOpenedBehindChangesNothingOnScreen(t *testing.T) {
	t.Parallel()
	checkSess(t, 3000, 12, []string{"back", "helper"}, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		if _, ok := w.s.Focused(); !ok {
			return "" // then the new one has it
		}
		before := onScreen(w.s.Snapshot())
		w.do(last)
		id := w.s.lastWindow
		after := onScreen(w.s.Snapshot())
		after.Windows = slices.DeleteFunc(after.Windows, func(o WindowView) bool { return o.ID == id })
		if diff := diffSnap(before, after); diff != "" {
			return diff
		}
		// It is the last that focus falls back to.
		for w.s.windows[id].Page == w.s.page {
			f, _ := w.s.Focused()
			if f.ID == id && len(w.shownNow()) > 1 {
				return fmt.Sprintf("focus falls to %d with %v on screen", id, w.shownNow())
			}
			if !w.s.Minimize(0) {
				break
			}
		}
		return ""
	})
}

func TestTidyingFillsTheScreenAndIsDoneOnce(t *testing.T) {
	t.Parallel()
	checkSess(t, 2000, 14, nil, func(steps []sessStep) string {
		s := playSess(steps).s
		s.Tidy()
		snap := s.Snapshot()
		var got, want []Rect
		for _, w := range snap.Windows {
			if snap.Shows(w) && !w.Pinned {
				got = append(got, w.Frame)
			}
		}
		for _, r := range Tile(len(got), snap.Area) {
			want = append(want, fit(r, snap.Area))
		}
		byPlace := func(a, b Rect) int { return (a.Y-b.Y)*1000 + a.X - b.X }
		slices.SortFunc(got, byPlace)
		slices.SortFunc(want, byPlace)
		if !slices.Equal(got, want) {
			return fmt.Sprintf("windows at %v, want %v", got, want)
		}
		// Where all fit at the size of their tile. A window made larger than that is
		// moved once more.
		if slices.Equal(want, Tile(len(got), snap.Area)) && s.Tidy() {
			return "tidying again: " + diffSnap(snap, s.Snapshot())
		}
		return ""
	})
}

func TestWindowsThatShareABorderKeepSharingIt(t *testing.T) {
	t.Parallel()
	kinds := []string{"split", "snap", "tidy", "close", "focus", "dir", "max", "new"}
	checkSess(t, 20000, 6, []string{"split", "snap", "tidy", "close"}, func(steps []sessStep) string {
		for _, st := range steps {
			// Without a change of size in between, which
			// TestFoundASnappedWindowDoesNotMeetOneSnappedAtAnotherSize is about.
			if !slices.Contains(kinds, st.Kind) {
				return ""
			}
		}
		s := playSess(steps).s
		at := s.Snapshot()
		for _, size := range sessAreas[1:4] {
			s.SetArea(Rect{W: size.W, H: size.H})
			now := s.Snapshot()
			for i, a := range at.Windows {
				for j, b := range at.Windows {
					if a.Frame.Right()-1 == b.Frame.X && now.Windows[i].Frame.Right()-1 != now.Windows[j].Frame.X ||
						a.Frame.Bottom()-1 == b.Frame.Y && now.Windows[i].Frame.Bottom()-1 != now.Windows[j].Frame.Y {
						return fmt.Sprintf("%v and %v in %v are %v and %v in %v", a.Frame, b.Frame, at.Area, now.Windows[i].Frame, now.Windows[j].Frame, now.Area)
					}
				}
			}
		}
		return ""
	})
}

func TestASessionGoesOnOverAnUpgradeAsIfThereWasNone(t *testing.T) {
	t.Parallel()
	checkSess(t, 5000, 10, sessKinds, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		next := NewServer()
		if err := next.TakeOver(w.server.HandOver(w.server.Save()), "sh"); err != nil {
			return err.Error()
		}
		over := sessWorld{next, next.Sessions()[0]}
		if diff := diffSnap(w.s.Snapshot(), over.s.Snapshot()); diff != "" {
			return "at once: " + diff
		}
		if !slices.Equal(w.s.history, over.s.history) {
			return fmt.Sprintf("focus went %v and now %v", w.s.history, over.s.history)
		}
		for _, st := range []sessStep{last, {Kind: "unmin"}, {Kind: "unmin"}, {Kind: "new"}, {Kind: "close"}, {Kind: "close"}} {
			w.do(st)
			over.do(st)
			if diff := diffSnap(w.s.Snapshot(), over.s.Snapshot()); diff != "" {
				return fmt.Sprintf("after %+v: %s", st, diff)
			}
		}
		return ""
	})
}

func TestARestartedSessionGoesOnAsIfItHadNotStopped(t *testing.T) {
	t.Parallel()
	tried := 0
	checkSess(t, 5000, 10, sessKinds, func(steps []sessStep) string {
		w, last := beforeLast(steps)
		inOrder := slices.IsSortedFunc(w.s.minimized, func(a, b WindowID) int {
			return slices.Index(w.s.stack.order, a) - slices.Index(w.s.stack.order, b)
		})
		if !slices.Equal(w.s.history, w.s.stack.order) || !inOrder {
			// The TestFound of restarts have these.
			return ""
		}
		tried++
		saved := w.server.Save()
		server := NewServer()
		s, err := server.RestoreSession(saved[0], "sh")
		if err != nil {
			return err.Error()
		}
		again := sessWorld{server, s}
		if diff := diffSnap(onScreen(w.s.Snapshot()), onScreen(s.Snapshot())); diff != "" {
			return "at once: " + diff
		}
		// Numbers of windows closed last are given again, as RestoreSession says.
		s.lastWindow, s.lastPage = w.s.lastWindow, w.s.lastPage
		for _, st := range []sessStep{last, {Kind: "unmin"}, {Kind: "unmin"}} {
			w.do(st)
			again.do(st)
			if diff := diffSnap(onScreen(w.s.Snapshot()), onScreen(s.Snapshot())); diff != "" {
				return fmt.Sprintf("after %+v: %s", st, diff)
			}
		}
		return ""
	})
	if tried < 1000 {
		t.Errorf("only %d tried", tried)
	}
}
