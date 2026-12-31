package socket

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

// twoPlaces are of one state directory and two runtime directories.
func twoPlaces(t *testing.T) (a, b Place) {
	t.Helper()
	state := t.TempDir()
	return Place{Path: socketPath(t), State: state}, Place{Path: socketPath(t), State: state}
}

func acquire(t *testing.T, p Place) *Lock {
	t.Helper()
	lock, err := p.Acquire()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lock.Release)
	return lock
}

func listen(t *testing.T, p Place, lock *Lock) net.Listener {
	t.Helper()
	l, err := Listen(p.Path, lock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func reaches(p Place) error {
	c, err := p.Dial()
	if err == nil {
		_ = c.Close()
	}
	return err
}

func recordOf(t *testing.T, p Place) string {
	t.Helper()
	path, err := p.recordPath()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAServerIsFoundFromAnotherPlace(t *testing.T) {
	a, b := twoPlaces(t)
	lock := acquire(t, a)
	if lock.Unshared != nil {
		t.Fatal(lock.Unshared)
	}
	l := listen(t, a, lock)
	if err := reaches(b); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Acquire(); !errors.Is(err, ErrRunning) {
		t.Fatalf("a second server: %v, want ErrRunning", err)
	}
	server, err := b.Find()
	if err != nil || server.PID != os.Getpid() || server.Ended() {
		t.Fatalf("found %+v, %v", server, err)
	}

	_ = l.Close()
	lock.Release()
	if !server.Ended() {
		t.Error("the server let go of its locks and counts as running")
	}
	acquire(t, b)
	played(t, b, os.Getppid(), b.Path)
	if !server.Ended() {
		t.Error("the server that came next, elsewhere, is taken for the one that ended")
	}
}

func TestAnotherStateDirectoryIsAnotherServer(t *testing.T) {
	a, b := twoPlaces(t)
	b.State = t.TempDir()
	listen(t, a, acquire(t, a))
	if err := reaches(b); err == nil {
		t.Error("reached the server of another state directory")
	}
	if _, err := b.Find(); !errors.Is(err, ErrNotRunning) {
		t.Errorf("found: %v, want ErrNotRunning", err)
	}
	acquire(t, b)
}

// played is another process, as only another has another ID.
func played(t *testing.T, p Place, pid int, socket string) {
	t.Helper()
	if err := os.WriteFile(recordOf(t, p), fmt.Appendf(nil, `{"pid":%d,"socket":%q}`, pid, socket), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The file of a server that ended still names its socket.
func TestAServerThatCameWhereTheLastOneWasIsNotTakenForIt(t *testing.T) {
	a, b := twoPlaces(t)
	last := acquire(t, a)
	played(t, a, os.Getppid(), a.Path)
	unreached := func(t *testing.T) {
		t.Helper()
		if err := reaches(b); err == nil {
			t.Error("reached the server of another state directory")
		}
	}
	unfound := func(t *testing.T) {
		t.Helper()
		if server, err := b.Find(); !errors.Is(err, ErrNotRunning) {
			t.Errorf("found %+v, %v, want ErrNotRunning", server, err)
		}
	}
	last.Release()
	other := Place{Path: a.Path, State: t.TempDir()}
	listen(t, other, acquire(t, other))
	t.Run("with locks", func(t *testing.T) { unreached(t); unfound(t) })

	record, err := os.Open(recordOf(t, a))
	if err != nil {
		t.Fatal(err)
	}
	defer record.Close()
	if err := tryLock(record); err != nil {
		t.Fatal(err)
	}
	t.Run("before the next one has written", func(t *testing.T) {
		unreached(t)
		sleep = func(time.Duration) { played(t, b, 7, b.Path) }
		defer func() { sleep = time.Sleep }()
		if server, err := b.Find(); err != nil || server.PID != 7 {
			t.Errorf("found %+v, %v, want the next one", server, err)
		}
	})
	played(t, a, os.Getppid(), a.Path)

	withoutLocks(t, record)
	t.Run("without locks", func(t *testing.T) { unreached(t); unfound(t) })
	acquire(t, b)
}

// Others removed its files, and another floe has the place since.
func TestAServerWhoseSocketAnotherHasNowIsStillFound(t *testing.T) {
	a, b := twoPlaces(t)
	lock := acquire(t, a)
	played(t, a, os.Getppid(), a.Path)
	if err := os.RemoveAll(filepath.Dir(a.Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Acquire(); !errors.Is(err, ErrRunning) {
		t.Fatalf("a second server: %v, want ErrRunning", err)
	}
	if _, err := lockPID(a.Path); err == nil {
		t.Error("the server that gave way says that it is the one there")
	}
	other := Place{Path: a.Path, State: t.TempDir()}
	listen(t, other, acquire(t, other))

	for _, p := range []Place{a, b} {
		if err := reaches(p); err == nil {
			t.Error("reached the server of another state directory")
		}
		server, err := p.Find()
		if err != nil || server.PID != os.Getppid() || server.Ended() {
			t.Fatalf("found %+v, %v", server, err)
		}
		if p == b {
			lock.Release()
			if !server.Ended() {
				t.Error("the server of another floe is taken for the one that ended")
			}
		}
	}
}

func TestOfServersStartedAtOnceOneGoesOn(t *testing.T) {
	state := t.TempDir()
	const starts = 8
	locks := make([]*Lock, starts)
	var all sync.WaitGroup
	for i := range starts {
		p := Place{Path: socketPath(t), State: state}
		all.Go(func() {
			lock, err := p.Acquire()
			if err != nil && !errors.Is(err, ErrRunning) {
				t.Error(err)
			}
			locks[i] = lock
		})
	}
	all.Wait()
	won := 0
	for _, lock := range locks {
		if lock != nil {
			won++
			lock.Release()
		}
	}
	if won != 1 {
		t.Fatalf("%d of %d servers go on, want 1", won, starts)
	}
}

// The process that is recorded runs, being this one, but is no server.
func TestACrashedServerKeepsNoneFromStarting(t *testing.T) {
	a, b := twoPlaces(t)
	lock := acquire(t, a)
	l := listen(t, a, lock)
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l.Close()
	lock.Release()
	// Someone else can have made the directory anew, as in /tmp.
	if err := os.Chmod(filepath.Dir(a.Path), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := b.Find(); !errors.Is(err, ErrNotRunning) {
		t.Errorf("found: %v, want ErrNotRunning", err)
	}
	if err := reaches(b); err == nil || errors.Is(err, ErrUnsafe) || errors.Is(err, ErrBlocked) {
		t.Errorf("dial: %v, want only that nothing is there", err)
	}
	listen(t, b, acquire(t, b))
	if err := reaches(b); err != nil {
		t.Error(err)
	}
}

func TestDoesNotConnectToARecordedSocketThatOthersCanReplace(t *testing.T) {
	a, b := twoPlaces(t)
	listen(t, a, acquire(t, a))
	if err := os.Chmod(filepath.Dir(a.Path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := reaches(b); err == nil {
		t.Fatal("connected to a socket in a directory open to other users")
	}
}

func TestFilesOfOtherComputersAreLeftAlone(t *testing.T) {
	a, b := twoPlaces(t)
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	l := listen(t, a, acquire(t, a))
	defer l.Close()
	leave := func(name, host string) string {
		path := filepath.Join(a.State, name)
		if err := os.WriteFile(path, []byte(`{"pid":1,"socket":"`+a.Path+`","host":"`+host+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	before := leave("server-before.lock", host)
	elsewhere := leave("server-elsewhere.lock", host+"-2")
	// As if the server of a were on that other computer.
	if err := os.Remove(recordOf(t, a)); err != nil {
		t.Fatal(err)
	}

	if err := reaches(b); err == nil {
		t.Error("took the server of another computer for one of its own")
	}
	acquire(t, b)
	if _, err := os.Stat(before); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file from before a restart: %v, want it removed", err)
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Error(err)
	}
}

// withoutLocks has the system refuse to lock one file.
func withoutLocks(t *testing.T, record *os.File) {
	t.Helper()
	kept, err := record.Stat()
	if err != nil {
		t.Fatal(err)
	}
	flock = func(fd, how int) error {
		var st syscall.Stat_t
		if err := syscall.Fstat(fd, &st); err == nil && st.Ino == kept.Sys().(*syscall.Stat_t).Ino {
			return syscall.ENOTSUP
		}
		return syscall.Flock(fd, how)
	}
	t.Cleanup(func() { flock = syscall.Flock })
}

// As on some network file systems. The locks beside the sockets are on another.
func TestWithoutLocksInTheStateDirectoryAServerIsFoundAllTheSame(t *testing.T) {
	a, b := twoPlaces(t)
	record, err := os.Create(recordOf(t, a))
	if err != nil {
		t.Fatal(err)
	}
	defer record.Close()
	withoutLocks(t, record)

	lock := acquire(t, a)
	if !errors.Is(lock.Unshared, syscall.ENOTSUP) {
		t.Errorf("the server says %v of its lock", lock.Unshared)
	}
	listen(t, a, lock)
	if err := reaches(b); err != nil {
		t.Error(err)
	}
	if _, err := b.Acquire(); !errors.Is(err, ErrRunning) {
		t.Errorf("a second server: %v, want ErrRunning", err)
	}
	server, err := b.Find()
	if err != nil || server.PID != os.Getpid() {
		t.Errorf("found %+v, %v", server, err)
	}
	lock.Release()
	if !server.Ended() {
		t.Error("the server let go of its locks and counts as running")
	}
	acquire(t, b)
}
