package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// farServer is the server of workbox as far as trips go: what it shows this
// client, and what is on its way there and back. Its rules are those of
// showWindow and attach in the service.
type farServer struct {
	windows  map[domain.SessionID][]domain.WindowID
	focus    map[domain.SessionID]domain.WindowID
	attached domain.SessionID

	asked   []domain.Command
	layouts []domain.Snapshot
	replies []tripAnswerMsg
	fetched []readyMsg
}

func (s *farServer) layout(id domain.SessionID) domain.Snapshot {
	out := session([]string{"", "work", "second"}[id], "claude")
	w := out.Windows[0]
	out.Session, out.Focused, out.Windows = id, s.focus[id], nil
	for _, win := range s.windows[id] {
		w.ID, w.Pane, w.Focused = win, domain.PaneID(win), win == s.focus[id]
		out.Windows = append(out.Windows, w)
	}
	return out
}

// publish takes the place of a layout of the same session that was not read yet.
func (s *farServer) publish(id domain.SessionID) {
	if s.attached != id {
		return
	}
	s.layouts = slices.DeleteFunc(s.layouts, func(l domain.Snapshot) bool { return l.Session == id })
	s.layouts = append(s.layouts, s.layout(id))
}

// serve does what this client asked first.
func (s *farServer) serve() error {
	cmd := s.asked[0]
	s.asked = s.asked[1:]
	switch c := cmd.(type) {
	case domain.SwitchSession:
		s.attached = c.ID
		s.publish(c.ID)
	case domain.ShowWindow:
		if !slices.Contains(s.windows[c.Session], c.Window) {
			return errors.New("unknown window")
		}
		changed := s.focus[c.Session] != c.Window || s.attached != c.Session
		s.focus[c.Session], s.attached = c.Window, c.Session
		if changed {
			s.publish(c.Session)
		}
	}
	return nil
}

// others has someone else at workbox do something in the second session.
func (s *farServer) others(does string) {
	switch does {
	case "focus":
		s.focus[2] = 4
	case "close":
		s.windows[2], s.focus[2] = []domain.WindowID{4}, 4
	}
	s.publish(2)
}

type tripWorld struct {
	f     *fleet
	b     *fakeBackend
	far   *farServer
	trips []*trip
	// left are the steps that people can still take.
	left []string
	log  []string
}

func newTripWorld(t *testing.T, left []string) *tripWorld {
	f, b := threeMachines(t, 120, 30)
	return &tripWorld{f: f, b: b, left: slices.Clone(left), far: &farServer{
		windows: map[domain.SessionID][]domain.WindowID{1: {1}, 2: {3, 4}},
		focus:   map[domain.SessionID]domain.WindowID{1: 1, 2: 4},
	}}
}

// steps are those that can come next. News from one server and answers to
// requests overtake each other, and so do screens.
func (w *tripWorld) steps() []string {
	out := slices.Clone(w.left)
	slices.Sort(out)
	out = slices.Compact(out)
	for what, n := range map[string]int{"serve": len(w.far.asked), "layout": len(w.far.layouts), "answer": len(w.far.replies), "screens": len(w.far.fetched)} {
		if n > 0 {
			out = append(out, what)
		}
	}
	slices.Sort(out)
	return out
}

// visit has the user look at the first session there and come back.
func (w *tripWorld) visit() {
	left := w.left
	w.left = nil
	for _, s := range []string{"go to work:1", "serve", "layout", "screens", "answer", "click here"} {
		w.step(s)
	}
	w.log, w.left = nil, left
}

func (w *tripWorld) quiet() bool {
	return len(w.far.asked)+len(w.far.layouts)+len(w.far.replies)+len(w.far.fetched) == 0
}

func (w *tripWorld) view() *view { return w.f.m.views["workbox"] }

// update notes the screens that the client begins to fetch.
func (w *tripWorld) update(isReady bool, does func()) {
	v := w.view()
	before := v.fetching
	does()
	if v.fetching && (!before || isReady) {
		w.far.fetched = append(w.far.fetched, readyMsg{link: w.b, of: *v.incoming})
	}
}

func (w *tripWorld) step(name string) {
	w.log = append(w.log, name)
	if i := slices.Index(w.left, name); i >= 0 {
		w.left = slices.Delete(w.left, i, i+1)
	}
	goes := func(session domain.SessionID, window domain.WindowID) {
		w.b.applied = nil
		w.update(false, func() { w.f.m.endTrip(); w.f.m.goTo(w.view(), session, window, name) })
		for _, c := range w.b.applied {
			switch c.(type) {
			case domain.ShowWindow, domain.SwitchSession:
				w.far.asked = append(w.far.asked, c)
				w.trips = append(w.trips, w.f.m.trip)
			}
		}
	}
	switch name {
	case "go to second:3":
		goes(2, 3)
	case "go to second:4":
		goes(2, 4)
	case "go to second":
		goes(2, 0)
	case "go to work:1":
		goes(1, 1)
	case "click here":
		w.update(false, func() { w.f.m.endTrip(); w.f.m.show(w.f.m.home()) })
	case "other focus":
		w.far.others("focus")
	case "other close":
		w.far.others("close")
	case "serve":
		err := w.far.serve()
		if w.trips[0] != nil { // or the machine was on the screen, and nobody waits
			w.far.replies = append(w.far.replies, tripAnswerMsg{trip: w.trips[0], result: domain.Result{Err: err}})
		}
		w.trips = w.trips[1:]
	case "layout":
		s := w.far.layouts[0]
		w.far.layouts = w.far.layouts[1:]
		w.update(false, func() { w.f.from(w.b, domain.LayoutChanged{Snapshot: s}) })
	case "answer":
		m := w.far.replies[0]
		w.far.replies = w.far.replies[1:]
		w.update(false, func() { w.f.send(m) })
	case "screens":
		m := w.far.fetched[0]
		w.far.fetched = w.far.fetched[1:]
		w.update(true, func() { w.f.send(m) })
	}
	w.f.waiting = nil
}

// wrong says what the user would see that is not so, now that nothing is on
// its way any more.
func (w *tripWorld) wrong() string {
	v := w.view()
	switch {
	case w.f.m.trip != nil && slices.Contains(w.log, "other close"):
		return "the trip never ends, after its window closed"
	case w.f.m.trip != nil && slices.Contains(w.log, "other focus"):
		return "the trip never ends, after someone else moved the focus"
	case w.f.m.trip != nil:
		return "the trip never ends, with nobody else there"
	case w.far.attached != 0 && v.link == v.backend && (v.layout.Session != w.far.attached || v.layout.Focused != w.far.focus[w.far.attached]):
		return "the client has an old layout"
	}
	return ""
}

// surveyTrips plays every order of the steps and returns the first and shortest
// history of each kind of failure, with how many there were.
func surveyTrips(t *testing.T, visited bool, left []string, most int) (count map[string]int, first map[string][]string, played int) {
	count, first = map[string]int{}, map[string][]string{}
	for queue := [][]string{nil}; len(queue) > 0; {
		path := queue[0]
		queue = queue[1:]
		w := newTripWorld(t, left)
		if visited {
			w.visit()
		}
		for _, s := range path {
			w.step(s)
		}
		played++
		if w.quiet() {
			if kind := w.wrong(); kind != "" {
				if count[kind]++; count[kind] == 1 {
					first[kind] = path
				}
				continue
			}
		}
		if len(path) == most {
			continue
		}
		for _, s := range w.steps() {
			queue = append(queue, append(slices.Clone(path), s))
		}
	}
	return count, first, played
}

// Those in which a trip can hang are in found_trip_test.go.
func TestTripsEndInAnyOrder(t *testing.T) {
	t.Parallel()
	for _, visited := range []bool{false, true} {
		for _, left := range [][]string{
			{"go to second:3"},
			{"go to second:3", "click here"},
			{"go to second:3", "go to work:1"},
			{"go to second:3", "go to second"},
			{"go to second", "other focus", "click here"},
		} {
			count, first, played := surveyTrips(t, visited, left, 14)
			if played < 10 {
				t.Errorf("%q: only %d histories", left, played)
			}
			for kind, n := range count {
				t.Errorf("been there %v, %q: %s in %d of %d histories, such as %s", visited, left, kind, n, played, strings.Join(first[kind], ", "))
			}
		}
	}
}
