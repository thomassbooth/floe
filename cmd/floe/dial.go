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
		if conn, err = socket.Dial(path); err != nil {
			err = socket.ErrNotRunning
		}
	}
	if err != nil {
		return nil, err
	}
	client, err := remote.Dial(conn, build)
	var other *remote.OtherBuildError
	if errors.As(err, &other) {
		return nil, otherBuild(other.Release)
	}
	return client, err
}

func otherBuild(server string) error {
	what := fmt.Sprintf("is floe %s, but this is floe %s", server, release())
	if server == release() {
		what = fmt.Sprintf("is a different build of floe %s", server)
	}
	return fmt.Errorf(`the running floe server %s.
Run "floe kill-server" to replace it: windows and layouts are kept, but the programs in them stop`, what)
}
