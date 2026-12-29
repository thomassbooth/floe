package service

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestServiceSizesSessionForMostRecentlyActiveClient(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	small := h.open() // 80x24
	if got := h.host.size(1); got != (domain.Size{W: 78, H: 22}) {
		t.Fatalf("pane at %+v", got)
	}

	big := h.connect()
	big.apply(domain.SetArea{Size: domain.Size{W: 120, H: 40}})
	big.apply(domain.AttachSession{})
	big.layoutUntil(func(s domain.Snapshot) bool { return s.Area.W == 120 })
	if got := h.host.size(1); got != (domain.Size{W: 118, H: 38}) {
		t.Fatalf("the newest client's size should win, got %+v", got)
	}

	// Typing in the small client makes it the most recently active.
	small.apply(domain.SendKey{Key: domain.Key{Code: 'a', Text: "a"}})
	small.layoutUntil(func(s domain.Snapshot) bool { return s.Area.W == 80 })
	if got := h.host.size(1); got != (domain.Size{W: 78, H: 22}) {
		t.Fatalf("pane at %+v", got)
	}

	// When it leaves, the big client's size takes over again.
	small.close()
	big.layoutUntil(func(s domain.Snapshot) bool { return s.Area.W == 120 })
	if got := h.host.size(1); got != (domain.Size{W: 118, H: 38}) {
		t.Fatalf("pane at %+v", got)
	}
}

func TestServiceClosingClientKeepsSessionsRunning(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.close()

	again := h.connect()
	again.apply(domain.AttachSession{})
	if snap := again.layout(); len(snap.Windows) != 1 || snap.Windows[0].Pane != 1 {
		t.Fatalf("the session should still be there, got %+v", snap)
	}
}

func TestOutputIsToldOnlyToClientsWithThatScreen(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	a, b := h.open(), h.open() // both view pane 1
	a.look(1)
	h.host.output(1)
	a.told(1)
	select {
	case <-b.c.Changed():
		t.Fatal("a client that never fetched the screen should not be told")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestAFloodOfOutputIsToldOnceUntilTheClientLooksAgain(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	script := h.connect() // not attached to any session
	// The service may take output before a client that is yet to be connected, which
	// then is not told. Programs ask it for the window first, so they always are.
	result(t, script.c.Request(domain.Watch{}))
	script.look(1)
	h.host.output(1)
	script.told(1)
	for range 100 {
		c.look(1)
		h.host.output(1)
		c.told(1) // so the service has dealt with it
	}
	select {
	case <-script.c.Changed():
		t.Fatal("told again of a screen it knows is out of date")
	default:
	}

	script.look(1)
	h.host.output(1)
	script.told(1)
}

func TestAResizedOrClosedWindowsScreenIsOutOfDate(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.look(1)
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.told(1)
	c.layoutUntil(windows(2))

	c.look(2)
	c.apply(domain.CloseWindow{ID: 2})
	c.told(2)
}

func TestServiceTellsEveryClientAboutNewSessions(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	a := h.open()
	b := h.open()

	a.apply(domain.CreateSession{Name: "work"})
	a.layoutUntil(named("work"))
	for len(b.sessions.Sessions) != 2 {
		b.next()
	}
	if b.sessions.Current == a.sessions.Current {
		t.Fatal("b should still be on session 1")
	}
}

func TestServiceGivesASlowClientTheNewestLayoutWithoutTheBacklog(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	slow := h.open()
	fast := h.connect()
	fast.apply(domain.SetArea{Size: domain.Size{W: 80, H: 24}})
	fast.apply(domain.AttachSession{})
	fast.layoutUntil(windows(1))

	// The slow client reads nothing while the fast one opens windows one
	// publish at a time, so the slow one's events pile up.
	const opened = 20
	for n := 2; n <= opened+1; n++ {
		fast.apply(domain.NewWindow{Frame: domain.Rect{X: 20, Y: 6, W: 40, H: 12}})
		fast.layoutUntil(windows(n))
	}

	layouts, lists, listed := 0, 0, 0
	for {
		switch ev := slow.next().(type) {
		case domain.SessionsChanged:
			lists++
			listed = ev.Sessions[0].Windows
		case domain.LayoutChanged:
			layouts++
			if len(ev.Snapshot.Windows) != opened+1 {
				continue
			}
			// The pump may already hold one older layout when the
			// burst starts; everything after it collapses into one.
			if layouts > 2 {
				t.Fatalf("the slow client got %d layouts, want the newest without the backlog", layouts)
			}
			// The list goes ahead of the layout it is drawn next to.
			if listed != opened+1 || lists > 2 {
				t.Fatalf("the slow client got %d session lists, the last with %d windows, want the newest ahead of its layout", lists, listed)
			}
			return
		case domain.CommandFailed, domain.Detached:
			t.Fatalf("unexpected %#v", ev)
		}
	}
}

// pumps counts the goroutines that hand clients their events.
func pumps() int {
	buf := make([]byte, 1<<20)
	for {
		if n := runtime.Stack(buf, true); n < len(buf) {
			return strings.Count(string(buf[:n]), "service.(*Client).pump")
		}
		buf = make([]byte, 2*len(buf))
	}
}

// A script hangs up as soon as it has its answer, with events it never read.
func TestAClientThatLeavesEventsUnreadIsGoneOnceClosed(t *testing.T) {
	h := start(t, newFakeHost())
	before := pumps()
	for range 20 {
		c := h.connect()
		if r := <-c.c.Request(domain.CreateSession{Detached: true}); r.Err != nil {
			t.Fatal(r.Err)
		}
		c.c.Close()
	}
	deadline := time.Now().Add(2 * time.Second)
	for pumps() > before {
		if time.Now().After(deadline) {
			t.Fatalf("%d clients still wait to hand over events no one will read", pumps()-before)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestOnlyAClientThatWatchesHearsOfSessionsAndAgents(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	script := h.ask()
	watcher := h.connect()
	watcher.next() // the sessions there are
	watcher.next() // and the agents

	if r := <-script.c.Request(domain.CreateSession{Name: "work", Detached: true}); r.Err != nil {
		t.Fatal(r.Err)
	}
	for {
		if sc, ok := watcher.next().(domain.SessionsChanged); ok && len(sc.Sessions) == 1 {
			break
		}
	}
	select {
	case ev := <-script.c.Events():
		t.Fatalf("a client that never asked to watch was sent %#v", ev)
	default:
	}
}

// What it starts with is as of when it asked, so a client that looked first
// and watches after misses nothing in between.
func TestWatchingBeginsWithTheSessionsAndAgentsThereAre(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.ask()
	if r := <-c.c.Request(domain.CreateSession{Name: "work", Detached: true}); r.Err != nil {
		t.Fatal(r.Err)
	}
	c.apply(domain.Watch{})
	sessions, ok := c.next().(domain.SessionsChanged)
	if !ok || len(sessions.Sessions) != 1 || sessions.Sessions[0].Name != "work" {
		t.Fatalf("first event = %#v, want the session there is", sessions)
	}
	if ev, ok := c.next().(domain.AgentsChanged); !ok {
		t.Fatalf("second event = %#v, want the agents there are", ev)
	}

	// Asking twice changes nothing.
	c.apply(domain.Watch{})
	c.apply(domain.CreateSession{Name: "play", Detached: true})
	if sc, ok := c.next().(domain.SessionsChanged); !ok || len(sc.Sessions) != 2 {
		t.Fatalf("next event = %#v, want both sessions, once", sc)
	}
}

// A terminal that stops reading for a while, as one does behind a closed lid,
// must not have every list it missed kept for it: each says all there is.
func TestAClientThatFallsBehindIsSentOnlyTheNewestLists(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	behind := h.connect()
	script := h.ask()
	const sessions = 50
	for i := range sessions {
		if r := <-script.c.Request(domain.CreateSession{Name: fmt.Sprint("s", i), Detached: true}); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	lists := 0
	for {
		sc, ok := behind.next().(domain.SessionsChanged)
		if !ok {
			continue
		}
		lists++
		if len(sc.Sessions) == sessions {
			break
		}
	}
	// One may be in hand already when the next comes, and so cannot be replaced.
	if lists > 3 {
		t.Fatalf("it was sent %d session lists, each already out of date but the last", lists)
	}
}
