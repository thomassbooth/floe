package remote

import (
	"bufio"
	"context"
	"encoding/gob"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/protocol"
)

// fakeConfined says done to all but some requests.
type fakeConfined struct {
	// waiting counts the requests that wait for their connection to end.
	waiting *atomic.Int32
	closed  *atomic.Int32
}

func (f fakeConfined) Begin(r gate.Request) func(context.Context, func(gate.Reply)) error {
	switch r := r.(type) {
	case gate.PassTask:
		panic("a bug in beginning")
	case gate.Describe:
		return func(context.Context, func(gate.Reply)) error { panic("a bug in replying") }
	case gate.ListWindows:
		return func(ctx context.Context, _ func(gate.Reply)) error {
			f.waiting.Add(1)
			defer f.waiting.Add(-1)
			<-ctx.Done()
			return ctx.Err()
		}
	case gate.ReadWindow:
		return func(_ context.Context, send func(gate.Reply)) error {
			send(gate.Screen{Lines: []string{strings.Repeat("x", 1<<20)}})
			return nil
		}
	case gate.RunCommand:
		return func(_ context.Context, send func(gate.Reply)) error { send(gate.Text{Text: r.Command}); return nil }
	}
	return func(_ context.Context, send func(gate.Reply)) error { send(gate.Done{}); return nil }
}

func (f fakeConfined) Close() { f.closed.Add(1) }

type gated struct {
	*Gates
	t     *testing.T
	fake  fakeConfined
	dir   string
	panes chan domain.PaneID
}

func gates(t *testing.T, limits gateLimits) *gated {
	t.Helper()
	// Short, as the path of a socket has to be.
	dir, err := os.MkdirTemp("/tmp", "floe-gates")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	g := &gated{t: t, dir: dir, fake: fakeConfined{new(atomic.Int32), new(atomic.Int32)}, panes: make(chan domain.PaneID, 1000)}
	g.Gates = g.server(limits, socket.NewGates)
	t.Cleanup(g.Shutdown)
	return g
}

func (g *gated) server(limits gateLimits, sockets func(string) (*socket.Gates, error)) *Gates {
	g.t.Helper()
	made, err := sockets(filepath.Join(g.dir, "s"))
	if err != nil {
		g.t.Fatal(err)
	}
	out := NewGates(made, func(pane domain.PaneID, peer int) Confined {
		if peer != os.Getpid() {
			g.t.Errorf("process %d connected, not this one", peer)
		}
		g.panes <- pane
		return g.fake
	})
	out.limits = limits
	return out
}

func (g *gated) gate(pane domain.PaneID) string {
	g.t.Helper()
	path, err := g.Open(pane)
	if err != nil {
		g.t.Fatal(err)
	}
	return path
}

type caller struct {
	net.Conn
	t       *testing.T
	replies *bufio.Scanner
	id      uint64
}

func (g *gated) dial(path string) *caller {
	g.t.Helper()
	c, err := socket.DialGate(path)
	if err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return &caller{Conn: c, t: g.t, replies: gate.Lines(c, gate.MaxReply)}
}

func (c *caller) say(r gate.Request) {
	c.t.Helper()
	c.id++
	line, err := gate.EncodeRequest(c.id, r)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = c.Write(line) // it may have been hung up on
}

// hears returns nil once the connection has ended.
func (c *caller) hears() gate.Reply {
	c.t.Helper()
	if !c.replies.Scan() {
		if errors.Is(c.replies.Err(), os.ErrDeadlineExceeded) {
			c.t.Fatal("no reply came, and the connection did not end")
		}
		return nil
	}
	_, r, err := gate.DecodeReply(c.replies.Bytes())
	if err != nil {
		c.t.Fatal(err)
	}
	return r
}

func (c *caller) refused(want gate.Code) {
	c.t.Helper()
	if r, ok := c.hears().(gate.Refused); !ok || r.Code != want {
		c.t.Errorf("got %#v, want it refused as %s", r, want)
	}
}

func (c *caller) works() {
	c.t.Helper()
	c.say(gate.RunCommand{Command: "ls"})
	if got := c.hears(); got != (gate.Text{Text: "ls"}) {
		c.t.Errorf("got %#v", got)
	}
}

func until(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not come to that in time")
		}
	}
}

func TestABugEndsOnlyTheConnectionThatRanIntoIt(t *testing.T) {
	t.Parallel()
	g := gates(t, defaultGateLimits)
	path := g.gate(3)
	other := g.dial(path)
	for _, r := range []gate.Request{gate.PassTask{}, gate.Describe{Text: "x"}} {
		c := g.dial(path)
		c.say(r)
		if got := c.hears(); got != nil {
			t.Errorf("%T got %#v", r, got)
		}
	}
	other.works()
	until(t, func() bool { return g.fake.closed.Load() == 2 })
}

func TestAGateReadsNothingButItsOwnProtocol(t *testing.T) {
	t.Parallel()
	g := gates(t, defaultGateLimits)
	path := g.gate(1)
	c := g.dial(path)
	if err := gob.NewEncoder(c).Encode(protocol.Hello{Version: protocol.Version}); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(c, "\n")
	c.refused(gate.BadRequest)
	c.works()
	c = g.dial(path)
	go func() { _, _ = io.WriteString(c, strings.Repeat("x", gate.MaxRequest+2)) }()
	c.refused(gate.TooLong)
	if got := c.hears(); got != nil {
		t.Errorf("after a line that is too long it still said %#v", got)
	}
}

func TestAWindowHasOnlySoManyConnectionsAndRequests(t *testing.T) {
	t.Parallel()
	limits := defaultGateLimits
	limits.conns, limits.open, limits.openEach = 3, 3, 2
	g := gates(t, limits)
	path := g.gate(1)
	first, second, third := g.dial(path), g.dial(path), g.dial(path)
	first.say(gate.ListWindows{})
	first.say(gate.ListWindows{})
	first.say(gate.ListWindows{})
	first.refused(gate.TooMany) // it has two of its own open
	second.say(gate.ListWindows{})
	until(t, func() bool { return g.fake.waiting.Load() == 3 })
	third.say(gate.ListWindows{})
	third.refused(gate.TooMany) // the window has three
	fourth := g.dial(path)
	fourth.refused(gate.TooMany)
	if got := fourth.hears(); got != nil {
		t.Errorf("a connection too many was told %#v", got)
	}
	_ = first.Close()
	until(t, func() bool { return g.fake.waiting.Load() == 1 })
	third.works()
	g.dial(path).works()
}

func TestAskingTooFastIsSlowed(t *testing.T) {
	t.Parallel()
	limits := defaultGateLimits
	limits.requests, limits.requestBurst = 20, 5
	g := gates(t, limits)
	c := g.dial(g.gate(1)) // which takes one of the five
	start := time.Now()
	for range 10 {
		c.say(gate.RunCommand{Command: "ls"})
	}
	for range 10 {
		c.hears()
	}
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Errorf("ten requests took %s", took)
	}
}

func TestConnectingTooFastIsSlowed(t *testing.T) {
	t.Parallel()
	limits := defaultGateLimits
	limits.requests, limits.requestBurst = 20, 1
	g := gates(t, limits)
	path := g.gate(1)
	start := time.Now()
	for range 8 {
		g.dial(path)
	}
	for range 8 {
		<-g.panes
	}
	if took := time.Since(start); took < 250*time.Millisecond {
		t.Errorf("eight connections took %s", took)
	}
}

func TestTellingOfTooMuchIsSlowed(t *testing.T) {
	t.Parallel()
	limits := defaultGateLimits
	limits.events, limits.eventBurst = 100, 10
	g := gates(t, limits)
	c := g.dial(g.gate(1))
	start := time.Now()
	c.say(gate.Observe{Agent: "a", Events: slices.Repeat([]gate.Event{{What: gate.Began}}, 50)})
	c.hears()
	if took := time.Since(start); took < 350*time.Millisecond {
		t.Errorf("fifty events in one request took %s", took)
	}
}

func TestSendingTooMuchIsSlowed(t *testing.T) {
	t.Parallel()
	limits := defaultGateLimits
	limits.bytes, limits.byteBurst = 1<<20, 1<<10
	g := gates(t, limits)
	c := g.dial(g.gate(1))
	start := time.Now()
	c.say(gate.RunCommand{Command: strings.Repeat("x", 200<<10)})
	c.hears()
	c.works() // was being waited for already
	c.works()
	// 200 KiB there and as much back.
	if took := time.Since(start); took < 300*time.Millisecond {
		t.Errorf("400 KiB took %s", took)
	}
}

func TestWhoeverReadsNoRepliesIsHungUpOn(t *testing.T) {
	t.Parallel()
	limits := defaultGateLimits
	limits.write = 50 * time.Millisecond
	g := gates(t, limits)
	c := g.dial(g.gate(1))
	for range 4 {
		c.say(gate.ReadWindow{})
	}
	until(t, func() bool { return g.fake.closed.Load() == 1 })
}

func TestAGateIsOfOneWindowAndEndsWithIt(t *testing.T) {
	t.Parallel()
	g := gates(t, defaultGateLimits)
	one, two := g.gate(1), g.gate(2)
	a, b := g.dial(one), g.dial(two)
	a.works()
	b.works()
	if x, y := <-g.panes, <-g.panes; x+y != 3 {
		t.Errorf("the connections are of panes %d and %d", x, y)
	}
	a.say(gate.ListWindows{})
	until(t, func() bool { return g.fake.waiting.Load() == 1 })
	g.Close(1)
	if got := a.hears(); got != nil {
		t.Errorf("once its window closed it still said %#v", got)
	}
	until(t, func() bool { return g.fake.waiting.Load() == 0 })
	if _, err := os.Stat(one); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its gate is still there: %v", err)
	}
	b.works()
	if _, err := g.Open(2); err == nil {
		t.Error("a window got a second gate")
	}
	if _, err := socket.DialGate(two); err != nil {
		t.Errorf("which ended the first: %v", err)
	}
}

func TestAHeldGateLeavesConnectionsToWhoeverGoesOn(t *testing.T) {
	t.Parallel()
	g := gates(t, defaultGateLimits)
	path := g.gate(7)
	held, goOn, err := g.Hold()
	if err != nil {
		t.Fatal(err)
	}
	waits := g.dial(path)
	waits.say(gate.RunCommand{Command: "ls"})
	time.Sleep(20 * time.Millisecond)
	if len(g.panes) > 0 {
		t.Error("a connection was accepted while the server was held")
	}
	goOn()
	if got := waits.hears(); got != (gate.Text{Text: "ls"}) {
		t.Errorf("once it went on it got %#v", got)
	}
	<-g.panes

	// The next server has a copy of its own, as it has after an exec.
	if len(held) != 1 || held[0].Path != path || held[0].Pane != 7 {
		t.Fatalf("held %+v", held)
	}
	next := g.server(defaultGateLimits, socket.OpenGates)
	defer next.Shutdown()
	f, err := g.open[7].socket.Listener.File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	held[0].Listener = dup(t, f)
	if _, stop, err := g.Hold(); err != nil {
		t.Fatal(err)
	} else {
		defer stop()
	}
	if err := next.Adopt(held[0]); err != nil {
		t.Fatal(err)
	}
	g.dial(path).works()
	if pane := <-g.panes; pane != 7 {
		t.Errorf("the next server takes it for the gate of pane %d", pane)
	}
}

func dup(t *testing.T, f *os.File) int {
	t.Helper()
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return fd
}
