package remote

import (
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
)

// gatesWorld knows which windows there are, whose gates have to work, and whose not.
type gatesWorld struct {
	*gated
	now   *Gates
	next  domain.PaneID
	paths map[domain.PaneID]string
	over  []string
	// talks are connections that go on, by window, and cut those that have to have ended.
	talks map[domain.PaneID][]*caller
	cut   []*caller
}

var gateSteps = map[string]func(*gatesWorld){
	"open": func(w *gatesWorld) {
		w.next++
		path, err := w.now.Open(w.next)
		if err != nil {
			w.t.Fatal(err)
		}
		w.paths[w.next] = path
	},
	"end": func(w *gatesWorld) { w.end(w.oldest()) },
	"talk": func(w *gatesWorld) {
		if pane := w.oldest(); pane != 0 {
			c := w.dial(w.paths[pane])
			c.works() // one that was not accepted yet would go on with the next server
			w.talks[pane] = append(w.talks[pane], c)
		}
	},
	"fail to upgrade": func(w *gatesWorld) { _, goOn := w.hold(); goOn() },
	"upgrade":         func(w *gatesWorld) { w.upgrade(false) },
	// The program of a window can end before the next server has taken anything over.
	"end in an upgrade": func(w *gatesWorld) { w.upgrade(true) },
}

func (w *gatesWorld) oldest() domain.PaneID {
	var oldest domain.PaneID
	for pane := range w.paths {
		if oldest == 0 || pane < oldest {
			oldest = pane
		}
	}
	return oldest
}

func (w *gatesWorld) end(pane domain.PaneID) {
	w.now.Close(pane)
	if path, ok := w.paths[pane]; ok {
		w.over = append(w.over, path)
		delete(w.paths, pane)
	}
	w.cut = append(w.cut, w.talks[pane]...)
	delete(w.talks, pane)
}

func (w *gatesWorld) hold() ([]HeldGate, func()) {
	held, goOn, err := w.now.Hold()
	if err != nil {
		w.t.Fatal(err)
	}
	return held, goOn
}

func (w *gatesWorld) upgrade(ends bool) {
	held, goOn := w.hold()
	for i := range held {
		// An exec leaves the next server what is held, and ends all else of this one.
		fd, err := syscall.Dup(held[i].Listener)
		if err != nil {
			w.t.Fatal(err)
		}
		held[i].Listener = fd
	}
	old := w.now
	w.now = w.server(defaultGateLimits, socket.OpenGates)
	for _, one := range held {
		if err := w.now.Adopt(one); err != nil {
			w.t.Fatal(err)
		}
	}
	for pane, talks := range w.talks {
		w.cut = append(w.cut, talks...)
		delete(w.talks, pane)
	}
	for _, s := range old.open {
		s.end()
		_ = s.socket.Listener.Close()
	}
	goOn() // so that what is left of it ends
	if ends {
		w.end(w.oldest())
	}
}

func (w *gatesWorld) check() {
	w.t.Helper()
	works := func(c *caller, pane domain.PaneID) {
		w.t.Helper()
		c.works()
		if got := <-w.panes; got != pane {
			w.t.Errorf("the gate of window %d is taken for that of %d", pane, got)
		}
	}
	for _, c := range w.cut {
		if r := c.hears(); r != nil {
			w.t.Errorf("a connection goes on without its server or window: %#v", r)
		}
	}
	for len(w.panes) > 0 {
		<-w.panes
	}
	for _, talks := range w.talks {
		for _, c := range talks {
			c.works()
		}
	}
	for len(w.panes) > 0 {
		<-w.panes
	}
	for pane, path := range w.paths {
		works(w.dial(path), pane)
	}
	for _, path := range w.over {
		if c, err := socket.DialGate(path); err == nil {
			_ = c.Close()
			w.t.Error("a window that is over has a gate")
		}
	}
	files, err := os.ReadDir(w.gatesDir())
	if err != nil || len(files) != len(w.paths) {
		w.t.Errorf("%d windows have %d gates (%v)", len(w.paths), len(files), err)
	}
}

func (g *gated) gatesDir() string { return socket.GateDir(g.dir + "/s") }

// However windows come and go, and the server is replaced, each window has one gate, the one
// that it began with, and no other program has any.
func TestEachWindowKeepsItsOwnGateInAnyOrder(t *testing.T) {
	t.Parallel()
	var names []string
	for name := range gateSteps {
		names = append(names, name)
	}
	slices.Sort(names)
	orders := [][]string{{}}
	for range 3 {
		var longer [][]string
		for _, o := range orders {
			for _, name := range names {
				longer = append(longer, append(slices.Clone(o), name))
			}
		}
		orders = longer
	}
	for _, o := range orders {
		// All begin with two windows, one of which has a connection.
		order := append([]string{"open", "talk", "open"}, o...)
		ok := t.Run(strings.Join(o, ", "), func(t *testing.T) {
			g := gates(t, defaultGateLimits)
			w := &gatesWorld{gated: g, now: g.Gates, paths: map[domain.PaneID]string{}, talks: map[domain.PaneID][]*caller{}}
			defer func() { w.now.Shutdown() }()
			for _, step := range order {
				gateSteps[step](w)
			}
			w.check()
		})
		if !ok {
			return // the first is among the shortest
		}
	}
}
