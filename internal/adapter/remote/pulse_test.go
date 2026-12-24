package remote

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

const (
	quickPing = 50 * time.Millisecond
	// neverSilent is more pings than any test lasts.
	neverSilent = 1 << 20
)

// stall is a connection that can go silent without closing, both ways, and
// then deliver all it held.
type stall struct {
	net.Conn
	mu   sync.Mutex
	held chan struct{} // closed while data flows
	gone chan struct{}
	once sync.Once
}

func newStall(c net.Conn) *stall {
	s := &stall{Conn: c, held: make(chan struct{}), gone: make(chan struct{})}
	close(s.held)
	return s
}

func (s *stall) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held = make(chan struct{})
}

func (s *stall) resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.held)
}

func (s *stall) wait() error {
	s.mu.Lock()
	held := s.held
	s.mu.Unlock()
	select {
	case <-held:
		return nil
	case <-s.gone:
		return net.ErrClosed
	}
}

func (s *stall) Read(b []byte) (int, error) {
	n, err := s.Conn.Read(b)
	if e := s.wait(); e != nil {
		return 0, e
	}
	return n, err
}

func (s *stall) Write(b []byte) (int, error) {
	if err := s.wait(); err != nil {
		return 0, err
	}
	return s.Conn.Write(b)
}

func (s *stall) Close() error {
	s.once.Do(func() { close(s.gone) })
	return s.Conn.Close()
}

// far attaches a client that keeps its connection alive, over a stall. It takes
// the server for gone after so many pings, and the server has had the first.
func (r *rig) far(pings int) (*Client, *fakeLocal, *stall) {
	r.t.Helper()
	link := newStall(r.dialConn())
	c, err := Dial(link, "build-1")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(c.Close)
	c.pulse.every, c.pulse.pings = quickPing, pings
	c.KeepAlive()
	shows(r.t, c, 0, "0")
	return c, next(r.t, r.locals), link
}

func quick(s *Server) { s.pingEvery = quickPing }

func waitConnected(t *testing.T, c *Client, want bool) {
	t.Helper()
	for c.Connected() != want {
		next(t, c.Changed())
	}
}

func TestAClientSaysWhichMachineItReached(t *testing.T) {
	r := newRig(t, "build-1")
	c, _ := r.attach()
	if c.Machine() != "machine-1" {
		t.Fatalf("machine = %q", c.Machine())
	}
	if ahead := c.ClockAhead().Abs(); ahead > 10*time.Second {
		t.Errorf("the clock of the same machine is %v off", ahead)
	}
}

func TestAServerThatStopsAnsweringIsDisconnectedUntilItDoes(t *testing.T) {
	r := newRig(t, "build-1", quick)
	c, f, link := r.far(clientPings)

	link.stop()
	waitConnected(t, c, false)
	began := time.Now()
	// Another part of the history, which is not here. The last screen stays.
	shows(t, c, 3, "0")
	if _, ok := c.State(2); ok {
		t.Error("knows the state of a pane it never showed")
	}
	if got := next(t, c.Request(domain.Tidy{})); !errors.Is(got.Err, ErrDisconnected) {
		t.Errorf("a request got %v, want ErrDisconnected", got.Err)
	}
	if took := time.Since(began); took > fetchPatience/2 {
		t.Errorf("waited %v for a server that does not answer", took)
	}
	// What someone types is dropped; what says how the client is, is not.
	c.Apply(domain.SendKey{Key: domain.Key{Code: 'x', Text: "x"}})
	c.Apply(domain.TerminalFocus{Focused: true})

	link.resume()
	waitConnected(t, c, true)
	shows(t, c, 3, "3")
	if got := next(t, f.applied); got != (domain.TerminalFocus{Focused: true}) {
		t.Fatalf("the first command to arrive is %#v", got)
	}
}

func TestAFetchUnderWayEndsWhenTheServerIsGone(t *testing.T) {
	r := newRig(t, "build-1", quick)
	c, _, link := r.far(clientPings)
	c.mu.Lock()
	c.patience = time.Hour
	c.mu.Unlock()
	link.stop()
	shows(t, c, 3, "0")
	if c.Connected() {
		t.Error("the fetch ended before the server was known to be gone")
	}
}

func TestALateScreenShowsOnceItComes(t *testing.T) {
	r := newRig(t, "build-1")
	c, _, link := r.far(neverSilent)
	link.stop()
	shows(t, c, 3, "0")
	began := time.Now()
	shows(t, c, 3, "0") // not asked for twice
	shows(t, c, 6, "0") // nor waited for, while the last one is late
	if took := time.Since(began); took > fetchPatience/2 {
		t.Errorf("waited %v more", took)
	}
	link.resume()
	for {
		next(t, c.Changed())
		if g, _ := c.Grid(1, 6); g.At(0, 0).Content == "6" {
			return
		}
	}
}

func TestTheServiceHearsThatAClientFellSilent(t *testing.T) {
	r := newRig(t, "build-1", quick)
	_, f, link := r.far(clientPings)
	link.stop()
	if !next(t, f.silent) {
		t.Fatal("first told that the client is back")
	}
	link.resume()
	if next(t, f.silent) {
		t.Fatal("told twice that the client fell silent")
	}
}

func TestAClientThatNeverPingsIsNotTakenForSilent(t *testing.T) {
	r := newRig(t, "build-1", quick)
	c, f := r.attach()
	time.Sleep(3 * serverPings * quickPing)
	select {
	case <-f.silent:
		t.Fatal("a client that never pinged was taken for silent")
	default:
	}
	if !c.Connected() {
		t.Fatal("a client that never pings counts as disconnected")
	}
}

func TestClosingDoesNotWaitForAServerThatIsStuck(t *testing.T) {
	r := newRig(t, "build-1")
	c, _, link := r.far(neverSilent)
	link.stop()
	c.Apply(domain.Tidy{})
	closed := make(chan struct{})
	go func() { c.Close(); close(closed) }()
	closedSoon(t, closed)
}

func TestSleepingDoesNotCountAsSilence(t *testing.T) {
	var told []bool
	p := &pulse{pings: 2, changed: func(silent bool) { told = append(told, silent) }}
	for range 2*pingSteps - 1 {
		p.step(false)
	}
	p.step(true) // just woken, it gives the other side its full time
	for range 2*pingSteps - 1 {
		p.step(false)
	}
	if len(told) != 0 {
		t.Fatalf("told %v before a ping could be answered", told)
	}
	p.step(false)
	if len(told) != 1 || !told[0] {
		t.Fatalf("told %v, want it silent", told)
	}
	p.step(true)
	if len(told) != 1 {
		t.Fatalf("told %v: waking says nothing of the other side", told)
	}
	p.hear()
	if len(told) != 2 || told[1] {
		t.Fatalf("told %v, want it back at once", told)
	}
}

func TestAClientSaysThatItsConnectionIsGone(t *testing.T) {
	r := newRig(t, "build-1")
	c, _, link := r.far(neverSilent)
	select {
	case <-c.Done():
		t.Fatal("gone from the start")
	default:
	}
	_ = link.Close()
	closedSoon(t, c.Done())
	if c.Connected() {
		t.Error("it is still connected")
	}
	if got := <-c.Request(domain.Tidy{}); !errors.Is(got.Err, ErrLostServer) {
		t.Errorf("a request fails with %v", got.Err)
	}
}
