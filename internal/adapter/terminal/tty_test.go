package terminal

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// What is written on one side has to arrive on the other once and in order, however
// often that is stopped.
func TestATerminalLosesNothingAsItIsStopped(t *testing.T) {
	t.Parallel()
	ours, theirs, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = theirs.Close() }()
	conn, err := theirs.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Control(func(fd uintptr) { err = makeRaw(int(fd)) }); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	term, err := ownTTY(ours)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = term.Close() }()

	want := make([]byte, 200_000)
	for i := range want {
		want[i] = byte(i % 251)
	}
	// The program sends back what it gets.
	go func() { _, _ = io.Copy(theirs, theirs) }()

	var got []byte
	left := want
	for len(got) < len(want) {
		wrote, read := make(chan int, 1), make(chan []byte, 1)
		go func() {
			n, err := term.Write(left)
			if err != nil && !errors.Is(err, errStopped) {
				t.Errorf("write: %v", err)
			}
			wrote <- n
		}()
		go func() {
			var all []byte
			buf := make([]byte, 4096)
			for {
				n, err := term.Read(buf)
				all = append(all, buf[:n]...)
				if err != nil {
					if !errors.Is(err, errStopped) {
						t.Errorf("read: %v", err)
					}
					read <- all
					return
				}
			}
		}()
		time.Sleep(time.Millisecond)
		term.Stop()
		n, some := <-wrote, <-read
		left, got = left[n:], append(got, some...)
		if t.Failed() {
			return
		}
		term.GoOn()
	}
	if !bytes.Equal(got, want) {
		t.Error("what came back is not what was sent")
	}
}

func makeRaw(fd int) error {
	s, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return err
	}
	s.Iflag, s.Oflag, s.Lflag = 0, 0, 0
	s.Cc[unix.VMIN], s.Cc[unix.VTIME] = 1, 0
	return unix.IoctlSetTermios(fd, setTermios, s)
}
