package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/protocol"
)

type fakeLocal struct {
	applied chan domain.Command
	replies chan chan<- domain.Result
	events  chan domain.Event
	changed chan struct{}
	closed  chan struct{}
	// outdated is what TakeChanged returns next, grids how many screens were
	// fetched, and onGrid runs as one is.
	outdated chan domain.PaneID
	grids    atomic.Int32
	onGrid   func()
	// text is on the screen of pane 1, or else how far it is scrolled up.
	text atomic.Value
	gone atomic.Bool
	// silent has what SetSilent was told.
	silent chan bool

	// asked has what was asked of the history, to answer on histories.
	asked     chan string
	histories chan chan<- domain.History

	detachOnce, closeOnce sync.Once
}

func newFakeLocal() *fakeLocal {
	return &fakeLocal{
		applied: make(chan domain.Command, 64),
		replies: make(chan chan<- domain.Result, 64),
		events:  make(chan domain.Event, 64),
		changed: make(chan struct{}, 1),
		closed:  make(chan struct{}),

		outdated: make(chan domain.PaneID, 1),
		silent:   make(chan bool, 64),

		asked:     make(chan string, 64),
		histories: make(chan chan<- domain.History, 64),
	}
}

func (f *fakeLocal) Apply(cmd domain.Command) { f.applied <- cmd }

// Request leaves the test to answer through f.replies.
func (f *fakeLocal) Request(cmd domain.Command) <-chan domain.Result {
	reply := make(chan domain.Result, 1)
	f.applied <- cmd
	f.replies <- reply
	return reply
}

func (f *fakeLocal) Events() <-chan domain.Event { return f.events }
func (f *fakeLocal) Changed() <-chan struct{}    { return f.changed }
func (f *fakeLocal) emit(ev domain.Event)        { f.events <- ev }

func (f *fakeLocal) TakeChanged() []domain.PaneID { return []domain.PaneID{<-f.outdated} }

func (f *fakeLocal) SetSilent(silent bool) { f.silent <- silent }

func (f *fakeLocal) show(text string) {
	f.text.Store(text)
	f.change(1)
}

func (f *fakeLocal) change(id domain.PaneID) {
	f.outdated <- id
	f.changed <- struct{}{}
}

func (f *fakeLocal) detach(err error) {
	f.detachOnce.Do(func() {
		f.events <- domain.Detached{Err: err}
		close(f.events)
	})
}

func (f *fakeLocal) Close() {
	f.detach(nil)
	f.closeOnce.Do(func() { close(f.closed) })
}

func (f *fakeLocal) State(id domain.PaneID) (domain.PaneState, bool) {
	if id != 1 {
		return domain.PaneState{}, false
	}
	return domain.PaneState{Scrollback: 42, Mouse: domain.MouseReportClicks}, true
}

func (f *fakeLocal) View(id domain.PaneID, top int) (domain.Grid, domain.PaneState, bool) {
	if id != 1 || f.gone.Load() {
		return domain.Grid{}, domain.PaneState{}, false
	}
	f.grids.Add(1)
	if f.onGrid != nil {
		f.onGrid()
	}
	state, _ := f.State(id)
	text, ok := f.text.Load().(string)
	if !ok {
		text = string(rune('0' + top))
	}
	return domain.Grid{
		Size:  domain.Size{W: 1, H: 1},
		Cells: []domain.Cell{{Content: text, Width: 1}},
	}, state, true
}

// Text leaves the test to answer through f.histories.
func (f *fakeLocal) Text(id domain.PaneID, from, to domain.Place, lines bool) <-chan domain.History {
	reply := make(chan domain.History, 1)
	f.asked <- fmt.Sprint("text ", id, from, to, lines)
	f.histories <- reply
	return reply
}

// Search answers as Text does.
func (f *fakeLocal) Search(id domain.PaneID, query string) <-chan domain.History {
	reply := make(chan domain.History, 1)
	f.asked <- fmt.Sprint("search ", id, " ", query)
	f.histories <- reply
	return reply
}

type rig struct {
	t      *testing.T
	path   string
	server *Server
	cancel context.CancelFunc
	served chan error
	locals chan *fakeLocal
}

func newRig(t *testing.T, build string, opts ...func(*Server)) *rig {
	t.Helper()
	// Socket paths are short on macOS, so avoid the long t.TempDir.
	dir, err := os.MkdirTemp("", "floe")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	r := &rig{t: t, path: filepath.Join(dir, "s"), served: make(chan error, 1), locals: make(chan *fakeLocal, 8)}
	l, err := net.Listen("unix", r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.server = NewServer(func() LocalClient {
		f := newFakeLocal()
		r.locals <- f
		return f
	}, func() ([]string, bool) { return []string{"1:1  vim"}, true }, fakeRecord("server"), build, "v9.9.9", "machine-1")
	r.server.drainTimeout = 100 * time.Millisecond
	for _, opt := range opts {
		opt(r.server)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() { r.served <- r.server.Serve(ctx, l) }()
	t.Cleanup(r.stop)
	return r
}

func (r *rig) stop() {
	r.cancel()
	select {
	case err := <-r.served:
		if err != nil {
			r.t.Errorf("serve: %v", err)
		}
		r.served <- nil
	case <-time.After(5 * time.Second):
		r.t.Fatal("server did not stop")
	}
}

func (r *rig) dialConn() net.Conn {
	r.t.Helper()
	c, err := net.Dial("unix", r.path)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *rig) attach() (*Client, *fakeLocal) {
	r.t.Helper()
	c, err := Dial(r.dialConn(), "build-1")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(c.Close)
	select {
	case f := <-r.locals:
		return c, f
	case <-time.After(5 * time.Second):
		r.t.Fatal("server never connected the client")
		return nil, nil
	}
}

func next[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v, ok := <-ch:
		if !ok {
			t.Fatal("channel closed")
		}
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
	var zero T
	return zero
}

func closedSoon[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected the channel to be closed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("channel never closed")
	}
}

func TestClientTalksToTheServiceThroughTheServer(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()

	c.Apply(domain.AttachSession{Name: "work"})
	c.Apply(domain.SendKey{Key: domain.Key{Code: 'x', Text: "x"}})
	if got := next(t, f.applied); got != (domain.AttachSession{Name: "work"}) {
		t.Fatalf("first command = %#v", got)
	}
	if got := next(t, f.applied); got != (domain.SendKey{Key: domain.Key{Code: 'x', Text: "x"}}) {
		t.Fatalf("second command = %#v", got)
	}

	f.emit(domain.ClipboardSet{Text: "hi"})
	if got := next(t, c.Events()); got != (domain.ClipboardSet{Text: "hi"}) {
		t.Fatalf("event = %#v", got)
	}

	g, ok := c.Grid(1, 3)
	if !ok || g.At(0, 0).Content != "3" {
		t.Fatalf("grid = %#v, %v", g, ok)
	}
	f.change(1)
	next(t, c.Changed())
	if _, ok := c.Grid(2, 0); ok {
		t.Fatal("grid of a missing pane should not be ok")
	}
	st, ok := c.State(1)
	if !ok || st.Scrollback != 42 || st.Mouse != domain.MouseReportClicks {
		t.Fatalf("state = %#v, %v", st, ok)
	}
}

func TestRequestsKeepTheirPlaceAndGetTheirResult(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()

	c.Apply(domain.Tidy{})
	result := c.Request(domain.RenameSession{Name: "work"})
	c.Apply(domain.CycleFocus{Delta: 1})
	// The commands arrive in order, and the one after the request is not
	// held up while the request waits for its result.
	for _, want := range []domain.Command{domain.Tidy{}, domain.RenameSession{Name: "work"}, domain.CycleFocus{Delta: 1}} {
		if got := next(t, f.applied); got != want {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}

	next(t, f.replies) <- domain.Result{Err: domain.ErrSessionExists}
	if got := next(t, result); got.Err == nil || got.Err.Error() != domain.ErrSessionExists.Error() {
		t.Fatalf("result = %#v, want the error's text", got)
	}
}

func TestRequestsGetAnAnswerWhenTheServerIsLost(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	result := c.Request(domain.Tidy{})
	next(t, f.replies) // the service has it, but never answers
	r.stop()
	if got := next(t, result); !errors.Is(got.Err, ErrLostServer) {
		t.Fatalf("result = %#v, want ErrLostServer", got)
	}
	if got := next(t, c.Request(domain.Tidy{})); !errors.Is(got.Err, ErrLostServer) {
		t.Fatalf("a request after the loss = %#v, want ErrLostServer", got)
	}
}

func TestTextComesOnceTheServiceHasIt(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	from, to := domain.Place{Line: 3, X: 1}, domain.Place{Line: 9, X: 2}
	first, second := c.Text(1, from, to, true), c.Text(2, from, to, false)
	if got := next(t, f.asked); got != "text 1 {3 1} {9 2} true" {
		t.Fatalf("asked for %s", got)
	}
	slow := next(t, f.histories)
	next(t, f.histories) <- domain.History{Err: domain.ErrPaneGone}
	if got := next(t, second); !errors.Is(got.Err, domain.ErrPaneGone) {
		t.Errorf("got %+v, want ErrPaneGone", got)
	}
	slow <- domain.History{Text: "宽 text"}
	if got := next(t, first); got.Text != "宽 text" || got.Err != nil {
		t.Errorf("got %+v", got)
	}

	lost := c.Text(1, from, to, false)
	next(t, f.histories) // the service has it, but never answers
	r.stop()
	if got := next(t, lost); !errors.Is(got.Err, ErrLostServer) {
		t.Errorf("got %+v, want ErrLostServer", got)
	}
	if got := next(t, c.Text(1, from, to, false)); !errors.Is(got.Err, ErrLostServer) {
		t.Errorf("after the loss got %+v, want ErrLostServer", got)
	}
}

func TestSearchesReachTheServiceInOrder(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	var replies []<-chan domain.History
	for _, query := range []string{"e", "er", "err"} {
		replies = append(replies, c.Search(1, query))
	}
	want := domain.History{Matches: []domain.Match{{Line: 7, From: 1, To: 3}, {Line: 900, From: 0, To: 2}}, More: true}
	for i, asked := range []string{"search 1 e", "search 1 er", "search 1 err"} {
		if got := next(t, f.asked); got != asked {
			t.Fatalf("asked for %q, want %q", got, asked)
		}
		if i < 2 {
			next(t, f.histories) <- domain.History{Err: domain.ErrSearchReplaced}
		} else {
			next(t, f.histories) <- want
		}
	}
	for _, reply := range replies[:2] {
		if got := next(t, reply); !errors.Is(got.Err, domain.ErrSearchReplaced) {
			t.Errorf("got %+v, want ErrSearchReplaced", got)
		}
	}
	if got := next(t, replies[2]); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestClientsAreServedSideBySide(t *testing.T) {
	r := newRig(t, "build-1")
	a, fa := r.attach()
	b, fb := r.attach()
	a.Apply(domain.Tidy{})
	b.Apply(domain.CycleFocus{Delta: 1})
	if got := next(t, fa.applied); got != (domain.Tidy{}) {
		t.Fatalf("a's command = %#v", got)
	}
	if got := next(t, fb.applied); got != (domain.CycleFocus{Delta: 1}) {
		t.Fatalf("b's command = %#v", got)
	}
}

func TestCloseSendsWhatIsQueuedThenDisconnects(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	for i := range 20 {
		c.Apply(domain.CycleFocus{Delta: i})
	}
	c.Close()
	for i := range 20 {
		if got := next(t, f.applied); got != (domain.CycleFocus{Delta: i}) {
			t.Fatalf("command %d = %#v", i, got)
		}
	}
	closedSoon(t, f.closed)

	// Closed by its owner, it need not say so: the events just end.
	closedSoon(t, c.Events())
	if _, ok := c.Grid(1, 0); ok {
		t.Fatal("a closed client should not get grids")
	}
}

func TestDetachedFromTheServiceReachesTheClient(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	f.detach(errors.New("shell would not start"))
	ev := next(t, c.Events())
	if d, ok := ev.(domain.Detached); !ok || d.Err == nil || d.Err.Error() != "shell would not start" {
		t.Fatalf("event = %#v", ev)
	}
	closedSoon(t, c.Events())
	closedSoon(t, f.closed)
}

// endedServer is a connection to a server that said that it ended and is gone: all that it
// said can still be read, and nothing be written after the greeting.
type endedServer struct {
	welcome, detached *bytes.Reader
	refused           chan struct{} // closed once a write was
	closed            chan struct{} // closed once Close was called
	mayClose          chan struct{} // Close returns once this is closed
	refuse, end       sync.Once
}

func newEndedServer(t *testing.T) *endedServer {
	t.Helper()
	var said recorded
	server := protocol.NewConn(&said)
	if err := server.Send(protocol.Welcome{}); err != nil {
		t.Fatal(err)
	}
	welcome := bytes.Clone(said.Bytes())
	if err := server.Send(protocol.Event{Event: domain.Detached{}}); err != nil {
		t.Fatal(err)
	}
	return &endedServer{
		welcome: bytes.NewReader(welcome), detached: bytes.NewReader(said.Bytes()[len(welcome):]),
		refused: make(chan struct{}), closed: make(chan struct{}), mayClose: make(chan struct{}),
	}
}

type recorded struct{ bytes.Buffer }

func (*recorded) Close() error { return nil }

func (c *endedServer) Write(b []byte) (int, error) {
	if c.welcome.Len() > 0 {
		return len(b), nil
	}
	c.refuse.Do(func() { close(c.refused) })
	return 0, syscall.EPIPE
}

func (c *endedServer) Read(b []byte) (int, error) {
	if c.welcome.Len() > 0 {
		return c.welcome.Read(b)
	}
	<-c.refused
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	case <-time.After(50 * time.Millisecond): // for whoever would close it over the refusal
	}
	return c.detached.Read(b)
}

func (c *endedServer) Close() error {
	c.end.Do(func() { close(c.closed) })
	<-c.mayClose
	return nil
}

func TestAServerThatEndsIsNotLostToAClientThatStillWritesToIt(t *testing.T) {
	conn := newEndedServer(t)
	close(conn.mayClose)
	c, err := Dial(conn, "build-1")
	if err != nil {
		t.Fatal(err)
	}
	c.Apply(domain.Watch{})
	if d, ok := next(t, c.Events()).(domain.Detached); !ok || d.Err != nil {
		t.Fatalf("event = %#v, want Detached without an error", d)
	}
}

// Closing the connection can take a while, as ssh has to end.
func TestAServerThatEndedDoesNotCountAsConnectedWhileTheConnectionCloses(t *testing.T) {
	conn := newEndedServer(t)
	defer close(conn.mayClose)
	c, err := Dial(conn, "build-1")
	if err != nil {
		t.Fatal(err)
	}
	c.Apply(domain.Watch{})
	next(t, c.Events())
	if c.Connected() {
		t.Fatal("it is connected to a server that ended")
	}
}

func TestLosingTheServerDetachesWithAnError(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	r.stop()
	closedSoon(t, f.closed)
	var last domain.Event
	for ev := range c.Events() {
		last = ev
	}
	if d, ok := last.(domain.Detached); !ok || !errors.Is(d.Err, ErrLostServer) {
		t.Fatalf("last event = %#v, want Detached with ErrLostServer", last)
	}
}

func TestServerRefusesOtherBuilds(t *testing.T) {
	r := newRig(t, "build-1")
	_, err := Dial(r.dialConn(), "build-2")
	var other *OtherBuildError
	if !errors.Is(err, ErrOtherBuild) || !errors.As(err, &other) || other.Release != "v9.9.9" {
		t.Fatalf("err = %v, want an OtherBuildError naming v9.9.9", err)
	}
	select {
	case <-r.locals:
		t.Fatal("a refused client must not reach the service")
	default:
	}
}

func TestServerTellsAnyBuildWhatItRuns(t *testing.T) {
	r := newRig(t, "build-1")
	found, err := Survey(r.dialConn())
	if want := (Surveyed{Release: "v9.9.9", Running: []string{"1:1  vim"}, Known: true}); err != nil || !reflect.DeepEqual(found, want) {
		t.Fatalf("survey = %+v, %v", found, err)
	}
}

// Whoever connects while the server is being handed over is served by whichever goes on.
func TestAServerIsHandedOverOnceAtATimeWhileOthersWait(t *testing.T) {
	t.Parallel()
	asked, answer := make(chan string), make(chan error)
	r := newRig(t, "build-1", func(s *Server) {
		s.OnHandOver(func(exe, release string, hold func() func()) error {
			defer hold()()
			asked <- exe + " " + release
			return <-answer
		})
	})
	results := make(chan error, 2)
	for range 2 {
		conn := r.dialConn()
		go func() { results <- HandOver(conn, "/new/floe", "v10.0.0") }()
	}
	if got := next(t, asked); got != "/new/floe v10.0.0" {
		t.Errorf("asked for %q", got)
	}
	dialed := make(chan error, 1)
	conn := r.dialConn()
	go func() {
		c, err := Dial(conn, "build-1")
		if err == nil {
			c.Close()
		}
		dialed <- err
	}()
	select {
	case <-asked:
		t.Error("two were at it at once")
	case err := <-dialed:
		t.Errorf("one was served meanwhile: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	for range 2 {
		answer <- errors.New("it is too old")
		if err := next(t, results); err == nil || !strings.Contains(err.Error(), "it is too old") {
			t.Errorf("got %v", err)
		}
		select {
		case <-asked:
		case err := <-dialed:
			if err != nil {
				t.Errorf("who waited was not served: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("neither the second one nor who waited had its turn")
		}
	}
}

// A server that is replaced has no time for a word, and one from before there was this
// says only that the client is of another build.
func TestAServerThatHandsOverIsJustGone(t *testing.T) {
	t.Parallel()
	here, there := net.Pipe()
	go func() {
		_, _ = protocol.NewConn(there).Receive()
		_ = there.Close()
	}()
	if err := HandOver(here, "/new/floe", "v10.0.0"); err != nil {
		t.Errorf("got %v", err)
	}
	if err := HandOver(newRig(t, "build-1").dialConn(), "/new/floe", "v10.0.0"); err == nil {
		t.Error("a server that cannot be handed over was")
	}
}

func TestServerDropsConnectionsThatNeverSayHello(t *testing.T) {
	r := newRig(t, "build-1", func(s *Server) { s.helloTimeout = 50 * time.Millisecond })
	conn := r.dialConn()
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read = %v, want the server to hang up", err)
	}
}

func TestStoppingLetsClientsHearTheyAreDetached(t *testing.T) {
	r := newRig(t, "build-1", func(s *Server) { s.drainTimeout = 5 * time.Second })
	c, f := r.attach()
	r.cancel()
	// The service detaches every client a moment after the server stops.
	time.Sleep(50 * time.Millisecond)
	f.detach(nil)
	ev := next(t, c.Events())
	if d, ok := ev.(domain.Detached); !ok || d.Err != nil {
		t.Fatalf("event = %#v, want a clean Detached", ev)
	}
}

// stuckClient is one the service never detaches.
type stuckClient struct{ *fakeLocal }

func (stuckClient) Close() {}

func TestStoppingDoesNotWaitForeverForAClientTheServiceForgot(t *testing.T) {
	r := newRig(t, "build-1", func(s *Server) {
		connect := s.connect
		s.connect = func() LocalClient { return stuckClient{connect().(*fakeLocal)} }
	})
	r.attach()
	r.stop()
}

func shows(t *testing.T, c *Client, top int, want string) {
	t.Helper()
	if g, ok := c.Grid(1, top); !ok || g.At(0, 0).Content != want {
		t.Fatalf("grid = %#v, %v, want %q", g, ok, want)
	}
}

func TestChangesReachAScreenWithoutAskingForThem(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	shows(t, c, 0, "0")

	f.show("a")
	next(t, c.Changed())
	// The server is stuck, so this would never return if it asked.
	stuck := make(chan struct{})
	f.onGrid = func() { <-stuck }
	defer close(stuck)
	shows(t, c, 0, "a")
	shows(t, c, 0, "a")
	if st, ok := c.State(1); !ok || st.Scrollback != 42 {
		t.Fatalf("state = %+v, %v", st, ok)
	}
}

func TestAScrolledScreenIsAnotherScreen(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	shows(t, c, 0, "0")
	shows(t, c, 3, "3")
	f.change(1)
	next(t, c.Changed())
	shows(t, c, 3, "3")
}

func TestAFloodDoesNotRunAheadOfTheClient(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	shows(t, c, 0, "0")
	before := f.grids.Load()
	flood := func() {
		for end := time.Now().Add(4 * maxUnseen * updateGap); time.Now().Before(end); time.Sleep(100 * time.Microsecond) {
			f.show("b")
		}
	}
	flood()
	if n := f.grids.Load() - before; n != maxUnseen {
		t.Fatalf("sent %d updates to a client that looked at none, want %d", n, maxUnseen)
	}

	// Once it looks it catches up, in one go.
	f.show("z")
	shows(t, c, 0, "b")
	for {
		next(t, c.Changed())
		if g, _ := c.Grid(1, 0); g.At(0, 0).Content == "z" {
			break
		}
	}
	if n := f.grids.Load() - before; n > maxUnseen+1 {
		t.Fatalf("sent %d updates, want just one more", n)
	}
}

func TestAClosedPanesScreenIsGone(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	shows(t, c, 0, "0")
	f.gone.Store(true)
	f.change(1)
	next(t, c.Changed())
	if g, ok := c.Grid(1, 0); ok {
		t.Fatalf("a closed pane still shows %+v", g)
	}
}

func TestALateSeenDoesNotHoldUpdatesBack(t *testing.T) {
	s := newScreens(nil, nil)
	s.views[1] = &view{sent: 9, seen: 9}
	s.take(protocol.Seen{Pane: 1, Seq: 2})
	if v := s.views[1]; v.seen != 9 {
		t.Fatalf("seen up to %d, want still 9", v.seen)
	}
}

func TestASlowUIGetsTheNewestLayoutWithoutTheBacklog(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()

	layout := func(session domain.SessionID, n int) domain.Event {
		return domain.LayoutChanged{Snapshot: domain.Snapshot{Session: session, Name: fmt.Sprint(n)}}
	}
	sessions := func(n int) domain.Event {
		return domain.SessionsChanged{Sessions: []domain.SessionInfo{{ID: 1, Windows: n}}}
	}
	copied := domain.ClipboardSet{Text: "copied"}

	// The UI reads nothing until the server has sent everything, so the
	// client holds the whole burst.
	var sent []domain.Event
	emit := func(ev domain.Event) {
		sent = append(sent, ev)
		f.emit(ev)
	}
	emit(sessions(0))
	for n := 1; n <= 50; n++ {
		emit(layout(1, n))
		emit(sessions(n))
		if n == 25 {
			emit(layout(2, n))
			emit(copied)
		}
	}
	f.detach(nil)
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the client never read the whole burst")
	}

	// One event, most often the first, was already on its way to the UI; after
	// it come only the newest layout of each session and the newest session
	// list, and what says something on its own, each where it was sent.
	want := []domain.Event{layout(2, 25), copied, layout(1, 50), sessions(50), domain.Detached{}}

	var got []domain.Event
	for ev := range c.Events() {
		got = append(got, ev)
	}
	if len(got) == 0 || !slices.ContainsFunc(sent, func(ev domain.Event) bool { return reflect.DeepEqual(ev, got[0]) }) {
		t.Fatalf("the UI got first what was never sent: %v", got)
	}
	want = slices.DeleteFunc(want, func(ev domain.Event) bool { return reflect.DeepEqual(ev, got[0]) })
	if !reflect.DeepEqual(got[1:], want) {
		t.Fatalf("after %v the UI got\n%v\nwant\n%v", got[0], got[1:], want)
	}
}

// A script can pipe the steps of agents into something that never reads them.
func TestAClientThatIsNotReadKeepsOnlySoManySteps(t *testing.T) {
	r := newRig(t, "build-1")
	c, f := r.attach()
	for range domain.MaxStepsQueued + 100 {
		f.emit(domain.AgentStep{What: domain.StepToolStarted})
	}
	f.detach(nil)
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the client never read them all")
	}
	steps := 0
	var last domain.AgentStep
	for ev := range c.Events() {
		if s, ok := ev.(domain.AgentStep); ok {
			steps, last = steps+1, s
		}
	}
	// One was on its way already, and the gap comes on top.
	if steps > domain.MaxStepsQueued+2 || last.What != domain.StepsLost {
		t.Errorf("kept %d steps, the last %+v", steps, last)
	}
}

// failsFirst is a listener whose first calls to Accept fail.
type failsFirst struct {
	net.Listener
	errs chan error
}

func (l failsFirst) Accept() (net.Conn, error) {
	select {
	case err := <-l.errs:
		return nil, err
	default:
		return l.Listener.Accept()
	}
}

// Running out of file descriptors for a moment, as when many windows open at
// once, is no reason to stop serving: the server would end and take every
// program with it.
func TestAServerOutOfDescriptorsForAMomentGoesOnServing(t *testing.T) {
	dir, err := os.MkdirTemp("", "floe")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	errs <- &net.OpError{Op: "accept", Net: "unix", Err: os.NewSyscallError("accept", syscall.EMFILE)}
	errs <- &net.OpError{Op: "accept", Net: "unix", Err: os.NewSyscallError("accept", syscall.ECONNABORTED)}
	server := NewServer(func() LocalClient { return newFakeLocal() },
		func() ([]string, bool) { return nil, true }, fakeRecord("server"), "build-1", "v9.9.9", "machine-1")
	server.drainTimeout = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- server.Serve(ctx, failsFirst{l, errs}) }()

	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	dialed := make(chan error, 1)
	go func() {
		c, err := Dial(conn, "build-1")
		if err == nil {
			c.Close()
		}
		dialed <- err
	}()
	select {
	case err := <-dialed:
		if err != nil {
			t.Fatalf("a client after the failures: %v", err)
		}
	case err := <-served:
		_ = conn.Close()
		t.Fatalf("the server stopped serving: %v", err)
	}
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestLinesNoLongerKeptAreNotFetchedOneByOne(t *testing.T) {
	kept := screen{top: 5, state: domain.PaneState{Dropped: 9, Scrollback: 100}}
	for top, want := range map[int]bool{5: true, 7: true, 9: true, 10: false, 109: false, domain.Live: false} {
		if got := kept.isFrom(top); got != want {
			t.Errorf("line %d: %v, want %v", top, got, want)
		}
	}
}

// lateListener accepts what it is given, whatever deadline it has, as a real one does if it
// was about to accept when that was set.
type lateListener struct {
	net.Listener
	came     chan any
	deadline chan time.Time
}

func (l *lateListener) Accept() (net.Conn, error) {
	switch v := (<-l.came).(type) {
	case net.Conn:
		return v, nil
	case error:
		return nil, v
	}
	return nil, net.ErrClosed
}

func (l *lateListener) Close() error { return nil }

func (l *lateListener) SetDeadline(t time.Time) error { l.deadline <- t; return nil }

func TestHoldingLastsUntilNothingMoreIsAccepted(t *testing.T) {
	t.Parallel()
	s := NewServer(nil, nil, nil, "build-1", "v1", "")
	l := &lateListener{came: make(chan any), deadline: make(chan time.Time, 4)}
	ended := make(chan error, 1)
	go func() { ended <- s.Serve(t.Context(), l) }()
	for range 2 { // as it can be held again
		until(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.listener != nil })
		held := make(chan func(), 1)
		go func() { held <- s.holdAccepting() }()
		next(t, l.deadline)
		here, there := net.Pipe()
		here.Close()
		l.came <- there // which it was about to accept
		select {
		case <-held:
			t.Fatal("it holds while a connection can still be accepted")
		case <-time.After(50 * time.Millisecond):
		}
		l.came <- os.ErrDeadlineExceeded
		next(t, held)()
		next(t, l.deadline)
	}
	// One that has ended accepts nothing either.
	l.came <- net.ErrClosed
	next(t, ended)
	held := make(chan func(), 1)
	go func() { held <- s.holdAccepting() }()
	next(t, held)()
}
