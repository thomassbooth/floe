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
type windowGates struct{ served *remote.Gates }

func openGates(path string, from *handover.State, confine func(pane domain.PaneID, peer int) remote.Confined) *windowGates {
	make := socket.NewGates
	if from != nil && len(from.Gates) > 0 {
		make = socket.OpenGates
	}
	sockets, err := make(path)
	if err != nil {
		log.Print("floe cannot be reached from inside a sandbox: ", err)
		return &windowGates{}
	}
	return &windowGates{served: remote.NewGates(sockets, confine)}
}

// takeOver goes on with the gates of the server before this one. It comes before any window of
// that can be over.
func (g *windowGates) takeOver(from *handover.State) {
	if from == nil || g.served == nil {
		return
	}
	for _, held := range from.Gates {
		if err := g.served.Adopt(remote.HeldGate(held)); err != nil {
			log.Printf("pane %d cannot be reached from inside a sandbox any more: %v", held.Pane, err)
		}
	}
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
