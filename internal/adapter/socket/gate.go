package socket

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// GateDir returns the folder for the gates of the server whose socket is at path. It
// holds nothing else, as a sandbox may be let in to all sockets of a folder.
func GateDir(path string) string { return filepath.Join(filepath.Dir(path), "gates") }

// Gate is a socket for the programs of one window that are in a sandbox. Whoever connects
// there is not trusted.
type Gate struct {
	// Path has no links in it, since a sandbox goes by where a file really is.
	Path     string
	Listener *net.UnixListener
}

// gateName is the length of a gate's name, whose 80 random bits never come twice. A longer one
// would leave too little of the path for the folder.
const gateName = 16

// Gates makes the gates of one server.
type Gates struct{ dir string }

// NewGates prepares the folder for gates. What an earlier server left there is stale, which
// the caller knows by holding the lock of the server's socket.
func NewGates(path string) (*Gates, error) {
	dir := GateDir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("make the folder for gates: %w", err)
	}
	g, err := OpenGates(path)
	if err != nil {
		return nil, err
	}
	old, err := os.ReadDir(g.dir)
	if err != nil {
		return nil, fmt.Errorf("look for old gates: %w", err)
	}
	for _, e := range old {
		if e.Type()&os.ModeSocket != 0 {
			_ = os.Remove(filepath.Join(g.dir, e.Name()))
		}
	}
	return g, nil
}

// OpenGates is NewGates for a server that takes the place of another one, whose gates stay.
func OpenGates(path string) (*Gates, error) {
	dir := GateDir(path)
	if err := checkDir(dir); err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("find the folder for gates: %w", err)
	}
	return &Gates{dir: dir}, nil
}

// Dir returns the folder that the gates are in, with links followed.
func (g *Gates) Dir() string { return g.dir }

// Open makes a gate. Its name is random, so that no path ever leads to another window's gate
// than the one it was made for.
func (g *Gates) Open() (Gate, error) {
	path := filepath.Join(g.dir, rand.Text()[:gateName])
	if len(path) > maxPath {
		return Gate{}, fmt.Errorf("the path of a gate, %s, is %d bytes, more than the %d the system allows; set FLOE_RUNTIME_DIR to a shorter directory", path, len(path), maxPath)
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return Gate{}, fmt.Errorf("open a gate: %w", err)
	}
	return newGate(path, l), nil
}

func newGate(path string, l *net.UnixListener) Gate {
	// Only Close removes the file: the next server goes on with the same one.
	l.SetUnlinkOnClose(false)
	return Gate{Path: path, Listener: l}
}

// AdoptGate goes on with a gate of the server before this one in the same process, given its
// path and what ListenerFile returned there.
func AdoptGate(path string, listener int) (Gate, error) {
	f := os.NewFile(uintptr(listener), "gate")
	if f == nil {
		return Gate{}, errors.New("adopt a gate: it has no open file")
	}
	defer f.Close() // the listener has a copy
	l, err := net.FileListener(f)
	if err != nil {
		return Gate{}, fmt.Errorf("adopt a gate: %w", err)
	}
	unix, ok := l.(*net.UnixListener)
	if !ok {
		_ = l.Close()
		return Gate{}, fmt.Errorf("adopt a gate: it is a %T", l)
	}
	return newGate(path, unix), nil
}

// Close stops listening and removes the gate for good.
func (g Gate) Close() {
	_ = g.Listener.Close()
	_ = os.Remove(g.Path)
}

// DialGate connects to the gate at path.
func DialGate(path string) (net.Conn, error) {
	conn, err := net.Dial("unix", path)
	if err != nil {
		return nil, fmt.Errorf("the floe server does not answer at this window's gate: %w", err)
	}
	return conn, nil
}

// PeerPID returns the process that made a connection, by what the system says of it. It is 0
// if the system does not tell, as of one that has no ID here.
func PeerPID(c net.Conn) int {
	unix, ok := c.(*net.UnixConn)
	if !ok {
		return 0
	}
	raw, err := unix.SyscallConn()
	if err != nil {
		return 0
	}
	pid := 0
	if err := raw.Control(func(fd uintptr) { pid = peerPID(int(fd)) }); err != nil {
		return 0
	}
	return max(pid, 0)
}
