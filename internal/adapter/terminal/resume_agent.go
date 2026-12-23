package terminal

import (
	"regexp"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// resumeCommands are what brings back a conversation of each kind of agent,
// with its ID to follow.
var resumeCommands = map[string]string{
	harness.Claude: "claude --resume ",
}

// conversationID leaves out all that a shell gives a meaning, and what an agent
// would take for an option.
var conversationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// readsLinesWait is for shells that never say they read a line, such as sh.
const readsLinesWait = 2 * time.Second

// Resume has a new pane's shell bring back an agent's conversation, if floe
// knows how to for its kind. Typed into the shell, it finds the agent as the user
// does, aliases included, and leaves the shell when the agent exits.
func (h *Host) Resume(id domain.PaneID, c domain.Conversation) {
	command, known := resumeCommands[c.Kind]
	p, alive := h.pane(id)
	if known && alive && conversationID.MatchString(c.ID) {
		go p.typeFirst(command + c.ID)
	}
}

// typeFirst runs a command in the pane's shell once that reads lines, which
// would show it twice if it came before. It leaves a shell alone that someone
// has typed into by then.
func (p *pane) typeFirst(line string) {
	select {
	case <-p.readsLines:
	case <-time.After(readsLinesWait):
	case <-p.done:
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.typedInto || p.killed {
		return
	}
	p.emu.Paste(line)
	p.emu.SendKey(toVTKey(domain.Key{Code: domain.KeyEnter}))
}
