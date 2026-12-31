package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/unix"
)

// tty is floe's end of a pane's terminal. Reading and writing it can be stopped at any
// byte, and gone on with later, also by the server that takes the place of this one.
//
// It waits for the terminal itself rather than by the poller of Go, by which macOS does
// more at each write of the program: that took a fifth more of the processor.
type tty struct {
	file *os.File
	// stop has a byte to read while stopped is set, which ends all waiting.
	stop, stopper *os.File
	stopped       atomic.Bool
}

var errStopped = errors.New("the terminal was let go of")

// openTTY returns the terminal that is open as fd, which is the tty's from then on, or
// closed if this fails.
func openTTY(fd int) (*tty, error) {
	// A file that blocks as it is made is one that Go leaves out of its poller.
	if err := unix.SetNonblock(fd, false); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("open a terminal: %w", err)
	}
	t := &tty{file: os.NewFile(uintptr(fd), "terminal")}
	err := unix.SetNonblock(fd, true)
	if err == nil {
		t.stop, t.stopper, err = os.Pipe()
	}
	if err != nil {
		_ = t.file.Close()
		return nil, fmt.Errorf("open a terminal: %w", err)
	}
	return t, nil
}

// ownTTY is openTTY for a file, which it closes.
func ownTTY(f *os.File) (*tty, error) {
	defer func() { _ = f.Close() }()
	fd, err := descriptor(f)
	if err == nil {
		fd, err = unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	}
	if err != nil {
		return nil, fmt.Errorf("open a terminal: %w", err)
	}
	return openTTY(fd)
}

// SyscallConn is for asking the terminal things. There is none before the program started.
func (t *tty) SyscallConn() (syscall.RawConn, error) {
	if t == nil {
		return nil, os.ErrInvalid
	}
	return t.file.SyscallConn()
}

func (t *tty) Read(b []byte) (int, error) {
	n, err := t.do(unix.POLLIN, func(fd int) (int, error) { return unix.Read(fd, b) })
	if err == nil && n == 0 && len(b) > 0 {
		return 0, io.EOF
	}
	return n, err
}

// Write returns how much the terminal took, which is less than all of b if it was stopped.
func (t *tty) Write(b []byte) (written int, err error) {
	for written < len(b) && err == nil {
		var n int
		n, err = t.do(unix.POLLOUT, func(fd int) (int, error) { return unix.Write(fd, b[written:]) })
		written += n
	}
	return written, err
}

// do tries once the terminal is ready for what it is to do, until it is stopped.
func (t *tty) do(ready int16, try func(fd int) (int, error)) (n int, err error) {
	conn, err := t.SyscallConn()
	if err != nil {
		return 0, err
	}
	stop, err := t.stop.SyscallConn()
	if err != nil {
		return 0, err
	}
	closed := conn.Control(func(fd uintptr) {
		for {
			if t.stopped.Load() {
				n, err = 0, errStopped
				return
			}
			n, err = try(int(fd))
			if errors.Is(err, unix.EAGAIN) {
				err = wait(int(fd), ready, stop)
			}
			if err == nil && n >= 0 {
				return
			}
			if err != nil && !errors.Is(err, unix.EINTR) {
				n = max(n, 0)
				return
			}
		}
	})
	if closed != nil {
		return 0, os.ErrClosed
	}
	return n, err
}

// wait returns once the terminal may be ready, or stop has something to read.
func wait(terminal int, ready int16, stop syscall.RawConn) error {
	var err error
	closed := stop.Control(func(fd uintptr) {
		on := []unix.PollFd{{Fd: int32(terminal), Events: ready}, {Fd: int32(fd), Events: unix.POLLIN}}
		if _, err = unix.Poll(on, -1); err == nil && on[0].Revents&unix.POLLNVAL != 0 {
			err = unix.EINVAL
		}
	})
	return errors.Join(closed, err)
}

// Stop ends the reads and writes under way and those to come, until GoOn.
func (t *tty) Stop() {
	if !t.stopped.Swap(true) {
		_, _ = t.stopper.Write([]byte{0})
	}
}

// GoOn is for when nobody reads or writes any more.
func (t *tty) GoOn() {
	if t.stopped.Load() {
		_, _ = t.stop.Read(make([]byte, 1))
		t.stopped.Store(false)
	}
}

func (t *tty) Close() error {
	t.Stop()
	return errors.Join(t.file.Close(), t.stop.Close(), t.stopper.Close())
}
