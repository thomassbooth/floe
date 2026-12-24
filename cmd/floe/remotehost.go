package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/adapter/store"
	"github.com/thomassbooth/floe/internal/adapter/ui"
)

// attachment is a connection to the server whose sessions this terminal shows.
type attachment struct {
	*remote.Client
	machine ui.Machine
	// link is nil for the server of this machine.
	link *ssh.Link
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

// attachOver never stops, replaces or installs anything on host.
func attachOver(host string) (*attachment, error) {
	build, err := buildID()
	if err != nil {
		return nil, err
	}
	// Until the UI has the terminal, ctrl+c must take ssh along.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	gaveUp := fmt.Errorf("gave up connecting to %s", host)
	link, err := ssh.Dial(ctx, host, os.Stderr)
	if ctx.Err() != nil && err != nil {
		return nil, gaveUp
	}
	if err != nil {
		return nil, err
	}
	hungUp := context.AfterFunc(ctx, func() { _ = link.Close() })
	client, err := remote.Dial(link, build)
	if !hungUp() {
		_ = link.Close()
		return nil, gaveUp
	}
	var other *remote.OtherBuildError
	if errors.As(err, &other) {
		return nil, otherFloeThere(host, link.Release(), other.Release)
	}
	if err != nil {
		return nil, fmt.Errorf("connect to floe on %s: %w", host, err)
	}
	client.KeepAlive()
	here, _ := store.Machine() // without one, no other machine is this one
	return &attachment{Client: client, link: link, machine: ui.Machine{
		Name:      strings.TrimPrefix(host, "ssh://"),
		Elsewhere: !client.Machine().Same(here),
	}}, nil
}

// otherFloeThere says what to do about a server on host that is another build
// than this floe. installed is the version of floe there, and running that of
// its server.
func otherFloeThere(host, installed, running string) error {
	switch {
	case installed != release():
		return fmt.Errorf(`floe on %[1]s is %[2]s, but this is floe %[3]s.
Both have to be the same: upgrade the older one, on %[1]s or here. Nothing on %[1]s was changed`, host, installed, release())
	case running != installed:
		return fmt.Errorf(`the floe server running on %[1]s is still %[2]s, though floe there is %[3]s by now.
Run "floe" on %[1]s itself to replace it: windows and layouts are kept, but the programs in them stop`, host, running, installed)
	}
	return fmt.Errorf(`floe on %[1]s is a different build of floe %[2]s.
Both have to be the same: install the same one on %[1]s and here. If they are, the server on %[1]s is an older one: running "floe" there says how to replace it`, host, installed)
}

// lost says how the connection to a machine ended, with what ssh made of it.
func (a *attachment) lost(err error) error {
	if a.link == nil || !errors.Is(err, remote.ErrLostServer) {
		return err
	}
	_ = a.link.Close()
	why := a.link.Why()
	if why != "" {
		why = " (" + why + ")"
	}
	return fmt.Errorf(`lost the connection to %[1]s%[2]s.
Everything there runs on: "floe --remote %[1]s" brings you back to it`, a.machine.Name, why)
}
