package remote

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"runtime/debug"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/gate"
)

// gateLimits are on one window's gate. Whoever asks faster than that is read more slowly, so
// that an agent in a hurry loses nothing.
type gateLimits struct {
	// conns is how many connections it can have, and open how many requests without their
	// last reply, those of one connection being at most openEach.
	conns, open, openEach int
	// A second has so many requests and bytes, both ways, after a burst.
	requests, requestBurst float64
	bytes, byteBurst       float64
	// So has what is said of agents, in events, as one request can have a hundred.
	events, eventBurst float64
	// write is how long a reply can wait to be read.
	write time.Duration
}

var defaultGateLimits = gateLimits{
	conns: 32, open: 64, openEach: 16,
	requests: 50, requestBurst: 200,
	bytes: 4 << 20, byteBurst: 16 << 20,
	events: 200, eventBurst: 2000,
	write: 10 * time.Second,
}

// gateServer serves the connections to one gate.
type gateServer struct {
	socket  socket.Gate
	end     context.CancelFunc
	limits  gateLimits
	confine func(peer int) Confined

	conns, open     chan struct{}
	requests, bytes *bucket
	events          *bucket
}

func newGateServer(l gateLimits, confine func(peer int) Confined) *gateServer {
	return &gateServer{
		limits: l, confine: confine, end: func() {},
		conns: make(chan struct{}, l.conns), open: make(chan struct{}, l.open),
		requests: newBucket(l.requests, l.requestBurst), bytes: newBucket(l.bytes, l.byteBurst),
		events: newBucket(l.events, l.eventBurst),
	}
}

// gateConn is one connection. Whoever is at the other end is not trusted.
type gateConn struct {
	*gateServer
	net.Conn
	writing sync.Mutex
	// hangUp ends it.
	hangUp context.CancelFunc
}

// serve returns once nothing of the connection is left. Whatever goes wrong in it, a bug
// included, ends this connection alone.
func (s *gateServer) serve(ctx context.Context, c net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	conn := &gateConn{gateServer: s, Conn: c, hangUp: cancel}
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	defer c.Close()
	defer cancel()
	if !take(s.conns) {
		conn.send(0, gate.Refused{Code: gate.TooMany, Text: "this window has as many connections to floe as it can have"})
		return
	}
	defer func() { <-s.conns }()
	defer conn.survive()
	// At once, as whoever connected may end.
	caller := s.confine(socket.PeerPID(c))
	defer caller.Close()
	conn.read(ctx, caller)
}

// survive keeps a bug in this connection from ending the server, which runs every window.
func (c *gateConn) survive() {
	if v := recover(); v != nil {
		log.Printf("a connection to a gate failed: %v\n%s", v, debug.Stack())
		c.hangUp()
	}
}

func (c *gateConn) read(ctx context.Context, caller Confined) {
	var steps sync.WaitGroup
	defer steps.Wait()
	defer c.hangUp()
	own := make(chan struct{}, c.limits.openEach)
	lines := gate.Lines(slowed{c.Conn, ctx, c.bytes}, gate.MaxRequest)
	for lines.Scan() {
		if !c.requests.wait(ctx, 1) {
			return
		}
		id, r, err := gate.DecodeRequest(lines.Bytes())
		if err != nil {
			c.refuse(id, err)
			continue
		}
		if said := events(r); said > 0 && !c.events.wait(ctx, said) {
			return
		}
		if !take(own) {
			c.refuse(id, errTooManyOpen)
			continue
		}
		if !take(c.open) {
			<-own
			c.refuse(id, errTooManyOpen)
			continue
		}
		// Begun here, so that requests keep their order.
		step := caller.Begin(r)
		steps.Go(func() {
			defer func() { <-own; <-c.open }()
			defer c.survive()
			if err := step(ctx, func(r gate.Reply) { c.send(id, r) }); err != nil {
				c.hangUp()
			}
		})
	}
	if errors.Is(lines.Err(), bufio.ErrTooLong) {
		c.refuse(0, gate.Refused{Code: gate.TooLong, Text: "the line is too long"})
	}
}

func events(r gate.Request) float64 {
	switch r := r.(type) {
	case gate.Observe:
		return float64(len(r.Events))
	case gate.Report:
		return 1
	}
	return 0
}

var errTooManyOpen = gate.Refused{Code: gate.TooMany, Text: "too many requests are open: wait for the reply to one"}

func (c *gateConn) refuse(id uint64, err error) {
	var r gate.Refused
	if !errors.As(err, &r) {
		r = gate.Refused{Code: gate.BadRequest, Text: err.Error()}
	}
	c.send(id, r)
}

// send ends the connection if nobody reads the reply.
func (c *gateConn) send(id uint64, r gate.Reply) {
	line, err := gate.EncodeReply(id, r)
	if err != nil {
		var why gate.Refused
		if !errors.As(err, &why) {
			why = gate.Refused{Code: gate.Failed, Text: "floe could not write down the reply"}
		}
		if line, err = gate.EncodeReply(id, why); err != nil {
			c.hangUp()
			return
		}
	}
	c.bytes.spend(float64(len(line)))
	c.writing.Lock()
	defer c.writing.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(c.limits.write))
	if _, err := c.Conn.Write(line); err != nil {
		c.hangUp()
	}
}

func take(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}

// slowed reads no faster than its bucket fills.
type slowed struct {
	from  io.Reader
	ctx   context.Context
	bytes *bucket
}

func (s slowed) Read(p []byte) (int, error) {
	if !s.bytes.wait(s.ctx, 0) {
		return 0, s.ctx.Err()
	}
	n, err := s.from.Read(p)
	s.bytes.spend(float64(n))
	return n, err
}

// bucket fills at a rate up to what it holds. Spending more than is in it has whoever waits
// next wait for the rest.
type bucket struct {
	rate, most float64
	mu         sync.Mutex
	level      float64
	at         time.Time
}

func newBucket(rate, most float64) *bucket {
	return &bucket{rate: rate, most: most, level: most, at: time.Now()}
}

// spend returns how long it is until what was spent is there.
func (b *bucket) spend(n float64) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.level = min(b.most, b.level+now.Sub(b.at).Seconds()*b.rate) - n
	b.at = now
	if b.level >= 0 {
		return 0
	}
	return time.Duration(-b.level / b.rate * float64(time.Second))
}

// wait spends and waits for that, and reports whether ctx still goes on.
func (b *bucket) wait(ctx context.Context, n float64) bool {
	d := b.spend(n)
	if d == 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
