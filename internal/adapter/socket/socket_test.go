package socket

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// socketPath avoids t.TempDir, which is too long for a socket on macOS.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "floe")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "sub", "default.sock")
}

func TestOnlyOneServerHoldsTheLock(t *testing.T) {
	path := socketPath(t)
	if _, err := ServerPID(path); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("before any server: %v, want ErrNotRunning", err)
	}

	lock, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(path); !errors.Is(err, ErrRunning) {
		t.Fatalf("second acquire: %v, want ErrRunning", err)
	}
	if pid, err := ServerPID(path); err != nil || pid != os.Getpid() {
		t.Fatalf("server pid = %d, %v; want %d", pid, err, os.Getpid())
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("socket directory mode = %v, %v; want 0700", info.Mode().Perm(), err)
	}

	lock.Release()
	if _, err := ServerPID(path); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("after release: %v, want ErrNotRunning", err)
	}
	again, err := Acquire(path)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	again.Release()
}

func TestListenReplacesAStaleSocket(t *testing.T) {
	path := socketPath(t)
	lock, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	// A server that crashed leaves its socket file behind.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(path, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	go func() {
		if c, err := l.Accept(); err == nil {
			_ = c.Close()
		}
	}()
	c, err := Dial(path)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = c.Close()
}

func TestRefusesADirectoryOthersCanEnter(t *testing.T) {
	path := socketPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(path); err == nil {
		t.Fatal("acquired a lock in a directory open to other users")
	}
}

// systemd removes XDG_RUNTIME_DIR when the user's last login ends, while the
// server and its programs run on. A socket there would be gone at the next
// login, and the windows with it.
func TestTheSocketIsNotWhereLoggingOutRemovesIt(t *testing.T) {
	t.Setenv("FLOE_RUNTIME_DIR", "")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/7")
	want := filepath.Join(tempDir(), fmt.Sprintf("floe-%d", os.Getuid()), "default.sock")
	if got := DefaultPath(); got != want {
		t.Fatalf("path = %s, want %s", got, want)
	}
}

func TestTheSocketGoesWhereFloeIsTold(t *testing.T) {
	t.Setenv("FLOE_RUNTIME_DIR", "/somewhere")
	if got := DefaultPath(); got != "/somewhere/floe/default.sock" {
		t.Fatalf("path = %s", got)
	}
}

func TestRefusesAPathTooLongForASocket(t *testing.T) {
	path := filepath.Join(socketPath(t), strings.Repeat("d", maxPath), "default.sock")
	_, err := Acquire(path)
	if err == nil || !strings.Contains(err.Error(), "FLOE_RUNTIME_DIR") {
		t.Fatalf("err = %v, want advice to shorten the path", err)
	}
}

// Whoever can enter the directory can put a socket of their own in it, and
// a client that connected to that would send them every key typed.
func TestDoesNotConnectInADirectoryOthersCanEnter(t *testing.T) {
	path := socketPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if err := os.Chmod(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	conn, err := Dial(path)
	if err == nil {
		_ = conn.Close()
		t.Fatal("connected to a socket in a directory open to other users")
	}
	if !errors.Is(err, ErrUnsafe) {
		t.Fatalf("err = %v, want one that is ErrUnsafe", err)
	}
}

func TestNoDirectoryIsNoServerAndNotUnsafe(t *testing.T) {
	_, err := Dial(filepath.Join(t.TempDir(), "absent", "default.sock"))
	if err == nil || errors.Is(err, ErrUnsafe) {
		t.Fatalf("err = %v, want only that nothing is there", err)
	}
}

// A sandbox lets a program see the socket but not connect to it, which is not the
// same as no server.
func TestDialTellsASandboxFromNoServer(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may connect to anything")
	}
	dir, err := os.MkdirTemp("/tmp", "floe-sock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "default.sock")
	if _, err := Dial(path); err == nil || errors.Is(err, ErrBlocked) {
		t.Fatalf("without a server: %v", err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Dial(path); !errors.Is(err, ErrBlocked) {
		t.Fatalf("when it may not connect: %v", err)
	}
}
