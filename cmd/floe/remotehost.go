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
	releases "github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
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
func attachTo(host string, here socket.Place) (*attachment, error) {
	if host != "" {
		return attachOver(host)
	}
	client, err := dialToAttach(here)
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
	if need := machines.NeedOf(err); need != nil && ctx.Err() == nil {
		stop() // or ctrl+c would not end the question
		return offerFloe(host, need, err)
	}
	if ctx.Err() != nil && err != nil {
		return nil, fmt.Errorf("gave up connecting to %s", host)
	}
	if err != nil {
		return nil, err
	}
	return attachedTo(host, conn), nil
}

func attachedTo(host string, conn *machines.Connection) *attachment {
	return &attachment{Client: conn.Client, far: conn, machine: ui.Machine{
		Name:      nameOf(host),
		Elsewhere: !conn.Machine().Same(thisMachine()),
	}}
}

func nameOf(host string) string { return strings.TrimPrefix(host, "ssh://") }

// offerFloe asks whether to have floe on host be what this one takes. err is why
// it is not.
func offerFloe(host string, need *machines.Need, err error) (*attachment, error) {
	name := nameOf(host)
	question, note := need.Question(name)
	switch {
	case question == "":
		return nil, errors.New(need.Advice(name))
	case !atTerminal():
		text := err.Error() + "\nAt a terminal, floe --remote " + host + " offers to " + need.Verb() + " it."
		if byHand := need.ByHand(); byHand != "" {
			text += " Or run this there:\n" + byHand
		}
		return nil, errors.New(text)
	}
	fmt.Fprintf(os.Stderr, "%s\n%s\n", question, note)
	if !confirm("Go ahead?") {
		return nil, fmt.Errorf("floe on %s was left as it is", name)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	conn, err := connector().Install(ctx, host, name, need, false, os.Stderr)
	if again := machines.NeedOf(err); again.Anew() && ctx.Err() == nil {
		stop()
		return offerFloe(host, again, err)
	}
	if err != nil {
		return nil, err
	}
	return attachedTo(host, conn), nil
}

func connector() machines.Connector {
	return machines.Connector{Build: buildID, Release: release(), Releases: releases.Default()}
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
