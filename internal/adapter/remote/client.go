package remote

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/protocol"
	"github.com/thomassbooth/floe/internal/queue"
	"github.com/thomassbooth/floe/internal/stage"
)

// ErrLostServer detaches a client whose connection to the server broke.
var ErrLostServer = errors.New("lost the connection to the floe server")

// Client stands in for the service in the UI's process. It is concurrency safe.
type Client struct {
	conn *protocol.Conn

	// out holds messages waiting to be written, so Apply never blocks.
	out *queue.Unbounded[protocol.Message]
	// in keeps only the newest layout of each session, and so many steps of agents.
	in      *queue.Coalescing[domain.Event, domain.SessionID]
	events  chan domain.Event
	changed chan struct{}

	mu      sync.Mutex
	nextID  uint64
	waiting map[uint64]chan protocol.Message
	// screens has the last screen fetched of each pane, which the server
	// keeps up to date.
	screens map[domain.PaneID]screen
	record  Record

	// closing is set by Close, so the connection ending is not a failure.
	closing atomic.Bool
	quit    chan struct{} // closed by Close: write what is queued and stop
	done    chan struct{} // closed when the connection is gone
	once    sync.Once
}

type screen struct {
	scroll int
	grid   domain.Grid
	state  domain.PaneState
	seq    uint64
	// unseen is set from an update until Grid returns it.
	unseen bool
}

// Dial connects to the server over rwc, or fails with an *OtherBuildError.
func Dial(rwc io.ReadWriteCloser, build string) (*Client, error) {
	conn := protocol.NewConn(rwc)
	if err := handshake(conn, build); err != nil {
		_ = conn.Close()
		return nil, err
	}
	c := &Client{
		conn:    conn,
		out:     queue.New[protocol.Message](),
		in:      queue.NewCoalescing(domain.Supersedes).Limit(domain.MaxStepsQueued, domain.IsStep, domain.AgentStep{What: domain.StepsLost}),
		events:  make(chan domain.Event),
		changed: make(chan struct{}, 1),
		waiting: make(map[uint64]chan protocol.Message),
		screens: make(map[domain.PaneID]screen),
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go c.read()
	go c.write()
	go c.pump()
	return c, nil
}

func handshake(conn *protocol.Conn, build string) error {
	if err := conn.Send(protocol.Hello{Version: protocol.Version, Build: build}); err != nil {
		return fmt.Errorf("greet the floe server: %w", err)
	}
	m, err := conn.Receive()
	if err != nil {
		return fmt.Errorf("greet the floe server: %w", err)
	}
	welcome, ok := m.(protocol.Welcome)
	switch {
	case !ok:
		return fmt.Errorf("greet the floe server: unexpected %T", m)
	case welcome.Err == ErrOtherBuild.Error():
		return &OtherBuildError{Release: welcome.Release}
	case welcome.Err != "":
		return fmt.Errorf("the floe server refused: %s", welcome.Err)
	}
	return nil
}

// Survey asks the server over rwc, of any build, what it runs besides shells at
// their prompt. known is false if it cannot say, as one older than the question.
func Survey(rwc io.ReadWriteCloser) (running []string, known bool, err error) {
	conn := protocol.NewConn(rwc)
	defer conn.Close()
	if err := conn.Send(protocol.Hello{Version: protocol.Version, Survey: true}); err != nil {
		return nil, false, fmt.Errorf("ask the floe server what it runs: %w", err)
	}
	m, err := conn.Receive()
	if err != nil {
		return nil, false, fmt.Errorf("ask the floe server what it runs: %w", err)
	}
	welcome, _ := m.(protocol.Welcome)
	return welcome.Running, welcome.Surveyed, nil
}

// Apply queues a command without blocking. A failure comes as CommandFailed.
func (c *Client) Apply(cmd domain.Command) {
	c.out.Push(protocol.Apply{Command: cmd})
}

// Request queues a command like Apply and returns a channel for its result.
// A failure goes only to the channel, not to the events.
func (c *Client) Request(cmd domain.Command) <-chan domain.Result {
	result := make(chan domain.Result, 1)
	req, reply := c.expect()
	c.out.Push(protocol.CommandRequest{ID: req, Command: cmd})
	go func() {
		defer c.forget(req)
		select {
		case m := <-reply:
			result <- m.(protocol.CommandReply).Result
		case <-c.done:
			result <- domain.Result{Err: ErrLostServer}
		}
	}()
	return result
}

// Events is closed after Detached, which also comes if the connection breaks.
func (c *Client) Events() <-chan domain.Event { return c.events }

// Changed signals, coalesced, when Grid returns something newer than before.
func (c *Client) Changed() <-chan struct{} { return c.changed }

// Grid returns a pane's screen, scrolled scroll lines up. It waits for the
// server only the first time, and when scroll is not what it last was. The
// caller must not change the screen.
func (c *Client) Grid(id domain.PaneID, scroll int) (domain.Grid, bool) {
	c.mu.Lock()
	kept, ok := c.screens[id]
	if ok && kept.scroll == scroll {
		unseen := kept.unseen
		kept.unseen = false
		c.screens[id] = kept
		c.mu.Unlock()
		if unseen {
			c.out.Push(protocol.Seen{Pane: id, Seq: kept.seq})
		}
		return kept.grid, true
	}
	c.mu.Unlock()
	defer stage.Fetch.Begin().End()
	m, ok := c.ask(func(req uint64) protocol.Message {
		return protocol.GridRequest{ID: req, Pane: id, Scroll: scroll}
	})
	if !ok {
		return domain.Grid{}, false
	}
	r := m.(protocol.GridReply)
	return r.Grid, r.OK
}

// keep must run as messages arrive, since updates are to the last reply.
func (c *Client) keep(r protocol.GridReply) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !r.OK {
		delete(c.screens, r.Pane)
		return
	}
	c.screens[r.Pane] = screen{scroll: r.Scroll, grid: r.Grid, state: r.State, seq: r.Seq}
}

func (c *Client) update(u protocol.ScreenUpdate) error {
	defer stage.Patch.Begin().End()
	c.mu.Lock()
	defer c.mu.Unlock()
	kept, ok := c.screens[u.Pane]
	if u.Gone || !ok {
		delete(c.screens, u.Pane)
		return nil
	}
	g, err := u.Patch.Apply(kept.grid)
	if err != nil {
		return err
	}
	kept.grid, kept.state, kept.seq, kept.unseen = g, u.State, u.Seq, true
	c.screens[u.Pane] = kept
	return nil
}

// State returns a pane's history and input modes, as of the screen that Grid
// returns. It asks the server about a pane whose screen was never fetched.
func (c *Client) State(id domain.PaneID) (domain.PaneState, bool) {
	c.mu.Lock()
	kept, ok := c.screens[id]
	c.mu.Unlock()
	if ok {
		return kept.state, true
	}
	m, ok := c.ask(func(req uint64) protocol.Message {
		return protocol.StateRequest{ID: req, Pane: id}
	})
	if !ok {
		return domain.PaneState{}, false
	}
	r := m.(protocol.StateReply)
	return r.State, r.OK
}

// Close sends what is queued, then disconnects. Sessions keep running.
func (c *Client) Close() {
	c.once.Do(func() {
		c.closing.Store(true)
		close(c.quit)
	})
	<-c.done
}

func (c *Client) ask(build func(req uint64) protocol.Message) (protocol.Message, bool) {
	req, reply := c.expect()
	defer c.forget(req)
	c.out.Push(build(req))
	select {
	case m := <-reply:
		return m, true
	case <-c.done:
		return nil, false
	}
}

// expect must be paired with forget.
func (c *Client) expect() (uint64, <-chan protocol.Message) {
	reply := make(chan protocol.Message, 1)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	c.waiting[c.nextID] = reply
	return c.nextID, reply
}

func (c *Client) forget(req uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.waiting, req)
}

func (c *Client) answer(req uint64, m protocol.Message) {
	c.mu.Lock()
	reply, ok := c.waiting[req]
	c.mu.Unlock()
	if ok {
		reply <- m
	}
}

// read makes sure the UI always hears Detached when the connection ends.
func (c *Client) read() {
	defer close(c.done)
	detached := false
	for !detached {
		m, err := c.conn.Receive()
		if err != nil {
			break
		}
		switch m := m.(type) {
		case protocol.Event:
			c.in.Push(m.Event)
			_, detached = m.Event.(domain.Detached)
		case protocol.ScreenUpdate:
			if c.update(m) != nil {
				_ = c.conn.Close() // the next Receive fails
				continue
			}
			select {
			case c.changed <- struct{}{}:
			default:
			}
		case protocol.GridReply:
			c.keep(m)
			c.answer(m.ID, m)
		case protocol.StateReply:
			c.answer(m.ID, m)
		case protocol.CommandReply:
			c.answer(m.ID, m)
		case protocol.RecordReply:
			c.answer(m.ID, m)
		case protocol.Record:
			go c.recordFor(m)
		}
	}
	_ = c.conn.Close()
	if !detached {
		var cause error
		if !c.closing.Load() {
			cause = ErrLostServer
		}
		c.in.Push(domain.Detached{Err: cause})
	}
}

func (c *Client) write() {
	for {
		select {
		case <-c.out.Ready():
			if !c.flush() {
				return
			}
		case <-c.quit:
			c.flush()
			_ = c.conn.Close()
			return
		case <-c.done:
			return
		}
	}
}

func (c *Client) flush() bool {
	for _, m := range c.out.Drain() {
		if err := c.conn.Send(m); err != nil {
			_ = c.conn.Close()
			return false
		}
	}
	return true
}

// pump moves queued events onto the Events channel, ending after Detached.
func (c *Client) pump() {
	defer close(c.events)
	for range c.in.Ready() {
		// One at a time, so newer layouts can still replace the queued rest.
		for ev, ok := c.in.Pop(); ok; ev, ok = c.in.Pop() {
			c.events <- ev
			if _, ok := ev.(domain.Detached); ok {
				return
			}
		}
	}
}
