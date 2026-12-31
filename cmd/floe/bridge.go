package main

import (
	"errors"
	"net"
	"os"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/machines"
	releases "github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// runBridge connects a floe on another machine to the server here, over what
// ssh makes its stdin and stdout.
func runBridge(args []string) error {
	replace, programs, err := ssh.Replaces(args)
	if err != nil {
		return err
	}
	err = ssh.Serve(os.Stdin, os.Stdout, release(), func() (net.Conn, error) {
		at := defaultPlace()
		if replace {
			if err := replaceOlder(at, programs); err != nil {
				return nil, err
			}
		}
		return connect(at)
	})
	if err != nil {
		return toldError{err}
	}
	return nil
}

// replaceOlder ends the server of an older release, which whoever is at the
// other machine has agreed to if it runs no more than so many programs, or
// ssh.AnyNumber. Any other is left alone.
func replaceOlder(at socket.Place, programs int) error {
	// Another can have replaced it by the time it has answered, so only this one is
	// stopped.
	server, err := at.Find()
	if err != nil {
		return nil // there is none, which connect sees to
	}
	found, err := surveyServer(at)
	if err != nil {
		return err
	}
	if !releases.Newer(release(), found.Release) {
		return nil
	}
	if runs := machines.Programs(found.Running); programs != ssh.AnyNumber && (!found.Known || runs > programs) {
		return &ssh.KeptError{Release: found.Release, Programs: runs, Known: found.Known}
	}
	if err := endServer(server); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
