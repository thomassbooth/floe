package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestServiceCreatesAndSwitchesSessions(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open() // session "1", pane 1

	c.apply(domain.CreateSession{Name: "work"})
	snap := c.layoutUntil(named("work"))
	if snap.Windows[0].Pane != 2 {
		t.Fatalf("new session should get a new pane, got %+v", snap.Windows)
	}
	if got := c.sessions; len(got.Sessions) != 2 || got.Current != snap.Session {
		t.Fatalf("session list = %+v", got)
	}

	c.apply(domain.SendKey{Key: domain.Key{Code: 'a', Text: "a"}})
	c.apply(domain.SwitchSession{ID: 1})
	c.layoutUntil(named("1"))
	c.apply(domain.SendKey{Key: domain.Key{Code: 'b', Text: "b"}})

	eventually(t, func() bool {
		h.host.mu.Lock()
		defer h.host.mu.Unlock()
		return len(h.host.keys[1]) == 1
	})
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	if h.host.keys[2][0].Code != 'a' || h.host.keys[1][0].Code != 'b' {
		t.Fatalf("keys went to the wrong sessions: %v", h.host.keys)
	}
}

func TestServiceAttachesByName(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(named("work"))

	c.apply(domain.AttachSession{Name: "1"})
	c.layoutUntil(named("1"))

	c.apply(domain.AttachSession{Name: "nope"})
	if failed := c.failure(); !errors.Is(failed.Err, domain.ErrUnknownSession) {
		t.Fatalf("got %v", failed.Err)
	}
	c.apply(domain.CreateSession{Name: "work"})
	if failed := c.failure(); !errors.Is(failed.Err, domain.ErrSessionExists) {
		t.Fatalf("got %v", failed.Err)
	}
}

func TestServiceAttachWithoutNamePicksMostRecentSession(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(named("work"))

	other := h.connect()
	other.apply(domain.AttachSession{})
	if snap := other.layout(); snap.Name != "work" {
		t.Fatalf("attached to %q, want work", snap.Name)
	}
}

func TestServiceRenamesSession(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.RenameSession{Name: "dev"})
	c.layoutUntil(named("dev"))
	if got := c.sessions.Sessions; len(got) != 1 || got[0].Name != "dev" {
		t.Fatalf("session list = %+v", got)
	}

	c.apply(domain.RenameSession{Name: " "})
	if failed := c.failure(); !errors.Is(failed.Err, domain.ErrInvalidName) {
		t.Fatalf("got %v", failed.Err)
	}
}

func TestServiceRenamesAnotherSession(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	first := c.sessions.Current
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(named("work"))

	if r := result(t, c.c.Request(domain.RenameSession{ID: first, Name: "dev"})); r.Err != nil {
		t.Fatal(r.Err)
	}
	r := result(t, c.c.Request(domain.ListSessions{}))
	var names []string
	for _, s := range r.Sessions {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"dev", "work"}) {
		t.Fatalf("sessions are %v, want dev and work", names)
	}
	if r := result(t, c.c.Request(domain.RenameSession{ID: 99, Name: "x"})); !errors.Is(r.Err, domain.ErrUnknownSession) {
		t.Fatalf("got %v, want %v", r.Err, domain.ErrUnknownSession)
	}
}

func TestServiceKillSessionMovesClientToMostRecent(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(named("work"))
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))

	c.apply(domain.KillSession{})
	c.layoutUntil(named("1"))
	if h.host.running(2) || h.host.running(3) {
		t.Fatal("the killed session's panes should be gone")
	}
	if got := c.sessions.Sessions; len(got) != 1 || got[0].Name != "1" {
		t.Fatalf("session list = %+v", got)
	}
}

func TestServiceKillsAnotherSessionByID(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(named("work"))

	c.apply(domain.KillSession{ID: 1})
	eventually(t, func() bool { return !h.host.running(1) })
	for len(c.sessions.Sessions) != 1 {
		c.next()
	}
	if c.sessions.Sessions[0].Name != "work" {
		t.Fatalf("session list = %+v", c.sessions)
	}
}

func TestServiceCyclesThroughSessions(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open() // session "1"
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(named("work"))

	c.apply(domain.CycleSession{Delta: 1})
	c.layoutUntil(named("1")) // past the end, back to the start
	c.apply(domain.CycleSession{Delta: -1})
	c.layoutUntil(named("work"))
}

func TestServiceDetachesClientsThatConnectWhileItStops(t *testing.T) {
	t.Parallel()
	host := newFakeHost()
	host.slowDirs = make(chan struct{})
	h := startWithStore(t, host, &fakeStore{})
	h.open()
	h.cancel()
	// Stopping waits for the last save, which waits for slowDirs.
	time.Sleep(50 * time.Millisecond)
	during := h.connect()
	close(host.slowDirs)
	h.stopped()
	after := h.connect()
	for name, c := range map[string]*testClient{"during": during, "after": after} {
		if d := c.detached(); !errors.Is(d.Err, errStopped) {
			t.Errorf("%s: detached with %v, want %v", name, d.Err, errStopped)
		}
	}
}
