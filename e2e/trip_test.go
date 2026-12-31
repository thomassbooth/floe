package e2e

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// gate is between a client and a server far away. It can hold what each says.
type gate struct {
	mu   sync.Mutex
	cond *sync.Cond
	// shut has what is held: "news" of the server, and "asks" of the client.
	shut map[string]bool
	// waits has how many pieces of each are held.
	waits map[string]int
}

func (g *gate) set(what string, shut bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.shut[what] = shut
	g.cond.Broadcast()
}

func (g *gate) held(what string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.waits[what] > 0
}

func (g *gate) carry(what string, to, from net.Conn) {
	defer to.Close()
	defer from.Close()
	buf := make([]byte, 64*1024)
	for {
		n, err := from.Read(buf)
		if err != nil {
			return
		}
		g.mu.Lock()
		g.waits[what]++
		for g.shut[what] {
			g.cond.Wait()
		}
		g.waits[what]--
		g.mu.Unlock()
		if _, err := to.Write(buf[:n]); err != nil {
			return
		}
	}
}

// behindGate has everyone who reaches m by ssh go through a gate. They get another
// state directory, as the one there says where the server's own socket is.
func (m *farMachine) behindGate() *gate {
	m.t.Helper()
	g := &gate{shut: map[string]bool{}, waits: map[string]int{}}
	g.cond = sync.NewCond(&g.mu)
	run := runtimeDir(m.t)
	if err := os.Mkdir(filepath.Join(run, "floe"), 0o700); err != nil {
		m.t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(run, "floe", "default.sock"))
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() {
		l.Close()
		g.set("news", false)
		g.set("asks", false)
	})
	go func() {
		for {
			near, err := l.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("unix", filepath.Join(m.run, "floe", "default.sock"))
			if err != nil {
				near.Close()
				continue
			}
			go g.carry("asks", server, near)
			go g.carry("news", near, server)
		}
	}()
	if err := os.WriteFile(filepath.Join(m.fleet, "workbox"), []byte("FAR='"+m.root+"'\nFAR_RUN='"+run+"'\nFAR_STATE='"+m.t.TempDir()+"'\n"), 0o644); err != nil {
		m.t.Fatal(err)
	}
	return g
}

// goingToRefactor has a user here click the agent in second:1 on workbox, and
// holds what its server says to that.
func goingToRefactor(t *testing.T) (*farMachine, *gate, *term) {
	t.Helper()
	m := newFarMachine(t, binary)
	g := m.behindGate()
	m.workAndSecond()
	m.mustFloe("new-window", "-t", "second")
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox")
	tm.waitSidebar("  • refactor")
	g.set("news", true)
	tm.clickSidebar("  • refactor")
	return m, g, tm
}

// second returns how many windows and attached terminals the second session has.
func (m *farMachine) second() (windows, clients string) {
	m.t.Helper()
	for _, l := range strings.Split(m.mustFloe("ls"), "\n") {
		if f := strings.Fields(l); len(f) == 3 && f[0] == "second" {
			return f[1], f[2]
		}
	}
	return "", ""
}

// Whatever happens there on the way, and however often the user clicks.
func TestGoingToAnAgentArrivesOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		happens []string
		again   bool
		gone    bool
	}{
		"another window opens":  {happens: []string{"new-window", "-t", "second"}},
		"the agent's is closed": {happens: []string{"kill-window", "-t", "second:1"}, gone: true},
		"the user clicks again": {again: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, g, tm := goingToRefactor(t)
			tm.waitUntil("workbox to show its second session", func(string) bool { _, clients := m.second(); return clients == "1" })
			tm.typeLine("on-the-way")
			if tc.again {
				g.set("asks", true)
				g.set("news", false)
				tm.waitUntil("the screens to be asked for", func(string) bool { return g.held("asks") })
				// Not where the first was, or it would count as a double-click.
				tm.click(7, tm.sidebarRow("  • refactor"))
			}
			// It is drawn once what came before has been taken in.
			tm.resize(140, 30)
			tm.waitUntil("the new size", func(string) bool { return strings.HasSuffix(tm.lines()[0], "╮") })
			if tc.happens != nil {
				m.mustFloe(tc.happens...)
			}
			if tc.gone {
				tm.waitUntil("the window to close", func(string) bool { windows, _ := m.second(); return windows == "1" })
			}
			g.set("news", false)
			g.set("asks", false)

			if tc.gone {
				tm.waitFor("is gone, and what you typed was dropped")
				if out := m.mustFloe("read", "-t", "second:2"); strings.Contains(out, "on-the-way") {
					t.Errorf("typed in the wrong window:\n%s", out)
				}
				return
			}
			tm.waitBar("  workbox  second ")
			tm.waitSidebar(" ▌• refactor")
			tm.typeLine("once-there")
			tm.waitUntil("the agent to have all of it", func(string) bool {
				out := m.mustFloe("read", "-t", "second:1")
				return strings.Count(out, "on-the-way") == 2 && strings.Count(out, "once-there") == 2 // typed, and repeated by cat
			})
		})
	}
}
