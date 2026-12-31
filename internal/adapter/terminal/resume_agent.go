package terminal

import (
	"time"

	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
)

// readsLinesWait is for shells that never say they read a line, such as sh.
const readsLinesWait = 2 * time.Second

// Resume has a new pane's shell bring back an agent's conversation, if floe
// knows how to for its kind. Typed into the shell, it finds the agent as the user
// does, aliases included, and leaves the shell when the agent exits.
func (h *Host) Resume(id domain.PaneID, c domain.Conversation) {
	defer h.use()()
	line, known := agentscreen.ResumeCommand(c)
	p, alive := h.pane(id)
	if known && alive {
		p.resuming.Store(true)
		go p.typeFirst(line)
	}
}

// typeFirst runs a command in the pane's shell once that reads lines, which
// would show it twice if it came before. It leaves a shell alone that someone
// has typed into by then.
func (p *pane) typeFirst(line string) {
	defer p.resuming.Store(false)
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
	p.entered()
	p.emu.Paste(line)
	p.emu.SendKey(toVTKey(domain.Key{Code: domain.KeyEnter}))
}
