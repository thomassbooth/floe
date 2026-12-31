// Package socket manages the floe server's Unix socket, in a directory only
// the user can enter, and the lock file the server holds while it runs.
package socket

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// ErrRunning means another server already holds the lock.
var ErrRunning = errors.New("a floe server is already running")

// ErrNotRunning means no server holds the lock.
var ErrNotRunning = errors.New("no floe server is running")

// ErrBlocked means the system lets this process reach no server.
var ErrBlocked = errors.New("not allowed to reach the floe server, as in the sandbox of a coding agent; run this command outside the sandbox")

// ErrUnsafe means the socket's directory is not the user's alone, so whatever
// listens in it may be someone else's.
var ErrUnsafe = errors.New("the socket directory is not safe to use")

// DefaultPath returns the server's socket path: in FLOE_RUNTIME_DIR if that
// is set, and otherwise in a directory of the user's among the temporary
// files. It is not in XDG_RUNTIME_DIR, which systemd removes when the user's
// last login ends, while the server and its programs run on with no way left
// to reach them.
func DefaultPath() string {
	if dir := os.Getenv("FLOE_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "floe", "default.sock")
	}
	return filepath.Join(tempDir(), fmt.Sprintf("floe-%d", os.Getuid()), "default.sock")
}

func lockPath(path string) string {
	return strings.TrimSuffix(path, ".sock") + ".lock"
}

// prepareDir insists the directory belongs to the user and lets nobody
// else in, or anyone could talk to their shells.
func prepareDir(path string) error {
	if len(path) > maxPath {
		return fmt.Errorf("socket path %s is %d bytes, more than the %d the system allows; set FLOE_RUNTIME_DIR to a shorter directory", path, len(path), maxPath)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("make socket directory: %w", err)
	}
	return checkDir(dir)
}

// checkDir fails with ErrUnsafe unless dir is a directory of the user's that
// nobody else can enter.
func checkDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("check socket directory: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.IsDir():
		return fmt.Errorf("%w: %s is not a directory", ErrUnsafe, dir)
	case !ok || int(st.Uid) != os.Getuid():
		return fmt.Errorf("%w: %s belongs to someone else", ErrUnsafe, dir)
	case info.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("%w: %s is open to other users (mode %v)", ErrUnsafe, dir, info.Mode().Perm())
	}
	return nil
}

// Lock is held by the running server. The kernel lets go of it if the
// server dies, so a socket without a held lock is known to be stale.
type Lock struct {
	f *os.File
	// state is the file it holds in the state directory, if any.
	state *os.File
	// Unshared is why that file could not be locked or written. A server started
	// with another socket may then not find this one.
	Unshared error
}

// Acquire takes the lock for the socket at path and records this process
// in it. It fails with ErrRunning if another server holds it.
func Acquire(path string) (*Lock, error) {
	l, err := take(path)
	if err != nil {
		return nil, err
	}
	return l, l.write()
}

// take takes the lock and leaves it blank, for a server that may yet give way.
func take(path string) (*Lock, error) {
	if err := prepareDir(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath(path), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open server lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, fmt.Errorf("lock server: %w", err)
	}
	if err := f.Truncate(0); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("record server: %w", err)
	}
	return &Lock{f: f}, nil
}

// write records this process in the lock, and lets go of it if that fails.
func (l *Lock) write() error {
	if _, err := l.f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
		l.Release()
		return fmt.Errorf("record server: %w", err)
	}
	return nil
}

// Files returns the open files that keep the lock, for a next server in this process.
// state is -1 if there is none.
func (l *Lock) Files() (lock, state int) {
	if l.state == nil {
		return int(l.f.Fd()), -1
	}
	return int(l.f.Fd()), int(l.state.Fd())
}

// Adopt returns the lock and the listener of the server before this one in the same
// process, given what Files and ListenerFile returned there. The files still name this
// process, and connections made meanwhile wait to be accepted.
func Adopt(lock, state, listener int) (*Lock, net.Listener, error) {
	l := &Lock{f: os.NewFile(uintptr(lock), "lock")}
	if state >= 0 {
		l.state = os.NewFile(uintptr(state), "state lock")
	}
	f := os.NewFile(uintptr(listener), "listener")
	defer f.Close() // the listener has a copy
	accepts, err := net.FileListener(f)
	if err != nil {
		l.Release()
		return nil, nil, fmt.Errorf("listen: %w", err)
	}
	return l, accepts, nil
}

// ListenerFile returns the open file of a listener that Listen or Adopt returned.
func ListenerFile(l net.Listener) (int, error) {
	unix, ok := l.(*net.UnixListener)
	if !ok {
		return 0, fmt.Errorf("a %T has no file to pass on", l)
	}
	conn, err := unix.SyscallConn()
	if err != nil {
		return 0, err
	}
	fd := 0
	err = conn.Control(func(open uintptr) { fd = int(open) })
	return fd, err
}

// Release lets go of the lock. The one beside the socket goes last, so that once
// it is free another server can start.
func (l *Lock) Release() {
	if l.state != nil {
		_ = l.state.Close()
	}
	_ = l.f.Close()
}

// Listen listens on the socket at path. The caller must hold its Lock, so
// any socket file already there is stale and is replaced.
func Listen(path string, _ *Lock) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket: %w", err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	return l, nil
}

// Dial connects to the server at path. It fails with ErrUnsafe, and connects
// to nothing, if the directory is one that someone else could have put a
// socket in, as the directory in /tmp is until the user's server makes it.
func Dial(path string) (net.Conn, error) {
	if err := checkDir(filepath.Dir(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	conn, err := net.Dial("unix", path)
	// The directory is the user's own, so only a sandbox can be in the way.
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return nil, ErrBlocked
	}
	return conn, err
}

// ServerPID returns the PID of the server holding the lock, or ErrNotRunning.
func ServerPID(path string) (int, error) {
	held, err := locked(lockPath(path))
	if err != nil {
		return 0, fmt.Errorf("check server lock: %w", err)
	}
	if !held {
		return 0, ErrNotRunning
	}
	return lockPID(path)
}

// lockPID returns the PID of the last server to hold the lock, or ErrNotRunning if
// that has not yet gone on to serve.
func lockPID(path string) (int, error) {
	raw, err := os.ReadFile(lockPath(path))
	if err != nil {
		return 0, fmt.Errorf("read server lock: %w", err)
	}
	if len(raw) == 0 {
		return 0, ErrNotRunning
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("server lock holds no process ID: %q", raw)
	}
	return pid, nil
}
