package socket

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func openGates(t *testing.T) (*Gates, string) {
	t.Helper()
	path := socketPath(t)
	if err := prepareDir(path); err != nil {
		t.Fatal(err)
	}
	gates, err := NewGates(path)
	if err != nil {
		t.Fatal(err)
	}
	return gates, path
}

func openGate(t *testing.T, gates *Gates) Gate {
	t.Helper()
	g, err := gates.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	return g
}

func TestAGateIsApartFromTheServersSocketAndTellsWhoConnects(t *testing.T) {
	gates, path := openGates(t)
	g := openGate(t, gates)
	if real, err := filepath.EvalSymlinks(g.Path); err != nil || real != g.Path {
		t.Errorf("its path %s has links: %s, %v", g.Path, real, err)
	}
	if main, _ := filepath.EvalSymlinks(filepath.Dir(path)); filepath.Dir(g.Path) == main {
		t.Error("it is beside the server's own socket")
	}
	c, err := DialGate(g.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	in, err := g.Listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if pid := PeerPID(in); pid != os.Getpid() {
		t.Errorf("process %d connected, and this is %d", pid, os.Getpid())
	}
}

func TestTheNextServerHasTheSameGate(t *testing.T) {
	gates, path := openGates(t)
	g := openGate(t, gates)
	before, err := os.Stat(g.Path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := g.Listener.File() // as what stays open in an exec
	if err != nil {
		t.Fatal(err)
	}
	fd, err := ListenerFile(g.Listener)
	if err != nil || fd <= 0 {
		t.Fatalf("its file is %d, %v", fd, err)
	}
	_ = g.Listener.Close()
	if _, err := OpenGates(path); err != nil {
		t.Fatal(err)
	}
	next, err := AdoptGate(g.Path, int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(next.Path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("it is another file: %v", err)
	}
	c, err := net.Dial("unix", g.Path)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	next.Close()
	if _, err := os.Lstat(g.Path); !os.IsNotExist(err) {
		t.Errorf("it is still there once closed: %v", err)
	}
}

func TestANewServerRemovesOldGates(t *testing.T) {
	gates, path := openGates(t)
	g := openGate(t, gates)
	if _, err := NewGates(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(g.Path); !os.IsNotExist(err) {
		t.Errorf("the old gate is still there: %v", err)
	}
}

func TestGatesAreNotMadeWhereOthersCanEnter(t *testing.T) {
	_, path := openGates(t)
	if err := os.Chmod(GateDir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewGates(path); err == nil {
		t.Error("gates were made in a folder that is open to others")
	}
}

// A sandbox can outlive its window, and must not be able to work out the gate of another.
func TestNoGateIsToldFromAnother(t *testing.T) {
	gates, _ := openGates(t)
	seen := map[string]bool{}
	for range 50 {
		start := filepath.Base(openGate(t, gates).Path)[:8]
		if seen[start] {
			t.Fatalf("two gates begin with %s", start)
		}
		seen[start] = true
	}
}
