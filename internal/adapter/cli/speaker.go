package cli

import (
	"slices"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/observed"
)

// SpeakerOf returns what tells, for a kind of agent, which process it is that speaks through
// floe's own command in the process peer, and those above it. It is for the server to know of
// one that it does not trust, and goes only by what the system says as it is called.
func SpeakerOf(peer, server int) func(kind string) observed.Origin {
	above := process.Ancestors(peer)
	// The server and what it runs in are above every window, so an agent that passed
	// for one of them would be taken to run those of all others.
	if i := slices.IndexFunc(above, func(p observed.Process) bool { return p.PID == server }); i >= 0 {
		above = above[:i]
	}
	return func(kind string) observed.Origin {
		who := observed.Origin{Harness: kind, Outer: above}
		h, known := hooks.HarnessNamed(kind)
		from := above
		switch {
		case !known:
			return who // it may be any of them
		case h.Read != nil:
			from = h.AgentOf(above, process.Args)
		}
		// A plugin of floe's runs the command itself.
		if len(from) > 0 {
			who.Process, who.Outer = from[0], from[1:]
		}
		return who
	}
}

// InsideSandbox changes the command of a program that is to start in a sandbox of floe's to
// what it needs there, if it is an agent that needs anything.
func InsideSandbox(command []string) []string { return hooks.InsideSandbox(command) }
