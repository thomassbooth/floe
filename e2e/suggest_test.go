package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func (m *farMachine) sshConfig(text string) {
	m.t.Helper()
	dir := filepath.Join(m.fleet, "home", ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

func (m *farMachine) announce(host string, port int) {
	m.t.Helper()
	f, err := os.OpenFile(filepath.Join(m.fleet, "network"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = f.WriteString(announced(host, port))
		_ = f.Close()
	}
	if err != nil {
		m.t.Fatal(err)
	}
}

// searches returns the processes that looked at the network.
func (m *farMachine) searches() []int {
	m.t.Helper()
	raw, _ := os.ReadFile(filepath.Join(m.fleet, "searches"))
	var pids []int
	for _, f := range strings.Fields(string(raw)) {
		pid, err := strconv.Atoi(f)
		if err != nil {
			m.t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	return pids
}

func TestAddingAMachineSuggestsThoseAround(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.sshConfig("Host workbox buildbox\n  User me\nHost *.example.com\n  Port 2222\n")
	m.announce("den-mac.local", 22)
	tm := m.openHere(options{w: 100, h: 30}, "buildbox")
	tm.openList()
	if n := len(m.searches()); n != 0 {
		t.Errorf("it looked %d times before being asked to", n)
	}
	tm.send("a")
	tm.waitFor(" workbox")
	tm.waitFor(" den-mac.local")
	m.announce("attic.local", 2200) // turned on just now
	tm.waitFor(" attic.local:2200")
	t.Logf("suggestions:\n%s", tm.screen())
	if s := tm.screen(); strings.Contains(s, "buildbox") || strings.Contains(s, "example.com ") && strings.Contains(s, "*") {
		t.Errorf("it suggests what cannot be added:\n%s", s)
	}
	for _, size := range [][2]int{{60, 20}, {40, 12}, {100, 30}} {
		tm.resize(size[0], size[1])
		tm.waitUntil("the new size", func(string) bool {
			l := tm.lines()
			return len(l) == size[1] && strings.HasPrefix(l[len(l)-1], " add machine ")
		})
		t.Logf("%dx%d:\n%s", size[0], size[1], tm.screen())
	}

	// Typing leaves the others out, and what is picked can be changed.
	tm.send("den")
	tm.waitUntil("only one to be left", func(s string) bool { return !strings.Contains(s, "attic") && strings.Contains(s, "den-mac.local") })
	tm.send("\x1b[B")
	tm.waitFor(" add machine  den-mac.local")
	tm.send("\x1b[Hyou@")
	tm.waitFor(" add machine  you@den-mac.local")
	t.Logf("changed:\n%s", tm.screen())
	tm.send("\x15")
	tm.waitFor("attic")
	x, y := tm.find(" workbox")
	tm.click(x+1, y)
	tm.waitFor(" add machine  workbox")
	tm.send("\r")
	tm.waitFor(" machine name  workbox")

	pids := m.searches()
	if len(pids) != 1 {
		t.Fatalf("it looked %d times", len(pids))
	}
	tm.waitUntil("the search to end", func(string) bool { return syscall.Kill(pids[0], 0) != nil })
	tm.send("\r")
	tm.waitBar("  workbox  1 ")
}

func TestASearchEndsWithFloe(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.openHere(options{w: 100, h: 30})
	tm.openList()
	tm.send("a")
	tm.waitFor("add machine")
	t.Logf("nothing found:\n%s", tm.screen())
	tm.waitUntil("a search", func(string) bool { return len(m.searches()) == 1 })
	tm.killServer()
	tm.waitExit()
	tm.waitUntil("the search to end", func(string) bool { return syscall.Kill(m.searches()[0], 0) != nil })
}
