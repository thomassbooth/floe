package main

import (
	"errors"
	"os"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/protocol"
)

// This process plays the server, so one that is not kept would end the test.
func TestAnOlderServerIsKeptIfMoreRunsThanWasAgreed(t *testing.T) {
	version = "v1.1.0"
	defer func() { version = "" }()
	running := []string{"1:1  vim", "1:2  sleep", "1  open in a terminal"}
	for name, tt := range map[string]struct {
		says   protocol.Welcome
		agreed int
		kept   *ssh.KeptError
	}{
		"more than agreed": {protocol.Welcome{Release: "v1.0.0", Surveyed: true, Running: running}, 1, &ssh.KeptError{Release: "v1.0.0", Programs: 2, Known: true}},
		"it cannot tell":   {protocol.Welcome{Release: "v1.0.0"}, 5, &ssh.KeptError{Release: "v1.0.0"}},
		"not an older one": {protocol.Welcome{Release: "v1.1.0", Surveyed: true, Running: running}, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "floe") // a socket's path has to be short
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			at := socket.Place{Path: dir + "/floe.sock"}
			lock, err := socket.Acquire(at.Path)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Release()
			l, err := socket.Listen(at.Path, lock)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			go func() {
				c, err := l.Accept()
				if err != nil {
					return
				}
				conn := protocol.NewConn(c)
				_, _ = conn.Receive()
				_ = conn.Send(tt.says)
				_ = conn.Close()
			}()
			err = replaceOlder(at, tt.agreed)
			var kept *ssh.KeptError
			if errors.As(err, &kept); (kept == nil) != (tt.kept == nil) || kept != nil && *kept != *tt.kept || kept == nil && err != nil {
				t.Errorf("err = %+v, want %+v", err, tt.kept)
			}
		})
	}
}
