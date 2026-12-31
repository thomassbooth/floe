package ssh

import (
	"errors"
	"fmt"
	"io"
	"net"
)

// Serve is the other end of Dial: it connects in and out to the server that
// connect reaches, until either is done. release is this floe's version. An
// error has been told to the other side.
func Serve(in io.Reader, out io.Writer, release string, connect func() (net.Conn, error)) error {
	// The shell may have left a line unfinished before this one.
	say := func(word string) error {
		_, err := fmt.Fprintf(out, "\n%s%s\n", mark, word)
		return err
	}
	conn, err := connect()
	if err != nil {
		word := failed + clean(err.Error())
		var still *KeptError
		if errors.As(err, &still) {
			word = still.word()
		}
		_ = say(word)
		return err
	}
	defer conn.Close()
	if err := say(ready + clean(release)); err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	go func() {
		near := &untilEnd{Reader: in}
		_, _ = io.Copy(conn, near)
		// Otherwise the server took no more, as it is gone. What it said last, such as
		// that it ended, can still be on its way out.
		if near.ended {
			done <- struct{}{}
		}
	}()
	go func() {
		_, _ = io.Copy(out, conn)
		done <- struct{}{}
	}()
	<-done
	return nil
}

// untilEnd notes that there is no more to read.
type untilEnd struct {
	io.Reader
	ended bool
}

func (r *untilEnd) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	r.ended = r.ended || err != nil
	return n, err
}
