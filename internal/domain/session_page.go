package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// PageID numbers a page of a session, from one and never again in that session, as
// windows are. Users know a page by its windows, and only scripts see this. A page is
// there for as long as a window is on it, and pages are in the order of their
// numbers.
type PageID int

// ToPage names a page by one of its fields. All zero, it is the page that a window
// would be on without it.
type ToPage struct {
	// New is a page of its own.
	New bool
	// Of is the page that this window is on.
	Of WindowID
	// Delta is the page so many along, wrapping around.
	Delta int
}

var errWhichPage = errors.New("name one page: a new one, that of a window, or one so many along")

// Page returns the page on screen.
func (s *Session) Page() PageID { return s.page }

func (s *Session) pages() []PageID {
	var out []PageID
	for _, w := range s.windows {
		out = append(out, w.Page)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *Session) hasPage(page PageID) bool { return slices.Contains(s.pages(), page) }

// find returns the page that to names, seen from one page. A new one has no window
// yet.
func (s *Session) find(to ToPage, from PageID) (PageID, error) {
	switch to {
	case ToPage{}:
		return from, nil
	case ToPage{New: true}:
		if len(s.windows) == 0 {
			return s.page, nil
		}
		return s.lastPage + 1, nil
	case ToPage{Of: to.Of}:
		w, ok := s.windows[to.Of]
		if !ok {
			return 0, fmt.Errorf("page of window %d: %w", to.Of, ErrUnknownWindow)
		}
		return w.Page, nil
	case ToPage{Delta: to.Delta}:
		return s.pageAlong(from, to.Delta), nil
	}
	return 0, errWhichPage
}

func (s *Session) pageAlong(from PageID, delta int) PageID {
	pages := s.pages()
	i, n := slices.Index(pages, from), len(pages)
	if i < 0 {
		return from
	}
	return pages[((i+delta)%n+n)%n]
}

// CyclePage shows the page delta along, wrapping around, and focuses the window
// that had focus there last. A page whose windows are all minimized shows none.
func (s *Session) CyclePage(delta int) bool {
	next := s.pageAlong(s.page, delta)
	if next == s.page {
		return false
	}
	s.page = next
	if id, ok := s.focused(); ok {
		s.Focus(id)
	}
	return true
}

// OpenOn adds and focuses a window showing pane on a page: over the whole area if
// it is the first there, or else as OpenAt does without a frame.
func (s *Session) OpenOn(title string, pane PaneID, to ToPage) (Window, error) {
	if err := s.canOpen(pane); err != nil {
		return Window{}, err
	}
	page, err := s.find(to, s.page)
	if err != nil {
		return Window{}, fmt.Errorf("open window: %w", err)
	}
	var frame Rect
	if !s.hasPage(page) {
		frame = s.area
	}
	return s.openAt(title, pane, page, frame), nil
}

// MoveToPage moves a window to another page and reports whether it changed. Its
// neighbors take its space, as when it closes, and it is on the other page as it was
// here: still minimized, maximized or pinned, and at its place. If that would hide a
// window there, it steps past that one, or with no room to is centered. The page on screen stays, unless that was its last
// window. The window has focus once its new page is shown, if it had it here.
func (s *Session) MoveToPage(id WindowID, to ToPage) (bool, error) {
	named, ok, err := s.Target(id)
	if !ok {
		return false, err
	}
	w := s.windows[named.ID]
	page, err := s.find(to, w.Page)
	if err != nil {
		return false, fmt.Errorf("move window %d: %w", w.ID, err)
	}
	if page == w.Page || to.New && s.alone(w) {
		return false, nil
	}
	was, left := s.spots[w.ID], w.Page
	frame, _ := s.frame(w.ID)
	// Before the window is on the page, or it would step past itself.
	free := s.stepPast(frame, page)
	if free != s.area && s.occupied(free, page) {
		free = s.stepPast(fit(s.centered(), s.area), page)
	}
	if free != frame {
		delete(s.restore, w.ID)
		s.put(w.ID, free, was)
	}
	w.Page = page
	s.lastPage = max(s.lastPage, page)
	if !s.isMinimized(w.ID) {
		s.absorb(was, left)
	}
	s.settle()
	return true, nil
}

// PageOfJob is where the next window of a job opens: on the page that the job has here,
// or a new one.
func (s *Session) PageOfJob(job JobID) ToPage {
	if page, ok := s.jobPages[job]; ok {
		for id, w := range s.windows {
			if w.Page == page {
				return ToPage{Of: id}
			}
		}
	}
	return ToPage{New: true}
}

// SetJobPage has the next windows of a job open on a page, for as long as that is there.
func (s *Session) SetJobPage(job JobID, page PageID) {
	if s.hasPage(page) {
		s.jobPages[job] = page
	}
}

// ForgetJobPages has a job that begins start without a page. Its number can be that of
// one dropped before a restart.
func (s *Server) ForgetJobPages(job JobID) {
	for _, sess := range s.sessions {
		delete(sess.jobPages, job)
	}
}

// alone reports whether a window is the only one of its page.
func (s *Session) alone(w *Window) bool {
	for _, o := range s.windows {
		if o != w && o.Page == w.Page {
			return false
		}
	}
	return true
}

// settle has a page with windows on screen once the current one has lost its last,
// and what has focus on top. Focus goes back to the window that had it before, so
// that is the page of the latest one still shown.
func (s *Session) settle() {
	pages := s.pages()
	maps.DeleteFunc(s.jobPages, func(_ JobID, page PageID) bool { return !slices.Contains(pages, page) })
	if len(s.windows) > 0 && !s.hasPage(s.page) {
		latest := s.history[len(s.history)-1]
		for _, id := range slices.Backward(s.history) {
			if !s.isMinimized(id) {
				latest = id
				break
			}
		}
		s.page = s.windows[latest].Page
	}
	s.focusFell()
}

// focusFell has the window with focus on top, without the bell that it may have rung
// before focus fell to it. It counts as used last, or it would lose focus on a page
// where another window had it since.
func (s *Session) focusFell() {
	if cur, ok := s.focused(); ok {
		s.touch(cur)
		s.stack.Raise(cur)
		s.windows[cur].Bell = false
	}
}
