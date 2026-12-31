package ui

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// farServer is the server of workbox as far as trips go: what it shows this
// client, and what is on its way there and back. Its rules are those of
// showWindow, attach, applyTo and removeSession in the service.
type farServer struct {
	windows  map[domain.SessionID][]domain.WindowID
	focus    map[domain.SessionID]domain.WindowID
	attached domain.SessionID
	// typed has the windows that keys went to.
	typed []domain.WindowID

	asked   []farRequest
	news    []domain.Event
	replies []tea.Msg
	fetched []readyMsg
}

// farRequest is a command with what the client hears of its result, if anything.
type farRequest struct {
	cmd   domain.Command
	reply func(error) tea.Msg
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

// tell takes the place of what was not read yet, as in the queues of the client.
func (s *farServer) tell(ev domain.Event) {
	key, _ := domain.Supersedes(ev)
	s.news = slices.DeleteFunc(s.news, func(old domain.Event) bool { k, _ := domain.Supersedes(old); return k == key })
	s.news = append(s.news, ev)
}

func (s *farServer) publish(id domain.SessionID) {
	if s.attached == id {
		s.tell(domain.LayoutChanged{Snapshot: s.layout(id)})
	}
}

// serve does what this client asked first.
func (s *farServer) serve() {
	r := s.asked[0]
	s.asked = s.asked[1:]
	if msg := r.reply(s.run(r.cmd)); msg != nil {
		s.replies = append(s.replies, msg)
	}
}

func (s *farServer) run(cmd domain.Command) error {
	switch c := cmd.(type) {
	case domain.SwitchSession:
		if s.windows[c.ID] == nil {
			return domain.ErrUnknownSession
		}
		s.attached = c.ID
		s.publish(c.ID)
	case domain.AttachSession:
		id := domain.SessionID(slices.Index([]string{"", "work", "second"}, c.Name))
		if s.windows[id] == nil {
			return domain.ErrUnknownSession
		}
		s.attached = id
		s.publish(id)
	case domain.ShowWindow:
		if !slices.Contains(s.windows[c.Session], c.Window) {
			return domain.ErrUnknownWindow
		}
		changed := s.focus[c.Session] != c.Window || s.attached != c.Session
		s.focus[c.Session], s.attached = c.Window, c.Session
		if changed {
			s.publish(c.Session)
		}
	case domain.SendKey:
		switch {
		case c.Session != 0 && c.Session != s.attached:
			return domain.ErrOtherSession
		case c.Window == 0:
			s.typed = append(s.typed, s.focus[s.attached])
		case !slices.Contains(s.windows[s.attached], c.Window):
			return domain.ErrUnknownWindow
		default:
			s.typed = append(s.typed, c.Window)
		}
	}
	return nil
}

// others has someone else at workbox do something in the second session.
func (s *farServer) others(does string) {
	if s.windows[2] == nil {
		return
	}
	switch does {
	case "focus":
		s.focus[2] = 4
	case "close":
		s.windows[2], s.focus[2] = []domain.WindowID{4}, 4
	case "end":
		delete(s.windows, 2)
		s.tell(sessionsNamed("work"))
		if s.attached == 2 {
			s.attached = 1
			s.publish(1)
		}
	}
	s.publish(2)
}

type tripWorld struct {
	f   *fleet
	b   *fakeBackend
	far *farServer
	// left are the steps that people can still take.
	left []string
	log  []string
	// going is set from a click on window 3 until the user does something else, and
	// held is how many keys they typed on the way since they first went there.
	going bool
	held  int
	// meant has the windows that they typed for.
	meant []domain.WindowID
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
	if w.f.m.trip == nil {
		out = slices.DeleteFunc(out, func(s string) bool { return s == "type" })
	}
	slices.Sort(out)
	out = slices.Compact(out)
	for what, n := range map[string]int{"serve": len(w.far.asked), "news": len(w.far.news), "answer": len(w.far.replies), "screens": len(w.far.fetched)} {
		if n > 0 {
			out = append(out, what)
		}
	}
	slices.Sort(out)
	return out
}

func (w *tripWorld) play(names ...string) *tripWorld {
	for _, s := range names {
		w.step(s)
	}
	return w
}

// visit has the user look at the first session there and come back.
func (w *tripWorld) visit() *tripWorld {
	left := w.left
	w.left = nil
	w.play("go to work:1", "serve", "news", "screens", "answer", "click here")
	w.log, w.left = nil, left
	return w
}

func (w *tripWorld) quiet() bool {
	return len(w.far.asked)+len(w.far.news)+len(w.far.replies)+len(w.far.fetched) == 0
}

func (w *tripWorld) view() *view { return w.f.m.views["workbox"] }

// update notes the screens that the client begins to fetch, and what it asks.
func (w *tripWorld) update(isReady bool, does func()) {
	v := w.view()
	before, on := v.fetching, w.f.m.trip
	w.b.applied, w.b.replies = nil, nil
	does()
	if v.fetching && (!before || isReady) {
		w.far.fetched = append(w.far.fetched, readyMsg{link: w.b, of: *v.incoming})
	}
	for _, c := range w.b.applied {
		_, typed := c.(domain.SendKey)
		switch c.(type) {
		case domain.ShowWindow, domain.SwitchSession, domain.AttachSession, domain.SendKey:
		default:
			continue
		}
		begun, ended := w.f.m.trip, on
		w.far.asked = append(w.far.asked, farRequest{c, func(err error) tea.Msg {
			switch {
			case begun != nil:
				return tripAnswerMsg{trip: begun, result: domain.Result{Err: err}}
			case err == nil || ended == nil: // or the machine was on the screen, and nobody waits
				return nil
			}
			return deliveredMsg{trip: ended, err: err, typed: typed}
		}})
	}
}

func (w *tripWorld) step(name string) {
	w.log = append(w.log, name)
	if i := slices.Index(w.left, name); i >= 0 {
		w.left = slices.Delete(w.left, i, i+1)
	}
	goes := func(session domain.SessionID, window domain.WindowID) {
		if again := w.going && window == 3; !again || w.f.m.trip == nil {
			w.held = 0
		}
		w.going = window == 3
		w.update(false, func() { w.f.m.left = w.f.m.trip; w.f.m.endTrip(); w.f.m.goTo(w.view(), session, window, name) })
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
	case "go to workbox":
		w.going = false
		w.update(false, func() { w.f.m.endTrip(); w.f.m.goToMachine(w.view()) })
	case "click here":
		w.going = false
		w.update(false, func() { w.f.m.endTrip(); w.f.m.show(w.f.m.home()) })
	case "type":
		w.held++
		w.meant = append(w.meant, w.f.m.trip.window)
		w.update(false, func() { w.f.typed("y") })
	case "other focus":
		w.far.others("focus")
	case "other close":
		w.far.others("close")
	case "other end":
		w.far.others("end")
	case "serve":
		w.far.serve()
	case "news":
		ev := w.far.news[0]
		w.far.news = w.far.news[1:]
		w.update(false, func() { w.f.from(w.b, ev) })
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
	there := slices.Contains(w.far.windows[2], 3)
	reached := min(len(w.far.typed), w.held)
	switch {
	case w.f.m.trip != nil:
		return "the trip never ends"
	case w.far.attached != 0 && v.link == v.backend && (v.layout.Session != w.far.attached || v.layout.Focused != w.far.focus[w.far.attached]):
		return "the client has an old layout"
	case slices.ContainsFunc(w.far.typed, func(id domain.WindowID) bool { return !slices.Contains(w.meant, id) }):
		return "what was typed went to another window"
	case !w.going:
		return ""
	case !there && !strings.Contains(w.f.m.notice, " is gone") && (w.f.m.view != v || reached < w.held):
		return "floe does not say that the window is gone"
	case there && w.f.m.view != v:
		return "it did not arrive"
	case there && reached < w.held:
		return "what was typed is lost"
	case reached < w.held && !strings.HasSuffix(w.f.m.notice, typedDropped):
		return "floe does not say that what was typed was dropped"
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
		w.play(path...)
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

func TestTripsEndInAnyOrder(t *testing.T) {
	t.Parallel()
	const never, before = 1, 2 // whether the user has looked at the machine before
	type steps struct {
		visited int
		left    []string
	}
	all := []steps{
		{never | before, []string{"go to second:3"}},
		{never | before, []string{"go to second:3", "click here"}},
		{never | before, []string{"go to second:3", "go to work:1"}},
		{never | before, []string{"go to second:3", "go to second"}},
		{never | before, []string{"go to second", "other focus", "click here"}},
		{never | before, []string{"go to second:3", "other end"}},
		{never, []string{"go to second:3", "type", "other focus"}},
		{never, []string{"go to second:3", "type", "other close"}},
		{never, []string{"go to second:3", "type", "go to second:3"}},
		{before, []string{"go to second:3", "click here", "other focus"}},
		{before, []string{"go to second:3", "go to workbox", "other focus"}},
	}
	if os.Getenv("FLOE_LONG") != "" {
		all = append(all,
			steps{never | before, []string{"go to second:3", "type", "other end"}},
			steps{never | before, []string{"go to second:3", "go to second:3", "other focus"}},
			steps{never, []string{"go to second:3", "type", "go to second:3", "other close"}},
			steps{before, []string{"go to second:3", "click here", "go to second:3", "other focus"}},
		)
	}
	for _, tc := range all {
		for _, visited := range []int{never, before} {
			if tc.visited&visited == 0 {
				continue
			}
			t.Run(fmt.Sprintf("been there %v, %s", visited == before, strings.Join(tc.left, ", ")), func(t *testing.T) {
				t.Parallel()
				count, first, played := surveyTrips(t, visited == before, tc.left, 14)
				if played < 10 {
					t.Errorf("only %d histories", played)
				}
				for _, kind := range slices.Sorted(maps.Keys(count)) {
					t.Errorf("%s in %d of %d histories, such as %s", kind, count[kind], played, strings.Join(first[kind], ", "))
				}
			})
		}
	}
}
