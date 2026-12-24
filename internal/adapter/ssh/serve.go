package ssh

import (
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
		_ = say(failed + clean(err.Error()))
		return err
	}
	defer conn.Close()
	if err := say(ready + clean(release)); err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	carry := func(to io.Writer, from io.Reader) {
		_, _ = io.Copy(to, from)
		done <- struct{}{}
	}
	go carry(conn, in)
	go carry(out, conn)
	<-done
	return nil
}
