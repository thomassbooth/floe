package domain

import (
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/heard"
)

// WindowID identifies a window. Zero means no window.
type WindowID int

// PaneID identifies the content shown inside a window, such as a shell.
type PaneID int

// Window is a frame on screen showing one pane.
type Window struct {
	ID    WindowID
	Pane  PaneID
	Title string
	// Page is the one page of the session that the window is on.
	Page PageID
	// Busy is set while the program keeps printing. Bell is set when it
	// rang the bell while another window had focus; focusing clears it.
	Busy, Bell bool
	// Pinned keeps the window above unpinned ones, focused or not.
	Pinned bool
	// Name, when set, is shown instead of Title, which still tracks the
	// program.
	Name string
	// NameFrom and TitleFrom are the sandboxes that gave those, or may have. The user sees both
	// as they are, and all others get them as WindowInfo.Label.
	NameFrom, TitleFrom heard.Sandbox
	Agent               Agent
	// Leader is the pane of the agent that the one in this window works for, or
	// 0. It is only ever assigned, and that pane may have closed since.
	Leader PaneID
	// Sandbox is the sandbox that the window is in, if any.
	Sandbox Sandbox
}

// Session is a named set of overlapping windows and their focus. Methods
// take window zero to mean the focused one. The focused window is on top of
// all but pinned ones. Minimized windows keep their frame but are skipped by
// drawing, focus, tidying and splitting, and so are those on another page than
// the current one. A session holds no processes.
type Session struct {
	id      SessionID
	name    string
	area    Rect
	windows map[WindowID]*Window
	panes   map[PaneID]WindowID
	stack   *Stack
	spots   map[WindowID]Spot
	// restore holds the free spot of maximized and snapped windows.
	restore map[WindowID]Spot
	// history lists windows from least to most recently focused.
	history []WindowID
	// minimized lists minimized windows, the most recently minimized last.
	minimized []WindowID
	// page is the current one, which has a window unless the session has none.
	page PageID
	// jobPages has the page of each job that opened windows here, for as long as that
	// page is there.
	jobPages map[JobID]PageID

	lastPage   PageID
	lastWindow WindowID
	ending     bool
	// sandboxing is the server's setting, or the session's own without a server.
	sandboxing *Sandboxing
}

// NewSession returns an empty session; normally use Server.CreateSession.
func NewSession(id SessionID, name string) *Session {
	return &Session{
		id:      id,
		name:    name,
		windows: make(map[WindowID]*Window),
		panes:   make(map[PaneID]WindowID),
		stack:   NewStack(),
		spots:   make(map[WindowID]Spot),
		restore: make(map[WindowID]Spot),

		jobPages: make(map[JobID]PageID),

		page:     1,
		lastPage: 1,

		sandboxing: new(Sandboxing),
	}
}

// ID returns the session's ID.
func (s *Session) ID() SessionID { return s.id }

// Name returns the session's name.
func (s *Session) Name() string { return s.name }

// Area returns the screen area windows are placed in.
func (s *Session) Area() Rect { return s.area }

// SetArea sets the screen area windows are placed in, scaling them with it.
// Back at an earlier area, windows not moved since are back where they were.
func (s *Session) SetArea(r Rect) { s.area = r }

// Len returns the number of windows.
func (s *Session) Len() int { return len(s.windows) }

// Started reports whether the session has had a window. A new session gets
// its first once it has an area to put it in.
func (s *Session) Started() bool { return s.lastWindow > 0 }

// End marks the session as closing, so it takes no new windows while the
// old ones exit.
func (s *Session) End() { s.ending = true }

// Ending reports whether the session is closing.
func (s *Session) Ending() bool { return s.ending }

// OpenWindow adds and focuses a window showing pane, taking the dir half of
// window from, or offset from it if too small to split, or the whole area. It
// goes on the page that from is on.
func (s *Session) OpenWindow(title string, from WindowID, dir Direction, pane PaneID) (Window, error) {
	if err := s.canOpen(pane); err != nil {
		return Window{}, err
	}
	cur, ok, err := s.Target(from)
	if err != nil {
		return Window{}, fmt.Errorf("open window: split %w", err)
	}
	if !ok {
		return s.add(title, pane, s.page, s.area), nil
	}
	was := s.spots[cur.ID]
	f := was.in(s.area)
	keep, open, ok := split(f, dir)
	if !ok {
		shown, _ := s.frame(cur.ID)
		return s.add(title, pane, cur.Page, s.offset(shown, cur.Page)), nil
	}
	s.put(cur.ID, keep, was)
	delete(s.restore, cur.ID)
	return s.add(title, pane, cur.Page, open, was), nil
}

// OpenAt adds and focuses a window on the current page showing pane at frame, kept on
// screen; empty means half the area, centered. It steps down and right past windows
// at exactly that spot so none hides another, nor will once restored.
func (s *Session) OpenAt(title string, pane PaneID, frame Rect) (Window, error) {
	if err := s.canOpen(pane); err != nil {
		return Window{}, err
	}
	return s.openAt(title, pane, s.page, frame), nil
}

func (s *Session) openAt(title string, pane PaneID, page PageID, frame Rect) Window {
	if frame.Empty() {
		frame = s.centered()
	}
	return s.add(title, pane, page, s.stepPast(fit(frame, s.area), page))
}

// centered is half the area in each direction.
func (s *Session) centered() Rect {
	w, h := s.area.W/2, s.area.H/2
	return Rect{X: s.area.X + (s.area.W-w)/2, Y: s.area.Y + (s.area.H-h)/2, W: w, H: h}
}

// stepPast steps frame down and right past the windows of a page that are at
// exactly that spot.
func (s *Session) stepPast(frame Rect, page PageID) Rect {
	for range s.stack.Len() {
		if !s.occupied(frame, page) {
			break
		}
		frame = fit(Rect{X: frame.X + 2, Y: frame.Y + 1, W: frame.W, H: frame.H}, s.area)
	}
	return frame
}

// offset returns a place for a window that opens beside one at frame, a little down and
// right of it or else up and left, where it hides no window of the page and none hides it.
// At the right and bottom of the screen it is smaller rather than pushed back.
func (s *Session) offset(frame Rect, page PageID) Rect {
	step := func(n int) Rect {
		x, y := frame.X+2*n, frame.Y+n
		return fit(Rect{X: x, Y: y, W: min(frame.W, s.area.Right()-x), H: min(frame.H, s.area.Bottom()-y)}, s.area)
	}
	for _, way := range []int{1, -1} {
		for n := range max(s.area.W, s.area.H) {
			at := step(way * (n + 1))
			// Windows that line up with it, now or in a terminal of another size, would
			// take its space when it closes.
			if heirs, _ := s.heirs(spotAt(at, s.area), page, Size{}); heirs == nil && !s.hides(at, page) {
				return at
			}
		}
	}
	return step(1) // every place hides one, as in a very small terminal
}

// hides reports whether a new window at frame would cover all of another one of the
// page, or a pinned one all of it.
func (s *Session) hides(frame Rect, page PageID) bool {
	for id, w := range s.windows {
		if w.Page != page {
			continue
		}
		if f, _ := s.frame(id); frame.covers(f) || s.floats(id) && f.covers(frame) {
			return true
		}
	}
	return false
}

func (s *Session) canOpen(pane PaneID) error {
	if s.ending {
		return ErrSessionEnding
	}
	if _, taken := s.panes[pane]; taken {
		return fmt.Errorf("open window: pane %d is already shown", pane)
	}
	return nil
}

// add keeps frame as it is, even if it is too small to show in this area, so that a
// split has the same edges on both sides.
func (s *Session) add(title string, pane PaneID, page PageID, frame Rect, from ...Spot) Window {
	s.lastWindow++
	w := &Window{ID: s.lastWindow, Pane: pane, Title: title, Page: page}
	s.windows[w.ID] = w
	s.panes[w.Pane] = w.ID
	s.stack.Add(w.ID)
	s.put(w.ID, frame, from...)
	s.touch(w.ID)
	s.page = page
	s.lastPage = max(s.lastPage, page)
	return *w
}

// put gives a window a frame and reports whether it changed. from is as for
// spotAt.
func (s *Session) put(id WindowID, frame Rect, from ...Spot) bool {
	old, had := s.spots[id]
	s.spots[id] = spotAt(frame, s.area, from...)
	return !had || old.in(s.area) != frame
}

func (s *Session) occupied(frame Rect, page PageID) bool {
	for id, w := range s.windows {
		if f, _ := s.frame(id); w.Page == page && f == frame {
			return true
		}
	}
	return false
}

// CloseWindow removes a window. Neighbors lining up with it exactly take its
// space, undoing the split, whatever other windows are there. Focus returns to the
// previous window. If it was the last of the current page, that is one on another page.
func (s *Session) CloseWindow(id WindowID) error {
	w, ok := s.windows[id]
	if !ok {
		return fmt.Errorf("close window %d: %w", id, ErrUnknownWindow)
	}
	gone := s.spots[id]
	s.stack.Remove(id)
	delete(s.spots, id)
	delete(s.windows, id)
	delete(s.panes, w.Pane)
	delete(s.restore, id)
	s.history = slices.DeleteFunc(s.history, func(h WindowID) bool { return h == id })
	if s.isMinimized(id) {
		// It gave up no space on screen.
		s.minimized = slices.DeleteFunc(s.minimized, func(m WindowID) bool { return m == id })
	} else {
		s.absorb(gone, w.Page)
	}
	s.settle()
	return nil
}

// absorb gives gone's space to its heirs.
func (s *Session) absorb(gone Spot, page PageID) {
	ids, side := s.heirs(gone, page, s.area.Size())
	for _, id := range ids {
		s.spots[id] = s.spots[id].grow(gone, side)
		delete(s.restore, id)
	}
}

// heirs returns the windows of a page that exactly tile one of the sides of gone, and
// that side, preferring the one with the most recently focused window. They line up in an
// area of size, or with the zero Size in one of any size.
func (s *Session) heirs(gone Spot, page PageID, size Size) (best []WindowID, at Direction) {
	var bestRank int
	for _, side := range []Direction{Left, Right, Up, Down} {
		group, rank := s.coveringSide(gone, side, page, size)
		if group != nil && (best == nil || rank < bestRank) {
			best, bestRank, at = group, rank, side
		}
	}
	return best, at
}

// coveringSide returns the windows of a page touching side of gone whose spans tile
// that side exactly. Others that touch it, such as one that floats over the split, do
// not count. If several sets tile it, it is the one with the window used last, whose
// recency is the rank. Without any, ids is nil.
func (s *Session) coveringSide(gone Spot, side Direction, page PageID, size Size) (ids []WindowID, rank int) {
	along := func(p Spot) (start, end Edge) { return p.Top, p.Bottom }
	across, length := size.W, size.H
	if side.Axis() == AxisY {
		along = func(p Spot) (start, end Edge) { return p.Left, p.Right }
		across, length = size.H, size.W
	}
	type span struct {
		id         WindowID
		start, end Edge
		// ids are the best windows found to tile the side from start on, if any.
		ids  []WindowID
		rank int
	}
	var spans []span
	for _, id := range s.visible(page) {
		if s.windows[id].Pinned {
			continue // it was placed by hand, so it keeps its size
		}
		p := s.spots[id]
		var touches bool
		switch side {
		case Left:
			touches = meets(p.Right, gone.Left, across)
		case Right:
			touches = meets(gone.Right, p.Left, across)
		case Up:
			touches = meets(p.Bottom, gone.Top, across)
		case Down:
			touches = meets(gone.Bottom, p.Top, across)
		}
		if touches {
			start, end := along(p)
			spans = append(spans, span{id: id, start: start, end: end})
		}
	}
	slices.SortStableFunc(spans, func(a, b span) int { return a.start.compare(b.start) })
	lo, hi := along(gone)
	var best span
	for i := len(spans) - 1; i >= 0; i-- {
		sp := &spans[i]
		if linesUp(sp.end, hi, length) {
			sp.ids, sp.rank = []WindowID{sp.id}, s.recency(sp.id)
		}
		// Each next one starts at the border the one before it ends at, or after it.
		for _, next := range spans[i+1:] {
			rank := min(s.recency(sp.id), next.rank)
			if next.ids != nil && meets(sp.end, next.start, length) && (sp.ids == nil || rank < sp.rank) {
				sp.ids, sp.rank = append([]WindowID{sp.id}, next.ids...), rank
			}
		}
		if linesUp(sp.start, lo, length) && sp.ids != nil && (best.ids == nil || sp.rank < best.rank) {
			best = *sp
		}
	}
	return best.ids, best.rank
}

// Window returns a window by ID.
func (s *Session) Window(id WindowID) (Window, bool) {
	w, ok := s.windows[id]
	if !ok {
		return Window{}, false
	}
	return *w, true
}

// WindowForPane returns the window showing a pane.
func (s *Session) WindowForPane(p PaneID) (Window, bool) {
	id, ok := s.panes[p]
	if !ok {
		return Window{}, false
	}
	return *s.windows[id], true
}

// Snapshot returns the session's state for drawing.
func (s *Session) Snapshot() Snapshot {
	focus, _ := s.focused()
	placements := s.placements(s.page)
	snap := Snapshot{
		Session: s.id,
		Name:    s.name,
		Area:    s.area,
		Focused: focus,
		Page:    s.page,
		Windows: make([]WindowView, 0, len(s.windows)),
	}
	// Windows that are not drawn come first, behind every one that is.
	hidden := make([]Placement, 0, len(s.windows)-len(placements))
	for _, id := range s.stack.IDs() {
		if s.isMinimized(id) || s.windows[id].Page != s.page {
			f, _ := s.frame(id)
			hidden = append(hidden, Placement{Window: id, Frame: f})
		}
	}
	for _, p := range slices.Concat(hidden, placements) {
		w := s.windows[p.Window]
		var free Rect
		restore, held := s.restore[w.ID]
		if held {
			free = fit(restore.in(s.area), s.area)
		}
		snap.Windows = append(snap.Windows, WindowView{
			ID:        w.ID,
			Pane:      w.Pane,
			Title:     w.Title,
			Name:      w.Name,
			Page:      w.Page,
			Busy:      w.Busy,
			Bell:      w.Bell,
			Frame:     p.Frame,
			Content:   p.Frame.Inset(FrameInset),
			Focused:   w.ID == focus,
			Maximized: s.maximized(w.ID),
			Minimized: s.isMinimized(w.ID),
			Pinned:    w.Pinned,
			Restore:   free,
			Agent:     w.Agent,
			Sandbox:   s.mark(w),
		})
	}
	return snap
}

// placements returns the windows a page shows, fitted to the area, back to front.
func (s *Session) placements(page PageID) []Placement {
	ids := s.visible(page)
	out := make([]Placement, len(ids))
	for i, id := range ids {
		f, _ := s.frame(id)
		out[i] = Placement{Window: id, Frame: f}
	}
	return out
}

// frame returns where a window is shown: its spot, fitted to the area in case
// that is too small.
func (s *Session) frame(id WindowID) (Rect, bool) {
	p, ok := s.spots[id]
	if !ok {
		return Rect{}, false
	}
	return fit(p.in(s.area), s.area), true
}

// pick is Target for methods that report only whether they changed anything.
func (s *Session) pick(id WindowID) (WindowID, bool) {
	w, ok, _ := s.Target(id)
	return w.ID, ok
}

// Target returns window id, or the focused one when id is zero. An unknown id
// is an error; zero with no window shown gives ok false and no error.
func (s *Session) Target(id WindowID) (w Window, ok bool, err error) {
	if id == 0 {
		w, ok = s.Focused()
		return w, ok, nil
	}
	if w, ok = s.Window(id); !ok {
		return Window{}, false, fmt.Errorf("window %d: %w", id, ErrUnknownWindow)
	}
	return w, true, nil
}

// focused returns the most recently focused window that the current page shows.
func (s *Session) focused() (WindowID, bool) { return s.focusedOn(s.page) }

func (s *Session) focusedOn(page PageID) (WindowID, bool) {
	for i := len(s.history) - 1; i >= 0; i-- {
		if id := s.history[i]; s.windows[id].Page == page && !s.isMinimized(id) {
			return id, true
		}
	}
	return 0, false
}

// visible returns the windows of a page that are not minimized, back to front,
// floating ones last.
func (s *Session) visible(page PageID) []WindowID {
	var below, above []WindowID
	for _, id := range s.stack.IDs() {
		switch {
		case s.windows[id].Page != page || s.isMinimized(id):
		case s.floats(id):
			above = append(above, id)
		default:
			below = append(below, id)
		}
	}
	return slices.Concat(below, above)
}

// floats reports whether a window stays above unpinned ones. A pinned window
// filling the screen does not, or it would hide all the others.
func (s *Session) floats(id WindowID) bool {
	f, _ := s.frame(id)
	return s.windows[id].Pinned && f != s.area
}

func (s *Session) maximized(id WindowID) bool {
	_, held := s.restore[id]
	f, _ := s.frame(id)
	return held && f == s.area
}

func (s *Session) isMinimized(id WindowID) bool {
	return slices.Contains(s.minimized, id)
}

func (s *Session) touch(id WindowID) {
	s.history = slices.DeleteFunc(s.history, func(h WindowID) bool { return h == id })
	s.history = append(s.history, id)
}

// recency ranks windows for tie-breaking: 0 is the most recently focused.
func (s *Session) recency(id WindowID) int {
	if i := slices.Index(s.history, id); i >= 0 {
		return len(s.history) - 1 - i
	}
	return len(s.history)
}
