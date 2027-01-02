// Package remote carries the service to clients in other processes: Server
// bridges each connection to a local client, Client stands in for the service.
package remote

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/protocol"
)

// LocalClient is a client of the service in the server's process.
type LocalClient interface {
	Apply(domain.Command)
	Request(domain.Command) <-chan domain.Result
	Events() <-chan domain.Event
	Changed() <-chan struct{}
	TakeChanged() []domain.PaneID
	View(id domain.PaneID, top int) (domain.Grid, domain.PaneState, bool)
	State(id domain.PaneID) (domain.PaneState, bool)
	Text(id domain.PaneID, from, to domain.Place, lines bool) <-chan domain.History
	Search(id domain.PaneID, query string) <-chan domain.History
	// SetSilent says whether the client's machine has stopped answering.
	SetSilent(silent bool)
	Close()
}

const (
	defaultHelloTimeout = 5 * time.Second
	defaultDrainTimeout = 2 * time.Second
)

// Server accepts connections and gives each its own client of the service.
type Server struct {
	connect      func() LocalClient
	survey       func() (running []string, known bool)
	record       Record
	build        string
	release      string
	machine      domain.MachineID
	pingEvery    time.Duration
	helloTimeout time.Duration
	// drainTimeout lets connections pass on their last events on shutdown.
	drainTimeout time.Duration
	handOver     func(exe, release string, hold func() (goOn func())) error
	// accepting is held while the server is being handed over, one request at a time.
	accepting sync.Mutex

	mu       sync.Mutex
	listener net.Listener
	// held is set while accepting is, and ended closes once Serve accepts no more.
	held  *hold
	ended chan struct{}
	conns map[*protocol.Conn]bool
	// recorders names the clients that can profile themselves, and recordings
	// has those asked to, by the ID each will answer with.
	recorders  map[*protocol.Conn]string
	recordings map[uint64]recording
	nextRecord uint64
	closed     bool
	wg         sync.WaitGroup
}

// hold is one time that Serve accepts nobody. stopped closes once that is so, and over once it
// may go on.
type hold struct{ stopped, over chan struct{} }

// NewServer returns a server that lets in only clients of the same build. Any
// other may ask for a survey: what stopping the server would end. It tells all
// of them which machine it is on.
func NewServer(connect func() LocalClient, survey func() (running []string, known bool), record Record, build, release string, machine domain.MachineID) *Server {
	return &Server{
		connect:      connect,
		survey:       survey,
		record:       record,
		build:        build,
		release:      release,
		machine:      machine,
		pingEvery:    pingInterval(),
		helloTimeout: defaultHelloTimeout,
		drainTimeout: defaultDrainTimeout,
		conns:        make(map[*protocol.Conn]bool),
		recorders:    make(map[*protocol.Conn]string),
		recordings:   make(map[uint64]recording),
		ended:        make(chan struct{}),
	}
}

// OnHandOver sets, before Serve, what has a floe at exe, of a release, take this server's
// place. It returns only if that failed. Once nothing but handing over is left to do, it
// calls hold, and what that returns if the server goes on.
func (s *Server) OnHandOver(do func(exe, release string, hold func() (goOn func())) error) {
	s.handOver = do
}

func (s *Server) tryHandOver(exe, release string) error {
	if s.handOver == nil {
		return errors.New("this server cannot be handed over")
	}
	return s.handOver(exe, release, s.holdAccepting)
}

// holdAccepting leaves connections waiting to be accepted, for whichever server goes on.
func (s *Server) holdAccepting() (goOn func()) {
	s.accepting.Lock()
	h := &hold{stopped: make(chan struct{}), over: make(chan struct{})}
	s.mu.Lock()
	l, ok := s.listener.(interface{ SetDeadline(time.Time) error })
	s.held = h
	s.mu.Unlock()
	if ok {
		_ = l.SetDeadline(time.Now())
		// One that it was about to accept still comes in despite the deadline.
		select {
		case <-h.stopped:
		case <-s.ended:
		}
	}
	return func() {
		if ok {
			_ = l.SetDeadline(time.Time{})
		}
		s.mu.Lock()
		s.held = nil
		s.mu.Unlock()
		close(h.over)
		s.accepting.Unlock()
	}
}

// acceptRetry is how long Serve first waits after a failure that passes.
const acceptRetry = 5 * time.Millisecond

// passes reports whether a failure to accept a connection says nothing of
// the listener: the process or the system is out of something for now, or
// the client gave up first. Ending the server for one would end every
// program it runs.
func passes(err error) bool {
	for _, errno := range []syscall.Errno{syscall.EMFILE, syscall.ENFILE, syscall.ENOBUFS, syscall.ENOMEM, syscall.ECONNABORTED, syscall.EINTR} {
		if errors.Is(err, errno) {
			return true
		}
	}
	return false
}

// Serve accepts connections on l until ctx is done or l fails for good, then waits for
// the service to detach their clients, cutting stragglers after drainTimeout. It is for one call.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	defer s.shutdown()
	defer close(s.ended)
	s.mu.Lock()
	s.listener = l
	s.mu.Unlock()
	var wait time.Duration
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				s.mu.Lock()
				h := s.held
				s.mu.Unlock()
				if h != nil {
					close(h.stopped)
					<-h.over // as it is known who goes on
				}
				continue
			}
			if !passes(err) {
				return fmt.Errorf("accept: %w", err)
			}
			if wait == 0 {
				log.Printf("accepting connections: %v; trying again", err)
			}
			wait = min(max(2*wait, acceptRetry), time.Second)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(wait):
			}
			continue
		}
		wait = 0
		p := &pulse{every: s.pingEvery, pings: serverPings}
		conn := protocol.NewConn(hearing{c, p})
		if !s.track(conn) {
			_ = conn.Close()
			return nil
		}
		s.wg.Go(func() {
			defer s.untrack(conn)
			s.serve(conn, c, p)
		})
	}
}

func (s *Server) track(conn *protocol.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conns[conn] = true
	return true
}

func (s *Server) untrack(conn *protocol.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conns, conn)
	s.stopRecording(conn)
}

func (s *Server) shutdown() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()

	ended := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(ended)
	}()
	select {
	case <-ended:
		return
	case <-time.After(s.drainTimeout):
	}
	s.mu.Lock()
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.mu.Unlock()
	// One the service never detaches must not keep the server from exiting.
	select {
	case <-ended:
	case <-time.After(s.drainTimeout):
	}
}

func (s *Server) serve(conn *protocol.Conn, c net.Conn, p *pulse) {
	defer conn.Close()
	_ = c.SetReadDeadline(time.Now().Add(s.helloTimeout))
	if err := s.greet(conn); err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})

	client := s.connect()
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() {
		close(done)
		cancel()
		client.Close()
		_ = conn.Close()
		wg.Wait()
	}()
	wg.Go(func() { forwardEvents(conn, client) })
	screens := newScreens(conn, client)
	wg.Go(func() { screens.run(done) })
	p.changed = client.SetSilent
	pings := false
	// Sent from aside, so that a link too slow for it never holds up keys.
	pong := make(chan struct{}, 1)
	wg.Go(func() {
		for {
			select {
			case <-pong:
				_ = conn.Send(protocol.Pong{})
			case <-done:
				return
			}
		}
	})

	for {
		m, err := conn.Receive()
		if err != nil {
			return
		}
		switch m := m.(type) {
		case protocol.Ping:
			select {
			case pong <- struct{}{}:
			default:
			}
			if !pings {
				pings = true
				wg.Go(func() { p.run(done, nil) })
			}
		case protocol.Apply:
			client.Apply(m.Command)
		case protocol.CommandRequest:
			// Queue now to keep its place, but wait aside so later commands are
			// not held up.
			reply := client.Request(m.Command)
			wg.Go(func() {
				select {
				case r := <-reply:
					_ = conn.Send(protocol.CommandReply{ID: m.ID, Result: r})
				case <-done:
				}
			})
		case protocol.TextRequest:
			reply := client.Text(m.Pane, m.From, m.To, m.Lines)
			wg.Go(func() { sendHistory(conn, m.ID, reply, done) })
		case protocol.SearchRequest:
			// Begun here and not aside, as the last one to begin is what counts.
			reply := client.Search(m.Pane, m.Query)
			wg.Go(func() { sendHistory(conn, m.ID, reply, done) })
		case protocol.GridRequest, protocol.Seen:
			screens.asked.Push(m)
		case protocol.StateRequest:
			st, ok := client.State(m.Pane)
			err = conn.Send(protocol.StateReply{ID: m.ID, State: st, OK: ok})
		case protocol.CanRecord:
			s.canRecord(conn, m.Process)
		case protocol.Recorded:
			s.recorded(m.ID, m.Recording)
		case protocol.RecordRequest:
			wg.Go(func() { _ = conn.Send(protocol.RecordReply{ID: m.ID, Recordings: s.recordAll(ctx, m)}) })
		default:
			err = fmt.Errorf("unexpected %T", m)
		}
		if err != nil {
			return
		}
	}
}

func sendHistory(conn *protocol.Conn, id uint64, reply <-chan domain.History, done <-chan struct{}) {
	select {
	case h := <-reply:
		_ = conn.Send(protocol.HistoryReply{ID: id, History: h})
	case <-done:
	}
}

func (s *Server) greet(conn *protocol.Conn) error {
	m, err := conn.Receive()
	if err != nil {
		return err
	}
	hello, ok := m.(protocol.Hello)
	if hello.Survey {
		running, known := s.survey()
		if err := conn.Send(protocol.Welcome{Release: s.release, Machine: s.machine, Surveyed: known, Running: running}); err != nil {
			return err
		}
		return errSurveyed
	}
	if hello.HandOver != "" {
		err := s.tryHandOver(hello.HandOver, hello.Release)
		return cmp.Or(conn.Send(protocol.Welcome{Err: err.Error(), Release: s.release, Machine: s.machine}), err)
	}
	var refusal string
	switch {
	case !ok:
		refusal = fmt.Sprintf("expected a hello, got %T", m)
	case hello.Version != protocol.Version, hello.Build != s.build:
		refusal = ErrOtherBuild.Error()
	}
	if err := conn.Send(protocol.Welcome{Err: refusal, Release: s.release, Machine: s.machine, Now: time.Now()}); err != nil {
		return err
	}
	if refusal != "" {
		return errors.New(refusal)
	}
	return nil
}

// forwardEvents closes the connection after Detached, the last event.
func forwardEvents(conn *protocol.Conn, client LocalClient) {
	for ev := range client.Events() {
		if err := conn.Send(protocol.Event{Event: ev}); err != nil {
			_ = conn.Close()
			return
		}
	}
	_ = conn.Close()
}

// errSurveyed ends a connection that was only for a survey.
var errSurveyed = errors.New("surveyed")

// ErrOtherBuild refuses a client from another build. Dial wraps it in an
// *OtherBuildError.
var ErrOtherBuild = errors.New("the floe server is running a different build")

// OtherBuildError is returned by Dial when the server is a different build.
type OtherBuildError struct {
	Release string // the server's version
}

func (e *OtherBuildError) Error() string {
	return fmt.Sprintf("%v (%s)", ErrOtherBuild, e.Release)
}

// Is makes errors.Is(err, ErrOtherBuild) true.
func (e *OtherBuildError) Is(target error) bool { return target == ErrOtherBuild }
