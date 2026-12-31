package service

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// slowToEnd is a host whose programs end when the test says so, some time after they were
// told to, as those do that take their time over a hangup.
type slowToEnd struct {
	*fakeHost
	ending []domain.PaneID
}

func (h *slowToEnd) Kill(id domain.PaneID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.sizes[id]; ok && !slices.Contains(h.ending, id) {
		h.ending = append(h.ending, id)
	}
}

// end has one of the programs end that were told to.
func (h *slowToEnd) end(newest bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.ending) == 0 {
		return
	}
	i := 0
	if newest {
		i = len(h.ending) - 1
	}
	id := h.ending[i]
	h.ending = slices.Delete(h.ending, i, i+1)
	delete(h.sizes, id)
	h.exited <- domain.PaneExit{Pane: id}
}

func (h *slowToEnd) live() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sizes)
}

// serverWorld has two terminals, of which one reads what it is told only at the end, and
// a script. Each session has one window, so there are as many as programs that run.
type serverWorld struct {
	t      *testing.T
	h      *harness
	host   *slowToEnd
	script *Client
	fast   *testClient
	slow   *testClient
	left   bool
}

func newServerWorld(t *testing.T) *serverWorld {
	host := &slowToEnd{fakeHost: newFakeHost()}
	h := startOn(t, host)
	w := &serverWorld{t: t, h: h, host: host, script: h.svc.Connect()}
	w.fast, w.slow = w.attach(), w.attach()
	w.ask(domain.CreateSession{Detached: true})
	return w
}

func startOn(t *testing.T, host *slowToEnd) *harness {
	h := startWith(t, newFakeHost(), Options{})
	h.cancel()
	if err := h.stopped(); err == nil {
		t.Fatal("the harness's own service should have been stopped")
	}
	again := &harness{t: t, host: host.fakeHost, clock: h.clock, errc: make(chan error, 1)}
	again.svc = New(host, Options{Title: "sh", Now: h.clock.Now, After: h.clock.After})
	go func() { again.errc <- again.svc.Run(t.Context()) }()
	return again
}

func (w *serverWorld) attach() *testClient {
	c := w.h.connect()
	c.apply(domain.SetArea{Size: domain.Size{W: 80, H: 24}})
	c.apply(domain.AttachSession{})
	return c
}

// ask returns once all that came before it was dealt with.
func (w *serverWorld) ask(cmd domain.Command) domain.Result {
	w.t.Helper()
	for len(w.host.exited) > 0 {
		time.Sleep(time.Microsecond)
	}
	return result(w.t, w.script.Request(cmd))
}

var serverSteps = []struct {
	name string
	do   func(w *serverWorld)
}{
	{"fast cycles", func(w *serverWorld) { w.fast.apply(domain.CycleSession{Delta: 1}) }},
	{"slow cycles", func(w *serverWorld) { w.slow.apply(domain.CycleSession{Delta: 1}) }},
	{"fast kills its session", func(w *serverWorld) { w.fast.apply(domain.KillSession{}) }},
	{"slow kills its session", func(w *serverWorld) { w.slow.apply(domain.KillSession{}) }},
	{"fast makes a session", func(w *serverWorld) { w.fast.apply(domain.CreateSession{}) }},
	{"the first told to ends", func(w *serverWorld) { w.host.end(false) }},
	{"the last told to ends", func(w *serverWorld) { w.host.end(true) }},
	{"slow leaves", func(w *serverWorld) { w.slow.c.Close(); w.left = true }},
}

// settled lets all that was told to end do so, and says what is wrong then.
func (w *serverWorld) settled() string {
	for {
		w.ask(domain.ListSessions{})
		w.host.mu.Lock()
		left := len(w.host.ending)
		w.host.mu.Unlock()
		if left == 0 {
			break
		}
		w.host.end(false)
	}
	list := w.ask(domain.ListSessions{})
	live := w.host.live()
	if live == 0 {
		if !errors.Is(list.Err, errStopped) {
			return "the server runs on without a session"
		}
		if err := w.h.stopped(); err != nil {
			return "the server stopped with an error"
		}
	} else if len(list.Sessions) != live {
		return "there are not as many sessions as programs"
	}
	if wrong := w.shows(w.fast, list.Sessions); wrong != "" {
		return "the fast client " + wrong
	}
	if w.left {
		return ""
	}
	if wrong := w.shows(w.slow, list.Sessions); wrong != "" {
		return "the slow client " + wrong
	}
	return ""
}

// shows reads all that a client was told, and compares the last of it with the sessions.
func (w *serverWorld) shows(c *testClient, sessions []domain.SessionInfo) string {
	last := domain.SwitchSession{ID: 1 << 30} // fails, which marks the end
	c.apply(last)
	var layout domain.Snapshot
	for {
		switch ev := c.next().(type) {
		case domain.LayoutChanged:
			layout = ev.Snapshot
		case domain.Detached:
			if len(sessions) > 0 {
				return "is detached though there are sessions"
			}
			return ""
		case domain.CommandFailed:
			if ev.Command != last {
				continue
			}
			i := slices.IndexFunc(sessions, func(s domain.SessionInfo) bool { return s.ID == layout.Session })
			switch {
			case len(sessions) == 0:
				return "is not detached though there is no session"
			case i < 0:
				return "shows a session that has ended"
			case c.sessions.Current != layout.Session:
				return "is told of one session and shown another"
			case !slices.Equal(c.sessions.Sessions, sessions):
				return "has an old list of sessions"
			case len(layout.Windows) != sessions[i].Windows:
				return "has an old layout"
			}
			return ""
		}
	}
}

// Whatever sessions end while clients go from one to another, in the end each client shows
// one that is there, and the server stops if none is.
func TestSessionsMayEndWhileClientsSwitch(t *testing.T) {
	t.Parallel()
	longest := 3
	if os.Getenv("FLOE_ORDERS") != "" {
		longest = 5
	}
	count, first, orders := map[string]int{}, map[string]string{}, 0
	for n := range longest + 1 {
		total := 1
		for range n {
			total *= len(serverSteps)
		}
		for order := range total {
			w := newServerWorld(t)
			var names []string
			for range n {
				step := serverSteps[order%len(serverSteps)]
				order /= len(serverSteps)
				names = append(names, step.name)
				step.do(w)
				w.ask(domain.ListSessions{})
			}
			orders++
			if wrong := w.settled(); wrong != "" {
				if count[wrong]++; count[wrong] == 1 {
					first[wrong] = strings.Join(names, ", then ")
				}
			}
			w.fast.c.Close()
			w.slow.c.Close()
		}
	}
	for wrong, n := range count {
		t.Errorf("%s in %d of %d orders, such as: %s", wrong, n, orders, first[wrong])
	}
	t.Log(fmt.Sprint(orders, " orders"))
}
