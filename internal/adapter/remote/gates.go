package remote

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
)

// Confined is a connection from a program in a sandbox, as the service has it.
type Confined interface {
	// Begin takes a request in its turn, and returns what sends the replies.
	Begin(gate.Request) func(ctx context.Context, send func(gate.Reply)) error
	Close()
}

// Gates serves the gate of each window. It is a server apart from Server: nothing that comes
// through a gate is ever read as gob.
type Gates struct {
	sockets *socket.Gates
	// confine takes the window's pane and the process that connected, or 0 if unknown.
	confine func(pane domain.PaneID, peer int) Confined
	limits  gateLimits
	// accepting is held by each that accepts, and alone while the server is being handed over.
	accepting sync.RWMutex

	mu     sync.Mutex
	open   map[domain.PaneID]*gateServer
	closed bool
	// held is set while the server is being handed over.
	held bool
	wg   sync.WaitGroup
}

// HeldGate is a gate as it is passed on to the next server, with the number of its open file.
type HeldGate struct {
	Pane     domain.PaneID
	Path     string
	Listener int
}

var errGatesClosed = errors.New("the server is ending")

// NewGates returns a server of gates that it makes with sockets.
func NewGates(sockets *socket.Gates, confine func(pane domain.PaneID, peer int) Confined) *Gates {
	return &Gates{sockets: sockets, confine: confine, limits: defaultGateLimits, open: make(map[domain.PaneID]*gateServer)}
}

// Open makes the gate of a pane, and returns its path.
func (g *Gates) Open(pane domain.PaneID) (string, error) {
	s, err := g.sockets.Open()
	if err != nil {
		return "", err
	}
	return s.Path, g.serve(pane, s)
}

// Adopt goes on with a gate of the server before this one.
func (g *Gates) Adopt(held HeldGate) error {
	s, err := socket.AdoptGate(held.Path, held.Listener)
	if err != nil {
		return err
	}
	return g.serve(held.Pane, s)
}

func (g *Gates) serve(pane domain.PaneID, s socket.Gate) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, has := g.open[pane]; has || g.closed {
		s.Close()
		if has {
			return fmt.Errorf("pane %d has a gate already", pane)
		}
		return errGatesClosed
	}
	ctx, cancel := context.WithCancel(context.Background())
	one := newGateServer(g.limits, func(peer int) Confined { return g.confine(pane, peer) })
	one.socket, one.end = s, cancel
	g.open[pane] = one
	if g.held {
		_ = s.Listener.SetDeadline(time.Now())
	}
	g.wg.Go(func() { g.accept(ctx, one) })
	return nil
}

// Path returns where the gate of a pane is, if it has one.
func (g *Gates) Path(pane domain.PaneID) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.open[pane]
	if s == nil {
		return "", false
	}
	return s.socket.Path, true
}

// Close ends the gate of a pane and all connections to it, if it has one.
func (g *Gates) Close(pane domain.PaneID) {
	g.mu.Lock()
	s := g.open[pane]
	delete(g.open, pane)
	g.mu.Unlock()
	if s != nil {
		s.close()
	}
}

// Shutdown ends all gates, and returns once nothing of them is left.
func (g *Gates) Shutdown() {
	g.mu.Lock()
	g.closed = true
	for pane, s := range g.open {
		delete(g.open, pane)
		s.close()
	}
	g.mu.Unlock()
	g.wg.Wait()
}

// Hold leaves connections waiting to be accepted, for whichever server goes on, and returns
// the gates to pass on to the next.
func (g *Gates) Hold() (held []HeldGate, goOn func(), err error) {
	g.mu.Lock()
	for pane, s := range g.open {
		fd, fdErr := socket.ListenerFile(s.socket.Listener)
		err = errors.Join(err, fdErr)
		held = append(held, HeldGate{Pane: pane, Path: s.socket.Path, Listener: fd})
	}
	if err != nil {
		g.mu.Unlock()
		return nil, nil, err
	}
	// Each that accepts lets go at its deadline, and then waits for the lock.
	g.letAccept(false)
	g.mu.Unlock()
	g.accepting.Lock()
	slices.SortFunc(held, func(a, b HeldGate) int { return int(a.Pane - b.Pane) })
	return held, func() {
		g.mu.Lock()
		g.letAccept(true)
		g.mu.Unlock()
		g.accepting.Unlock()
	}, nil
}

func (g *Gates) letAccept(on bool) {
	g.held = !on
	deadline := time.Time{}
	if g.held {
		deadline = time.Now()
	}
	for _, s := range g.open {
		_ = s.socket.Listener.SetDeadline(deadline)
	}
}

func (g *Gates) accept(ctx context.Context, s *gateServer) {
	var wait time.Duration
	for {
		g.accepting.RLock()
		c, err := s.socket.Listener.Accept()
		g.accepting.RUnlock()
		switch {
		case err == nil:
			wait = 0
			// Connecting costs more than most requests.
			if !s.requests.wait(ctx, 1) {
				_ = c.Close()
				return
			}
			g.wg.Go(func() { s.serve(ctx, c) })
			continue
		case ctx.Err() != nil:
			return
		case errors.Is(err, os.ErrDeadlineExceeded):
			wait = acceptRetry
		case passes(err):
			wait = min(max(2*wait, acceptRetry), time.Second)
		default:
			log.Printf("a gate fails: %v", err)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s *gateServer) close() {
	s.end()
	s.socket.Close()
}
