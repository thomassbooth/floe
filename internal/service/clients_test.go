package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestServiceSizesSessionForMostRecentlyActiveClient(t *testing.T) {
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
	small.c.Close()
	small.detached()
	big.layoutUntil(func(s domain.Snapshot) bool { return s.Area.W == 120 })
	if got := h.host.size(1); got != (domain.Size{W: 118, H: 38}) {
		t.Fatalf("pane at %+v", got)
	}
}

func TestServiceClosingClientKeepsSessionsRunning(t *testing.T) {
	h := start(t, newFakeHost())
	c := h.open()
	c.c.Close()
	c.detached()

	again := h.connect()
	again.apply(domain.AttachSession{})
	if snap := again.layout(); len(snap.Windows) != 1 || snap.Windows[0].Pane != 1 {
		t.Fatalf("the session should still be there, got %+v", snap)
	}
}

func TestOutputIsToldOnlyToClientsWithThatScreen(t *testing.T) {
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
	h := start(t, newFakeHost())
	c := h.open()
	script := h.connect() // not attached to any session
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

	layouts := 0
	listed := map[int]bool{}
	for {
		switch ev := slow.next().(type) {
		case domain.SessionsChanged:
			listed[ev.Sessions[0].Windows] = true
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
			for n := 2; n <= opened+1; n++ {
				if !listed[n] {
					t.Fatalf("the session list with %d windows was dropped; lists seen: %v", n, listed)
				}
			}
			return
		case domain.CommandFailed, domain.Detached:
			t.Fatalf("unexpected %#v", ev)
		}
	}
}
