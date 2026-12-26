package main

import (
	"errors"
	"fmt"
	"net"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
)

type whenNotRunning int

const (
	startOne whenNotRunning = iota
	// giveUp suits a command that only acts on what is already there.
	giveUp
)

func dialServer(path string, missing whenNotRunning) (*remote.Client, error) {
	build, err := buildID()
	if err != nil {
		return nil, err
	}
	var conn net.Conn
	switch missing {
	case startOne:
		conn, err = connect(path)
	case giveUp:
		if conn, err = socket.Dial(path); err != nil && !errors.Is(err, socket.ErrUnsafe) && !errors.Is(err, socket.ErrBlocked) {
			err = socket.ErrNotRunning
		}
	}
	if err != nil {
		return nil, err
	}
	client, err := remote.Dial(conn, build)
	var other *remote.OtherBuildError
	if errors.As(err, &other) {
		return nil, otherBuildError{other}
	}
	return client, err
}

// otherBuildError tells what to do about a server of another build.
type otherBuildError struct{ *remote.OtherBuildError }

func (e otherBuildError) Error() string {
	return fmt.Sprintf(`the running floe server %s.
Run "floe kill-server" to replace it: windows and layouts are kept, but the programs in them stop`, e.what())
}

func (e otherBuildError) Unwrap() error { return e.OtherBuildError }

func (e otherBuildError) what() string {
	if e.Release == release() {
		return fmt.Sprintf("is a different build of floe %s", e.Release)
	}
	return fmt.Sprintf("is floe %s, but this is floe %s", e.Release, release())
}
