package service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// fakeHost records what the service asks of it. Kill reports the pane as
// exited, like a real process ending.
type fakeHost struct {
	mu       sync.Mutex
	sizes    map[domain.PaneID]domain.Size
	keys     map[domain.PaneID][]domain.Key
	pastes   map[domain.PaneID][]string
	spawnErr error
	exited   chan domain.PaneExit
	changed  chan struct{}
	dirty    []domain.PaneID

	mice      map[domain.PaneID][]domain.MouseEvent
	spawnDirs map[domain.PaneID]string
	programs  map[domain.PaneID]domain.Program
	// slowDirs, when set, holds up WorkingDir until it is closed.
	slowDirs chan struct{}
	// busy holds the panes whose shells have a program in front of them.
	busy    map[domain.PaneID]bool
	notices *queue.Unbounded[domain.PaneNotice]
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		sizes:   map[domain.PaneID]domain.Size{},
		keys:    map[domain.PaneID][]domain.Key{},
		pastes:  map[domain.PaneID][]string{},
		exited:  make(chan domain.PaneExit, 16),
		changed: make(chan struct{}, 1),

		mice:      map[domain.PaneID][]domain.MouseEvent{},
		spawnDirs: map[domain.PaneID]string{},
		programs:  map[domain.PaneID]domain.Program{},
		busy:      map[domain.PaneID]bool{},
		notices:   queue.New[domain.PaneNotice](),
	}
}

// Spawn records the pane and the directory it starts in, worked out as
// the real host does. A pane that cannot start exits with the reason.
func (h *fakeHost) Spawn(id domain.PaneID, size domain.Size, dir string, like domain.PaneID, prog domain.Program) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.spawnErr != nil {
		h.exited <- domain.PaneExit{Pane: id, Err: h.spawnErr}
		return
	}
	if dir == "" && like != 0 {
		dir = fmt.Sprintf("/dir/of/%d", like)
	}
	h.sizes[id] = size
	h.spawnDirs[id] = dir
	h.programs[id] = prog
}

// WorkingDir is slow on a real host, so the actor must never call it: here
// it waits for the test to end.
func (h *fakeHost) WorkingDir(id domain.PaneID) (string, bool) {
	if h.slowDirs != nil {
		<-h.slowDirs
	}
	return fmt.Sprintf("/dir/of/%d", id), true
}

func (h *fakeHost) Notices() <-chan struct{}         { return h.notices.Ready() }
func (h *fakeHost) TakeNotices() []domain.PaneNotice { return h.notices.Drain() }
func (h *fakeHost) notify(n domain.PaneNotice)       { h.notices.Push(n) }

// retitle pretends a pane's title changed.
func (h *fakeHost) retitle(id domain.PaneID, title string) {
	h.notify(domain.PaneNotice{Pane: id, Kind: domain.NoticeTitle, Text: title})
}

func (h *fakeHost) Resize(id domain.PaneID, size domain.Size) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.sizes[id]; ok {
		h.sizes[id] = size
	}
}

func (h *fakeHost) SendKey(id domain.PaneID, key domain.Key) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.keys[id] = append(h.keys[id], key)
}

func (h *fakeHost) SendMouse(id domain.PaneID, ev domain.MouseEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mice[id] = append(h.mice[id], ev)
}

func (h *fakeHost) Paste(id domain.PaneID, text string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pastes[id] = append(h.pastes[id], text)
}

func (h *fakeHost) Kill(id domain.PaneID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.sizes[id]; ok {
		delete(h.sizes, id)
		h.exited <- domain.PaneExit{Pane: id}
	}
}

// AtPrompt says a pane is at its prompt unless it runs a program or was
// marked busy.
func (h *fakeHost) AtPrompt(id domain.PaneID) (bool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.sizes[id]; !ok {
		return false, false
	}
	return h.programs[id].IsShell() && !h.busy[id], true
}

func (h *fakeHost) Grid(domain.PaneID, int) (domain.Grid, bool)  { return domain.Grid{}, false }
func (h *fakeHost) State(domain.PaneID) (domain.PaneState, bool) { return domain.PaneState{}, false }
func (h *fakeHost) Exited() <-chan domain.PaneExit               { return h.exited }
func (h *fakeHost) Changed() <-chan struct{}                     { return h.changed }

func (h *fakeHost) TakeChanged() []domain.PaneID {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.dirty
	h.dirty = nil
	return out
}

// output pretends a pane printed something.
func (h *fakeHost) output(id domain.PaneID) {
	h.mu.Lock()
	h.dirty = append(h.dirty, id)
	h.mu.Unlock()
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

func (h *fakeHost) running(id domain.PaneID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.sizes[id]
	return ok
}

func (h *fakeHost) size(id domain.PaneID) domain.Size {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sizes[id]
}

type harness struct {
	t      *testing.T
	host   *fakeHost
	clock  *clock
	svc    *Service
	cancel context.CancelFunc
	errc   chan error
}

// clock is a time source tests move by hand. Waits made with After end
// once advance moves the clock past them.
type clock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

type waiter struct {
	at time.Time
	ch chan time.Time
}

func (c *clock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waiters = append(c.waiters, waiter{at: c.now.Add(d), ch: ch})
	return ch
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	waiting := c.waiters[:0]
	for _, w := range c.waiters {
		if w.at.After(c.now) {
			waiting = append(waiting, w)
			continue
		}
		w.ch <- c.now
	}
	c.waiters = waiting
}

func start(t *testing.T, host *fakeHost) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	clk := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	h := &harness{t: t, host: host, clock: clk, cancel: cancel, errc: make(chan error, 1)}
	h.svc = New(host, Options{Title: "sh", Now: clk.Now, After: clk.After})
	go func() { h.errc <- h.svc.Run(ctx) }()
	return h
}

// stopped waits for Run to return and gives its error.
func (h *harness) stopped() error {
	h.t.Helper()
	select {
	case err := <-h.errc:
		return err
	case <-time.After(2 * time.Second):
		h.t.Fatal("service did not stop")
	}
	return nil
}

// testClient wraps a Client with helpers that wait for events.
type testClient struct {
	t *testing.T
	c *Client
	// sessions is the latest session list the client was sent.
	sessions domain.SessionsChanged
}

func (h *harness) connect() *testClient {
	return &testClient{t: h.t, c: h.svc.Connect()}
}

// open connects a client with an 80x24 screen to the most recent session,
// creating one if needed, and waits for a window to show.
func (h *harness) open() *testClient {
	h.t.Helper()
	c := h.connect()
	c.apply(domain.SetArea{Size: domain.Size{W: 80, H: 24}})
	c.apply(domain.AttachSession{})
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) > 0 })
	return c
}

func (c *testClient) apply(cmd domain.Command) { c.c.Apply(cmd) }

// next waits for the client's next event.
func (c *testClient) next() domain.Event {
	c.t.Helper()
	select {
	case ev, ok := <-c.c.Events():
		if !ok {
			c.t.Fatal("events closed")
		}
		if sc, ok := ev.(domain.SessionsChanged); ok {
			c.sessions = sc
		}
		return ev
	case <-time.After(2 * time.Second):
		c.t.Fatal("timed out waiting for an event")
	}
	return nil
}

// layout waits for the next layout, failing on errors along the way.
func (c *testClient) layout() domain.Snapshot {
	c.t.Helper()
	for {
		switch ev := c.next().(type) {
		case domain.LayoutChanged:
			return ev.Snapshot
		case domain.CommandFailed, domain.Detached:
			c.t.Fatalf("expected a layout, got %#v", ev)
		}
	}
}

// layoutUntil waits for a layout matching ok. Commands applied together may
// be handled in one batch or several, so intermediate layouts are skipped.
func (c *testClient) layoutUntil(ok func(domain.Snapshot) bool) domain.Snapshot {
	c.t.Helper()
	for {
		if snap := c.layout(); ok(snap) {
			return snap
		}
	}
}

// failure waits for the next CommandFailed.
func (c *testClient) failure() domain.CommandFailed {
	c.t.Helper()
	for {
		switch ev := c.next().(type) {
		case domain.CommandFailed:
			return ev
		case domain.Detached:
			c.t.Fatalf("expected a failure, got %#v", ev)
		}
	}
}

// detached waits for Detached and checks that no events follow it.
func (c *testClient) detached() domain.Detached {
	c.t.Helper()
	for {
		if ev, ok := c.next().(domain.Detached); ok {
			if _, open := <-c.c.Events(); open {
				c.t.Fatal("events should be closed after Detached")
			}
			return ev
		}
	}
}

func windows(n int) func(domain.Snapshot) bool {
	return func(s domain.Snapshot) bool { return len(s.Windows) == n }
}

func named(name string) func(domain.Snapshot) bool {
	return func(s domain.Snapshot) bool { return s.Name == name && len(s.Windows) > 0 }
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// result waits for the result of a command sent with Request.
func result(t *testing.T, reply <-chan domain.Result) domain.Result {
	t.Helper()
	select {
	case r := <-reply:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a result")
	}
	return domain.Result{}
}
