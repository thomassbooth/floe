package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/machines"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/store"
	"github.com/thomassbooth/floe/internal/adapter/ui"
	"github.com/thomassbooth/floe/internal/domain"
)

// attachment is a connection to the server whose sessions this terminal shows
// first.
type attachment struct {
	*remote.Client
	machine ui.Machine
	// far is nil for the server of this machine.
	far *machines.Connection
}

// attachTo connects to the server on host as the user names it, or with "" to
// that of this machine.
func attachTo(host, socketPath string) (*attachment, error) {
	if host != "" {
		return attachOver(host)
	}
	client, err := dialToAttach(socketPath)
	if err != nil {
		return nil, err
	}
	return &attachment{Client: client}, nil
}

func attachOver(host string) (*attachment, error) {
	// Until the UI has the terminal, ctrl+c must take ssh along.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	conn, err := connector().Connect(ctx, host, os.Stderr)
	if ctx.Err() != nil && err != nil {
		return nil, fmt.Errorf("gave up connecting to %s", host)
	}
	if err != nil {
		return nil, err
	}
	return &attachment{Client: conn.Client, far: conn, machine: ui.Machine{
		Name:      strings.TrimPrefix(host, "ssh://"),
		Elsewhere: !conn.Machine().Same(thisMachine()),
	}}, nil
}

func connector() machines.Connector {
	return machines.Connector{Build: buildID, Release: release()}
}

// thisMachine is "" if it cannot be told. Then no other machine is this one.
func thisMachine() domain.MachineID {
	id, _ := store.Machine()
	return id
}

// Close hides that of the client, which knows nothing of ssh.
func (a *attachment) Close() {
	if a.far != nil {
		a.far.Close()
		return
	}
	a.Client.Close()
}

// lost says how the connection to a machine ended, with what ssh made of it.
func (a *attachment) lost(err error) error {
	if a.far == nil || !errors.Is(err, remote.ErrLostServer) {
		return err
	}
	why := a.far.Why()
	if why != "" {
		why = " (" + why + ")"
	}
	return fmt.Errorf(`lost the connection to %[1]s%[2]s.
Everything there runs on: "floe --remote %[1]s" brings you back to it`, a.machine.Name, why)
}
