package main

import (
	"errors"
	"net"
	"os"

	releases "github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// runBridge connects a floe on another machine to the server here, over what
// ssh makes its stdin and stdout.
func runBridge(args []string) error {
	err := ssh.Serve(os.Stdin, os.Stdout, release(), func() (net.Conn, error) {
		path := socket.DefaultPath()
		if len(args) > 0 && args[0] == ssh.ReplaceWord {
			if err := replaceOlder(path); err != nil {
				return nil, err
			}
		}
		return connect(path)
	})
	if err != nil {
		return toldError{err}
	}
	return nil
}

// replaceOlder ends the server of an older release, which whoever is at the
// other machine has agreed to. Any other is left alone.
func replaceOlder(path string) error {
	if _, err := socket.ServerPID(path); err != nil {
		return nil // there is none, which connect sees to
	}
	found, err := surveyServer(path)
	if err != nil {
		return err
	}
	if !releases.Newer(release(), found.Release) {
		return nil
	}
	if err := killServer(); err != nil && !errors.Is(err, socket.ErrNotRunning) {
		return err
	}
	return nil
}
