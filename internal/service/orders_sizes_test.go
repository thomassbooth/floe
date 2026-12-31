package service

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// stepped is a service whose actor the test plays, one event at a time.
type stepped struct {
	*Service
	host  *fakeHost
	clock *clock
}

func newStepped() *stepped {
	host := newFakeHost()
	clk := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	return &stepped{host: host, clock: clk, Service: New(host, Options{Title: "sh", Now: clk.Now, After: clk.After, Roll: func() float64 { return 0 }})}
}

// turn does what Run does around one event.
func (s *stepped) turn(event func()) {
	event()
	s.followAgents()
	s.mindTasks()
	s.publish()
}

// settle takes in all that the programs did.
func (s *stepped) settle() {
	for {
		select {
		case exit := <-s.host.exited:
			s.turn(func() { s.paneExited(exit) })
		case <-s.host.notices.Ready():
			s.turn(func() { s.notices(s.host.TakeNotices()) })
		case <-s.host.changed:
			s.turn(s.paneOutput)
		default:
			return
		}
	}
}

func (s *stepped) does(client domain.ClientID, cmd domain.Command) <-chan domain.Result {
	reply := make(chan domain.Result, 1)
	s.turn(func() { s.handle(request{kind: requestCommand, client: client, cmd: cmd, reply: reply}) })
	s.settle()
	return reply
}

// joins connects a client that keeps what it is sent instead of passing it on.
func (s *stepped) joins(id domain.ClientID) {
	c := &Client{id: id, svc: s.Service, queue: queue.NewCoalescing(domain.Supersedes), held: map[domain.PaneID]bool{}, changed: make(chan struct{}, 1), stopSearch: func() {}}
	s.turn(func() { s.handle(request{kind: requestConnect, client: id, handle: c}) })
	s.does(id, domain.Watch{})
}

// sizesWorld is two terminals of different sizes, both of which can show either
// of two sessions.
type sizesWorld struct {
	*stepped
	// seen has the last layout that each terminal was sent of each session.
	seen map[domain.ClientID]map[domain.SessionID]domain.Snapshot
}

var terminalSizes = map[domain.ClientID]domain.Size{1: {W: 120, H: 40}, 2: {W: 80, H: 24}}

func newSizesWorld() *sizesWorld {
	w := &sizesWorld{stepped: newStepped(), seen: map[domain.ClientID]map[domain.SessionID]domain.Snapshot{}}
	for id := domain.ClientID(1); id <= 2; id++ {
		w.joins(id)
		w.seen[id] = map[domain.SessionID]domain.Snapshot{}
		w.does(id, domain.SetArea{Size: terminalSizes[id]})
		w.does(id, domain.CreateSession{Name: fmt.Sprint("s", id)})
	}
	return w
}

var sizeSteps = map[string]func(w *sizesWorld, c domain.ClientID){
	"shows s1": func(w *sizesWorld, c domain.ClientID) { w.does(c, domain.SwitchSession{ID: 1}) },
	"shows s2": func(w *sizesWorld, c domain.ClientID) { w.does(c, domain.SwitchSession{ID: 2}) },
	"types":    func(w *sizesWorld, c domain.ClientID) { w.does(c, domain.SendKey{Key: domain.Key{Text: "a"}}) },
	"is resized": func(w *sizesWorld, c domain.ClientID) {
		size := terminalSizes[c]
		w.does(c, domain.SetArea{Size: domain.Size{W: size.W - 10, H: size.H}})
	},
	"goes to the back": func(w *sizesWorld, c domain.ClientID) { w.does(c, domain.TerminalFocus{}) },
	"splits":           func(w *sizesWorld, c domain.ClientID) { w.does(c, domain.SplitWindow{Dir: domain.Right}) },
	"ends its session": func(w *sizesWorld, c domain.ClientID) { w.does(c, domain.KillSession{}) },
	"falls silent": func(w *sizesWorld, c domain.ClientID) {
		w.turn(func() { w.handle(request{kind: requestSilence, client: c, silent: true}) })
	},
	"leaves": func(w *sizesWorld, c domain.ClientID) {
		w.turn(func() { w.handle(request{kind: requestDisconnect, client: c}) })
	},
}

// wrong says what is not so between two events, or "".
func (w *sizesWorld) wrong() string {
	for _, sess := range w.server.Sessions() {
		size, ok := w.server.AreaFor(sess.ID())
		if !ok {
			continue
		}
		if got := sess.Area().Size(); got != size {
			return fmt.Sprintf("the session is not in the size of the terminal used last: %v, not %v", got, size)
		}
		for _, win := range sess.Snapshot().Windows {
			if got := w.host.size(win.Pane); got != win.Content.Size() {
				return fmt.Sprintf("a program has another size than its window: %v, not %v", got, win.Content.Size())
			}
		}
	}
	for id, h := range w.clients.handles {
		for ev, ok := h.queue.Pop(); ok; ev, ok = h.queue.Pop() {
			if l, ok := ev.(domain.LayoutChanged); ok {
				w.seen[id][l.Snapshot.Session] = l.Snapshot
			}
		}
		sess, ok := w.clients.session(id)
		if ok && !reflect.DeepEqual(w.seen[id][sess.ID()], sess.Snapshot()) {
			return "a terminal was not sent the layout there is"
		}
	}
	return ""
}

func TestASessionHasTheSizeOfTheTerminalUsedLastInAnyOrder(t *testing.T) {
	t.Parallel()
	most := 3
	if os.Getenv("FLOE_ORDERS") != "" {
		most = 4
	}
	type step struct {
		c    domain.ClientID
		what string
	}
	var steps []step
	for _, what := range slices.Sorted(maps.Keys(sizeSteps)) {
		steps = append(steps, step{1, what}, step{2, what})
	}
	played := 0
	for paths := [][]step{nil}; len(paths) > 0; paths = paths[1:] {
		path := paths[0]
		w := newSizesWorld()
		for _, s := range path {
			sizeSteps[s.what](w, s.c)
		}
		played++
		if wrong := w.wrong(); wrong != "" {
			t.Fatalf("after %v: %s", path, wrong)
		}
		if len(path) == most || w.lifecycle.done() {
			continue
		}
		for _, s := range steps {
			paths = append(paths, append(slices.Clone(path), s))
		}
	}
	t.Logf("%d orders", played)
}
