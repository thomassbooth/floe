package main

import (
	"log"

	"github.com/thomassbooth/floe/internal/adapter/handover"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
)

// windowGates are the gates of all windows. Without a folder for them there are none: floe then
// works all the same, but not from inside a sandbox.
type windowGates struct {
	served *remote.Gates
	// began is closed once confine is set. Whoever connects waits for that.
	began   chan struct{}
	confine func(pane domain.PaneID, peer int) remote.Confined
}

// openGates goes on with the gates of the server before this one, if there was one. That has to
// come before its windows are taken over, as one can be over at once and its gate with it.
func openGates(path string, from *handover.State) *windowGates {
	g := &windowGates{began: make(chan struct{})}
	make := socket.NewGates
	if from != nil && len(from.Gates) > 0 {
		make = socket.OpenGates
	}
	sockets, err := make(path)
	if err != nil {
		log.Print("floe cannot be reached from inside a sandbox: ", err)
		return g
	}
	g.served = remote.NewGates(sockets, func(pane domain.PaneID, peer int) remote.Confined {
		<-g.began
		return g.confine(pane, peer)
	})
	if from == nil {
		return g
	}
	for _, held := range from.Gates {
		if err := g.served.Adopt(remote.HeldGate(held)); err != nil {
			log.Printf("pane %d cannot be reached from inside a sandbox any more: %v", held.Pane, err)
		}
	}
	return g
}

// begin lets those who connect ask of the service.
func (g *windowGates) begin(confine func(pane domain.PaneID, peer int) remote.Confined) {
	g.confine = confine
	close(g.began)
}

// paneEnv makes a pane's gate. It names none if that fails, so that the pane does not go by
// one that floe itself was started with.
func (g *windowGates) paneEnv(pane domain.PaneID) []string {
	if g.served == nil {
		return []string{gateEnv + "="}
	}
	path, err := g.served.Open(pane)
	if err != nil {
		log.Printf("pane %d cannot be reached from inside a sandbox: %v", pane, err)
		path = ""
	}
	return []string{gateEnv + "=" + path}
}

func (g *windowGates) close(pane domain.PaneID) {
	if g.served != nil {
		g.served.Close(pane)
	}
}

func (g *windowGates) shutdown() {
	if g.served != nil {
		g.served.Shutdown()
	}
}

func (g *windowGates) hold() (held []handover.Gate, goOn func(), err error) {
	if g.served == nil {
		return nil, func() {}, nil
	}
	gates, goOn, err := g.served.Hold()
	for _, one := range gates {
		held = append(held, handover.Gate(one))
	}
	return held, goOn, err
}
