package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

const (
	taskGrace        = domain.TaskGrace
	interruptedGrace = domain.InterruptedGrace
)

// fakeHost records what the service asks of it. Kill reports the pane as
// exited, like a real process ending.
type fakeHost struct {
	// boxed is told of each pane whose program starts in a sandbox that it does not join.
	boxed    func(domain.PaneID)
	mu       sync.Mutex
	sizes    map[domain.PaneID]domain.Size
	keys     map[domain.PaneID][]domain.Key
	pastes   map[domain.PaneID][]string
	spawnErr error
	// broken is a program that cannot start.
	broken  string
	exited  chan domain.PaneExit
	changed chan struct{}
	dirty   []domain.PaneID

	mice      map[domain.PaneID][]domain.MouseEvent
	spawnDirs map[domain.PaneID]string
	// waiting are the panes that show why they are in no sandbox.
	waiting  map[domain.PaneID]bool
	programs map[domain.PaneID]domain.Program
	// slowDirs, when set, holds up WorkingDir until it is closed.
	slowDirs chan struct{}
	// dirless is set once the shells are gone, and nobody can say where they were.
	dirless bool
	// busy holds the panes whose shells have a program in front of them.
	busy map[domain.PaneID]bool
	// unknown holds the panes AtPrompt cannot tell about.
	unknown map[domain.PaneID]bool
	// behind holds the panes whose shells are not done with a line typed before.
	behind map[domain.PaneID]bool
	// deaf holds the panes whose agents do not read keys yet.
	deaf map[domain.PaneID]bool
	// promptBug stands for a bug anywhere in typing a prompt to an agent.
	promptBug bool
	notices   *queue.Unbounded[domain.PaneNotice]
	// dialogs are what panes ask, with a version that counts their changes.
	dialogs map[domain.PaneID]domain.Dialog
	version uint64
	// agentDirs are those given to SetAgentDir.
	agentDirs map[domain.PaneID]string
	// resumed are the conversations given to Resume.
	resumed map[domain.PaneID]domain.Conversation
	// stuck is why HandOver fails, and held is set from when it worked until TakeBack.
	stuck error
	held  bool
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		sizes:   map[domain.PaneID]domain.Size{},
		keys:    map[domain.PaneID][]domain.Key{},
		pastes:  map[domain.PaneID][]string{},
		exited:  make(chan domain.PaneExit, 16),
		changed: make(chan struct{}, 1),

		agentDirs: map[domain.PaneID]string{},
		resumed:   map[domain.PaneID]domain.Conversation{},
		mice:      map[domain.PaneID][]domain.MouseEvent{},
		spawnDirs: map[domain.PaneID]string{},
		waiting:   map[domain.PaneID]bool{},
		programs:  map[domain.PaneID]domain.Program{},
		busy:      map[domain.PaneID]bool{},
		unknown:   map[domain.PaneID]bool{},
		behind:    map[domain.PaneID]bool{},
		deaf:      map[domain.PaneID]bool{},
		notices:   queue.New[domain.PaneNotice](),
		dialogs:   map[domain.PaneID]domain.Dialog{},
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
	if h.broken != "" && !prog.IsShell() && prog.Args[0] == h.broken {
		h.exited <- domain.PaneExit{Pane: id, Err: errors.New("no such program")}
		return
	}
	if dir == "" && like != 0 {
		dir = fmt.Sprintf("/dir/of/%d", like)
	}
	h.sizes[id] = size
	h.spawnDirs[id] = dir
	h.programs[id] = prog
	h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeStarted})
	// After it is seen to run, which whoever starts sandboxes does not wait for either.
	if prog.Sandbox && prog.Join == 0 && h.boxed != nil {
		go h.boxed(id)
	}
}

// HandOver gives each pane's size as its state.
func (h *fakeHost) HandOver() ([]domain.HeldPane, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stuck != nil {
		return nil, h.stuck
	}
	h.held = true
	var out []domain.HeldPane
	for id, size := range h.sizes {
		out = append(out, domain.HeldPane{ID: id, State: fmt.Appendf(nil, "%dx%d", size.W, size.H), Terminal: int(id) + 10})
	}
	return out, nil
}

func (h *fakeHost) TakeBack() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held = false
}

func (h *fakeHost) Adopt(p domain.HeldPane) (size domain.Size) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, _ = fmt.Sscanf(string(p.State), "%dx%d", &size.W, &size.H)
	h.sizes[p.ID] = size
	return size
}

func (h *fakeHost) failing(program string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.broken = program
}

func (h *fakeHost) Resume(id domain.PaneID, c domain.Conversation) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resumed[id] = c
}

// WorkingDir is slow on a real host, so the actor must never call it: here
// it waits for the test to end.
func (h *fakeHost) WorkingDir(id domain.PaneID) (string, bool) {
	if h.slowDirs != nil {
		<-h.slowDirs
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dirless {
		return "", false
	}
	return fmt.Sprintf("/dir/of/%d", id), true
}

func (h *fakeHost) Notices() <-chan struct{}         { return h.notices.Ready() }
func (h *fakeHost) TakeNotices() []domain.PaneNotice { return h.notices.Drain() }
func (h *fakeHost) notify(n domain.PaneNotice)       { h.notices.Push(n) }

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
func (h *fakeHost) SetAgentDir(id domain.PaneID, dir string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.agentDirs[id] = dir
}

func (h *fakeHost) AtPrompt(id domain.PaneID) (bool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.sizes[id]; !ok || h.unknown[id] {
		return false, false
	}
	return h.programs[id].IsShell() && !h.busy[id], true
}

// StartShell reports whether the pane was marked as one that waits without a sandbox.
func (h *fakeHost) StartShell(id domain.PaneID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	waited := h.waiting[id]
	delete(h.waiting, id)
	return waited
}

func (h *fakeHost) TypeLine(id domain.PaneID, line string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.behind[id] {
		return false
	}
	h.pastes[id] = append(h.pastes[id], line)
	h.keys[id] = append(h.keys[id], domain.Key{Code: domain.KeyEnter})
	return true
}

func (h *fakeHost) Prompt(id domain.PaneID, _, text string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.promptBug {
		panic("a bug in prompting an agent")
	}
	if _, asks := h.dialogs[id]; asks {
		return false
	}
	h.pastes[id] = append(h.pastes[id], text)
	h.keys[id] = append(h.keys[id], domain.Key{Code: domain.KeyEnter})
	return true
}

func (h *fakeHost) Dialog(id domain.PaneID) (domain.Dialog, uint64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, ok := h.dialogs[id]
	return d, h.version, ok
}

func (h *fakeHost) TypeAt(id domain.PaneID, version uint64, key domain.Key, text string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if version != h.version {
		return false
	}
	if text != "" {
		h.pastes[id] = append(h.pastes[id], text)
	} else {
		h.keys[id] = append(h.keys[id], key)
	}
	return true
}

// show puts a dialog on a pane's screen, or with nil takes it off.
func (h *fakeHost) show(id domain.PaneID, d *domain.Dialog) {
	h.mu.Lock()
	h.version++
	delete(h.dialogs, id)
	if d != nil {
		h.dialogs[id] = *d
	}
	h.mu.Unlock()
	h.output(id)
}

func (h *fakeHost) typed(id domain.PaneID) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out string
	for _, k := range h.keys[id] {
		out += k.String()
	}
	return out
}

func (h *fakeHost) setBusy(id domain.PaneID, busy bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.busy[id] = busy
}

func (h *fakeHost) ReadsPrompts(id domain.PaneID, _ string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.deaf[id]
}

func (h *fakeHost) setDeaf(id domain.PaneID, deaf bool) {
	h.mu.Lock()
	h.deaf[id] = deaf
	h.mu.Unlock()
	h.output(id)
}

func (h *fakeHost) setUnknown(id domain.PaneID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.unknown[id] = true
}

func (h *fakeHost) View(domain.PaneID, int) (domain.Grid, domain.PaneState, bool) {
	return domain.Grid{}, domain.PaneState{}, true
}
func (h *fakeHost) Text(id domain.PaneID, from, to domain.Place, lines bool) (string, bool) {
	return fmt.Sprint(from, to, lines), id == 1
}

// Search of "endless" goes on until it is stopped.
func (h *fakeHost) Search(ctx context.Context, id domain.PaneID, query string) ([]domain.Match, bool, bool) {
	if query == "endless" {
		<-ctx.Done()
	}
	return []domain.Match{{To: len(query)}}, true, id == 1
}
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
	// agents are those agentIs has spoken for, and pids the last process made up.
	agents map[domain.PaneID]*paneAgent
	pids   int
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
	return startWith(t, host, Options{})
}

func startWith(t *testing.T, host *fakeHost, opts Options) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	clk := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	h := &harness{t: t, host: host, clock: clk, cancel: cancel, errc: make(chan error, 1), agents: map[domain.PaneID]*paneAgent{}, pids: 100}
	opts.Title, opts.Now, opts.After = "sh", clk.Now, clk.After
	if opts.Roll == nil {
		opts.Roll = func() float64 { return 0 }
	}
	h.svc = New(host, opts)
	go func() { h.errc <- h.svc.Run(ctx) }()
	return h
}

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

type testClient struct {
	t        *testing.T
	c        *Client
	sessions domain.SessionsChanged
}

// connect is as a terminal does, which watches.
func (h *harness) connect() *testClient {
	c := h.ask()
	c.apply(domain.Watch{})
	return c
}

// ask connects as a script does, to ask and leave.
func (h *harness) ask() *testClient {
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

// look fetches a pane's screen, so the client is told when it changes.
func (c *testClient) look(pane domain.PaneID) { c.c.View(pane, domain.Live) }

// told waits to hear that the screen fetched of a pane is out of date.
func (c *testClient) told(pane domain.PaneID) {
	c.t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case <-c.c.Changed():
			if slices.Contains(c.c.TakeChanged(), pane) {
				return
			}
		case <-timeout:
			c.t.Fatalf("never told that pane %d changed", pane)
		}
	}
}

func (c *testClient) apply(cmd domain.Command) { c.c.Apply(cmd) }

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

// layout fails on errors along the way.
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

// close closes the client and waits for its events to end, read or not.
func (c *testClient) close() {
	c.t.Helper()
	c.c.Close()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, open := <-c.c.Events():
			if !open {
				return
			}
		case <-timeout:
			c.t.Fatal("events still open after Close")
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
