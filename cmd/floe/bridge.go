package main

import (
	"net"
	"os"

	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// runBridge connects a floe on another machine to the server here, over what
// ssh makes its stdin and stdout.
func runBridge() error {
	err := ssh.Serve(os.Stdin, os.Stdout, release(), func() (net.Conn, error) { return connect(socket.DefaultPath()) })
	if err != nil {
		return toldError{err}
	}
	return nil
}
