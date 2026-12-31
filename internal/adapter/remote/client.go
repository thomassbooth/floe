package remote

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/protocol"
	"github.com/thomassbooth/floe/internal/queue"
	"github.com/thomassbooth/floe/internal/stage"
)

// ErrLostServer detaches a client whose connection to the server broke.
var ErrLostServer = errors.New("lost the connection to the floe server")

// ErrDisconnected refuses a request while the server's machine does not answer.
var ErrDisconnected = errors.New("disconnected")

const (
	// fetchPatience is how long the UI may stand still for a screen from
	// another machine.
	fetchPatience = time.Second
	// closePatience is how long Close waits for a server that does not read.
	closePatience = 2 * time.Second
)

// Client stands in for the service in the UI's process. It is concurrency safe.
type Client struct {
	conn    *protocol.Conn
	machine domain.MachineID
	ahead   time.Duration
	pulse   *pulse

	// out holds messages waiting to be written, so Apply never blocks.
	out *queue.Unbounded[protocol.Message]
	// in keeps only the newest layout of each session, and so many steps of agents.
	in      *queue.Coalescing[domain.Event, domain.Whole]
	events  chan domain.Event
	changed chan struct{}

	mu      sync.Mutex
	nextID  uint64
	waiting map[uint64]chan protocol.Message
	// screens has the last screen fetched of each pane, which the server
	// keeps up to date.
	screens map[domain.PaneID]screen
	// asked has the last screen asked for of each pane, until it comes.
	asked  map[domain.PaneID]asked
	record Record
	// away is closed while the server's machine does not answer.
	away chan struct{}
	// patience is fetchPatience once KeepAlive is on, else forever.
	patience time.Duration

	// closing is set by Close, so the connection ending is not a failure.
	closing atomic.Bool
	quit    chan struct{} // closed by Close: write what is queued and stop
	done    chan struct{} // closed when nothing more comes from the server
	once    sync.Once
}

type asked struct {
	req uint64
	top int
	// late is set once Grid has stopped waiting, so that the screen is told
	// of when it comes.
	late bool
}

type screen struct {
	// top is the line asked for, and grid.Top the one there was.
	top   int
	grid  domain.Grid
	state domain.PaneState
	seq   uint64
	// unseen is set from an update until Grid returns it.
	unseen bool
}

// Dial connects to the server over rwc, or fails with an *OtherBuildError.
func Dial(rwc io.ReadWriteCloser, build string) (*Client, error) {
	p := &pulse{every: pingInterval(), pings: clientPings}
	conn := protocol.NewConn(hearing{rwc, p})
	welcome, err := handshake(conn, build)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	c := &Client{
		conn:    conn,
		machine: welcome.Machine,
		pulse:   p,
		out:     queue.New[protocol.Message](),
		in:      queue.NewCoalescing(domain.Supersedes).Limit(domain.MaxStepsQueued, domain.IsStep, domain.AgentStep{What: domain.StepsLost}),
		events:  make(chan domain.Event),
		changed: make(chan struct{}, 1),
		waiting: make(map[uint64]chan protocol.Message),
		screens: make(map[domain.PaneID]screen),
		asked:   make(map[domain.PaneID]asked),
		away:    make(chan struct{}),
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	if !welcome.Now.IsZero() {
		c.ahead = time.Until(welcome.Now)
	}
	p.changed = c.setSilent
	go c.read()
	go c.write()
	go c.pump()
	return c, nil
}

func handshake(conn *protocol.Conn, build string) (protocol.Welcome, error) {
	if err := conn.Send(protocol.Hello{Version: protocol.Version, Build: build}); err != nil {
		return protocol.Welcome{}, fmt.Errorf("greet the floe server: %w", err)
	}
	m, err := conn.Receive()
	if err != nil {
		return protocol.Welcome{}, fmt.Errorf("greet the floe server: %w", err)
	}
	welcome, ok := m.(protocol.Welcome)
	switch {
	case !ok:
		return protocol.Welcome{}, fmt.Errorf("greet the floe server: unexpected %T", m)
	case welcome.Err == ErrOtherBuild.Error():
		return protocol.Welcome{}, &OtherBuildError{Release: welcome.Release}
	case welcome.Err != "":
		return protocol.Welcome{}, fmt.Errorf("the floe server refused: %s", welcome.Err)
	}
	return welcome, nil
}

// Machine is the one the server runs on.
func (c *Client) Machine() domain.MachineID { return c.machine }

// ClockAhead is how far the server's clock is ahead of the one here, as it was
// when the connection began.
func (c *Client) ClockAhead() time.Duration { return c.ahead }

// KeepAlive pings the server, for one on another machine, which can go without
// the connection ending. While it does not answer, Connected is false and
// nothing here waits for it.
func (c *Client) KeepAlive() {
	c.mu.Lock()
	c.patience = fetchPatience
	c.mu.Unlock()
	ping := func() { c.out.Push(protocol.Ping{}) }
	ping()
	go c.pulse.run(c.done, ping)
}

// Connected is false while the server's machine does not answer, which only
// KeepAlive finds out, and once the connection is gone. Changed signals when it
// changes.
func (c *Client) Connected() bool { return !c.pulse.silent.Load() && !c.isGone() }

// Done is closed when nothing more comes from the server.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) isGone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *Client) setSilent(silent bool) {
	c.mu.Lock()
	if silent {
		close(c.away)
	} else {
		c.away = make(chan struct{})
	}
	c.mu.Unlock()
	c.signal()
}

func (c *Client) signal() {
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

// Survey asks the server over rwc, of any build, what it runs besides shells at
// their prompt.
func Survey(rwc io.ReadWriteCloser) (Surveyed, error) {
	conn := protocol.NewConn(rwc)
	defer conn.Close()
	if err := conn.Send(protocol.Hello{Version: protocol.Version, Survey: true}); err != nil {
		return Surveyed{}, fmt.Errorf("ask the floe server what it runs: %w", err)
	}
	m, err := conn.Receive()
	if err != nil {
		return Surveyed{}, fmt.Errorf("ask the floe server what it runs: %w", err)
	}
	welcome, _ := m.(protocol.Welcome)
	return Surveyed{Release: welcome.Release, Running: welcome.Running, Known: welcome.Surveyed}, nil
}

// HandOver asks the server over rwc, of any build, to have the floe at exe, of a release,
// take its place. It returns nil once the server has gone, which it also is if the new one
// failed at the last, and an error if it goes on.
func HandOver(rwc io.ReadWriteCloser, exe, release string) error {
	conn := protocol.NewConn(rwc)
	defer conn.Close()
	if err := conn.Send(protocol.Hello{Version: protocol.Version, HandOver: exe, Release: release}); err != nil {
		return fmt.Errorf("ask the floe server to hand over: %w", err)
	}
	m, err := conn.Receive()
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("ask the floe server to hand over: %w", err)
	}
	if err != nil {
		return nil
	}
	welcome, _ := m.(protocol.Welcome)
	return fmt.Errorf("the floe server did not hand over: %s", welcome.Err)
}

// Surveyed is what a server says of itself. Known is false if it cannot say what
// it runs, as one older than the question.
type Surveyed struct {
	Release string
	Running []string
	Known   bool
}

// Apply queues a command without blocking. A failure comes as CommandFailed.
// What someone does while the server does not answer is dropped: they cannot see
// what it does, and all of it at once could do harm when the server is back.
func (c *Client) Apply(cmd domain.Command) {
	if !c.Connected() && !describesClient(cmd) {
		return
	}
	c.out.Push(protocol.Apply{Command: cmd})
}

// describesClient reports whether a command says how the client is, rather than
// asks for something to be done.
func describesClient(cmd domain.Command) bool {
	switch cmd.(type) {
	case domain.IdentifyClient, domain.SetArea, domain.TerminalFocus:
		return true
	}
	return false
}

// Request queues a command like Apply and returns a channel for its result.
// A failure goes only to the channel, not to the events.
func (c *Client) Request(cmd domain.Command) <-chan domain.Result {
	return request(c, func(req uint64) protocol.Message { return protocol.CommandRequest{ID: req, Command: cmd} },
		func(m protocol.Message) domain.Result { return m.(protocol.CommandReply).Result },
		func(err error) domain.Result { return domain.Result{Err: err} })
}

// Text returns a channel for a pane's text from one place to another, both
// included, or with lines all of the rows they are on. It never blocks.
func (c *Client) Text(id domain.PaneID, from, to domain.Place, lines bool) <-chan domain.History {
	return c.history(func(req uint64) protocol.Message {
		return protocol.TextRequest{ID: req, Pane: id, From: from, To: to, Lines: lines}
	})
}

// Search returns a channel for where query is on a pane's lines. The search
// before it, if still under way, ends with domain.ErrSearchReplaced. It never
// blocks.
func (c *Client) Search(id domain.PaneID, query string) <-chan domain.History {
	return c.history(func(req uint64) protocol.Message {
		return protocol.SearchRequest{ID: req, Pane: id, Query: query}
	})
}

func (c *Client) history(build func(req uint64) protocol.Message) <-chan domain.History {
	return request(c, build,
		func(m protocol.Message) domain.History { return m.(protocol.HistoryReply).History },
		func(err error) domain.History { return domain.History{Err: err} })
}

// request sends what build returns and reads the reply to it aside. The channel
// always gets an answer, which failed gives if the server cannot.
func request[T any](c *Client, build func(req uint64) protocol.Message, read func(protocol.Message) T, failed func(error) T) <-chan T {
	result := make(chan T, 1)
	switch {
	case c.isGone():
		result <- failed(ErrLostServer)
		return result
	case !c.Connected():
		result <- failed(ErrDisconnected)
		return result
	}
	req, reply := c.expect()
	c.out.Push(build(req))
	go func() {
		defer c.forget(req)
		select {
		case m := <-reply:
			result <- read(m)
		case <-c.done:
			result <- failed(ErrLostServer)
		}
	}()
	return result
}

// Events is closed after Detached, which also comes if the connection breaks,
// or once the client is closed, with what was not read dropped.
func (c *Client) Events() <-chan domain.Event { return c.events }

// Changed signals, coalesced, when Grid returns something newer than before,
// or Connected changes.
func (c *Client) Changed() <-chan struct{} { return c.changed }

// isFrom reports whether the screen is what asking for line top gives, now and
// after any update: all lines that are no longer kept give the oldest one.
func (s screen) isFrom(top int) bool {
	return s.top == top || max(s.top, top) <= s.state.Dropped
}

// Grid returns a screenful of a pane from line top on, or from as near to it as
// there is, which for domain.Live is the screen itself. It waits for the
// server only the first time, and when top is not what it last was. With
// KeepAlive on it soon returns the last screen instead, and Changed signals when
// the right one is there. The caller must not change the screen.
func (c *Client) Grid(id domain.PaneID, top int) (domain.Grid, bool) {
	c.mu.Lock()
	kept, ok := c.screens[id]
	before := c.asked[id]
	c.mu.Unlock()
	switch {
	case ok && kept.isFrom(top):
	case !c.Connected():
	case before.late && before.top == top:
	default:
		if !c.fetch(id, top, before.late) {
			return domain.Grid{}, false
		}
	}
	return c.last(id)
}

// last returns the newest screen there is of a pane.
func (c *Client) last(id domain.PaneID) (domain.Grid, bool) {
	c.mu.Lock()
	kept, ok := c.screens[id]
	unseen := kept.unseen
	if unseen {
		kept.unseen = false
		c.screens[id] = kept
	}
	c.mu.Unlock()
	if unseen {
		c.out.Push(protocol.Seen{Pane: id, Seq: kept.seq})
	}
	return kept.grid, ok
}

// fetch asks for a pane's screen and waits for it, unless the one before is
// late already. It reports false if that never comes; a late one does.
func (c *Client) fetch(id domain.PaneID, top int, late bool) bool {
	defer stage.Fetch.Begin().End()
	req, reply := c.expect()
	defer c.forget(req)
	c.mu.Lock()
	c.asked[id] = asked{req: req, top: top, late: late}
	c.mu.Unlock()
	c.out.Push(protocol.GridRequest{ID: req, Pane: id, Top: top})
	if late || c.await(reply) != nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.patience == 0 {
		return false
	}
	if a, waiting := c.asked[id]; waiting && a.req == req {
		a.late = true
		c.asked[id] = a
	}
	return true
}

// keep must run as messages arrive, since updates are to the last reply.
func (c *Client) keep(r protocol.GridReply) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.asked[r.Pane]; ok && a.req == r.ID {
		delete(c.asked, r.Pane)
		if a.late {
			c.signal()
		}
	}
	if !r.OK {
		delete(c.screens, r.Pane)
		return
	}
	c.screens[r.Pane] = screen{top: r.Top, grid: r.Grid, state: r.State, seq: r.Seq}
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
	if !c.Connected() {
		return domain.PaneState{}, false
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

// Close sends what is queued, then disconnects, soon even if the server does
// not read it. Sessions keep running.
func (c *Client) Close() {
	c.once.Do(func() {
		c.closing.Store(true)
		close(c.quit)
	})
	patience := closePatience
	if !c.Connected() {
		patience = 0
	}
	select {
	case <-c.done:
	case <-time.After(patience):
		_ = c.conn.Close()
		<-c.done
	}
}

func (c *Client) ask(build func(req uint64) protocol.Message) (protocol.Message, bool) {
	req, reply := c.expect()
	defer c.forget(req)
	c.out.Push(build(req))
	m := c.await(reply)
	return m, m != nil
}

// await returns nil if the answer does not come, or not in time.
func (c *Client) await(reply <-chan protocol.Message) protocol.Message {
	c.mu.Lock()
	away, patience := c.away, c.patience
	c.mu.Unlock()
	var late <-chan time.Time
	if patience > 0 {
		timer := time.NewTimer(patience)
		defer timer.Stop()
		late = timer.C
	}
	select {
	case m := <-reply:
		return m
	case <-c.done:
	case <-away:
	case <-late:
	}
	return nil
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
	defer c.signal()
	var last domain.Event
	for last == nil {
		m, err := c.conn.Receive()
		if err != nil {
			break
		}
		switch m := m.(type) {
		case protocol.Event:
			if _, ok := m.Event.(domain.Detached); ok {
				last = m.Event
				continue
			}
			c.in.Push(m.Event)
		case protocol.ScreenUpdate:
			if c.update(m) != nil {
				_ = c.conn.Close() // the next Receive fails
				continue
			}
			c.signal()
		case protocol.GridReply:
			c.keep(m)
			c.answer(m.ID, m)
		case protocol.StateReply:
			c.answer(m.ID, m)
		case protocol.CommandReply:
			c.answer(m.ID, m)
		case protocol.HistoryReply:
			c.answer(m.ID, m)
		case protocol.RecordReply:
			c.answer(m.ID, m)
		case protocol.Record:
			go c.recordFor(m)
		}
	}
	if last == nil {
		var cause error
		if !c.closing.Load() {
			cause = ErrLostServer
		}
		last = domain.Detached{Err: cause}
	}
	// First, so that whoever hears of the end finds the client gone, and can have the
	// machine connected again. Closing can take a while, as ssh has to end.
	close(c.done)
	c.in.Push(last)
	_ = c.conn.Close()
}

func (c *Client) write() {
	for {
		select {
		case <-c.out.Ready():
			if !c.flush() {
				c.hearOut()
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
			return false
		}
	}
	return true
}

// hearOut closes a connection that takes no more, once all that the server said is read:
// the last of it can be that the server ended, which is not to be taken for losing it.
func (c *Client) hearOut() {
	select {
	case <-c.done:
	case <-c.quit:
	case <-time.After(closePatience):
	}
	_ = c.conn.Close()
}

// pump moves queued events onto the Events channel, ending after Detached
// or once the client is closed, when no one reads them.
func (c *Client) pump() {
	defer close(c.events)
	for range c.in.Ready() {
		// One at a time, so newer layouts can still replace the queued rest.
		for ev, ok := c.in.Pop(); ok; ev, ok = c.in.Pop() {
			select {
			case <-c.quit:
				return
			default:
			}
			select {
			case c.events <- ev:
			case <-c.quit:
				return
			}
			if _, ok := ev.(domain.Detached); ok {
				return
			}
		}
	}
}
