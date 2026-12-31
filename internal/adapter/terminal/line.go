package terminal

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// lineSettle is how long after an enter the shell is not asked about yet, as on
// Linux what is typed gets to the other end of a terminal a moment later. A shell
// that does not edit its lines has to sleep for as long without a break.
const lineSettle = 50 * time.Millisecond

// drainSettle is how long an unbroken sleep of a shell has to be that may be
// waiting for its output to be read. macOS wakes it up to 160 ms after that was.
const drainSettle = 400 * time.Millisecond

// lineEditors are shells that always edit their lines, known by name for one that
// was not yet seen to.
var lineEditors = []string{"bash", "zsh", "tcsh"}

// lineEditing is what floe knows of how a pane's shell reads its lines, which
// tells the shell at its prompt from a command of its own that reads one, such
// as read.
type lineEditing struct {
	// enteredAt is when enter was last typed, or zero.
	enteredAt time.Time
	// raw is set once the shell was seen to edit lines itself, as nearly all do,
	// and pastes once it asked for bracketed paste while it did.
	raw, pastes bool
	// taken is set once bracketed paste was turned off after the last enter, as
	// shells that ask for it do when they take a line.
	taken bool
	// workers are the shell's children in its own group when the first line was
	// entered. Those that a bash starts from its startup files stay there.
	workers []int
	// idle is how often the shell had slept when it first looked to be at a prompt
	// that has to last, and idleSince is when that was.
	idle      uint64
	idleSince time.Time
}

// lineState is how the terminal of a pane passes on what is typed.
type lineState struct {
	// raw is set while keys go to the program one by one, not line by line.
	raw bool
	// unread is how much has been typed that no program has read.
	unread int
	// unshown is how much a program has printed that floe has yet to read. A shell
	// that stops editing a line sleeps until that is none.
	unshown int
}

// entered must be called with p.mu held, before an enter is typed: after it the
// shell may no longer read a line.
func (p *pane) entered() {
	first := p.lines.enteredAt.IsZero()
	p.lines.enteredAt, p.lines.idleSince = time.Now(), time.Time{}
	if first && p.pty != nil {
		p.lines.workers, _, _ = shellProcesses(p.cmd.Process.Pid)
	}
	if !p.shellAlone() {
		return
	}
	if s, ok := readLineState(p.pty); ok && s.raw {
		p.lines.raw, p.lines.pastes = true, p.pasteMode
	}
	// A shell that has asked for bracketed paste, and has it off, is at work on a
	// line that it took. Before it first asks, it is still starting.
	if p.pasteMode || !p.lines.pastes {
		p.lines.taken = false
	}
}

// shellPastes must be called with p.mu held. fish edits lines a while before it
// asks for bracketed paste, and keeps to itself what is typed until then.
func (p *pane) shellPastes() bool {
	return p.lines.pastes || p.name == "fish"
}

// shellAlone reports whether what the terminal is told now can only be from the
// shell itself. It must be called with p.mu held.
func (p *pane) shellAlone() bool {
	if !p.shell || !p.shellInFront() {
		return false
	}
	group, _, ok := shellProcesses(p.cmd.Process.Pid)
	return ok && !p.hasCommand(group)
}

// hasCommand reports whether the shell runs a command among its children in its own
// group, as it does for $(...). Such a one can edit lines as the shell does. What
// has detached itself, as fish does to look for completions, is no child.
func (p *pane) hasCommand(group []int) bool {
	group = slices.DeleteFunc(group, func(pid int) bool { return slices.Contains(p.lines.workers, pid) })
	if len(group) == 0 {
		return false
	}
	// bash also keeps in its group what it goes on beside, for as long as that
	// lasts: the tee of exec > >(tee log).
	shell := p.cmd.Process.Pid
	name, _ := processName(shell)
	return name != "bash" || waitsForChild(shell, group)
}

// shellInFront must be called with p.mu held.
func (p *pane) shellInFront() bool {
	if p.pty == nil {
		return false
	}
	pgid, ok := foreground(p.pty)
	return ok && pgid == p.cmd.Process.Pid
}

// typeLine types a line and enter, unless readsLine says no.
func (p *pane) typeLine(line string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.readsLine() {
		return false
	}
	p.typedInto = true
	p.motion.Typed(time.Now())
	p.entered()
	p.emu.Paste(pastable(line))
	p.emu.SendKey(toVTKey(domain.Key{Code: domain.KeyEnter}))
	return true
}

// readsLine reports whether the shell has dealt with every line typed so far and
// waits for the next, going by what the system says of it: it is in front, has
// nothing left to read, and sleeps. That also holds while the shell waits for a
// command that it has yet to put in front, or runs in its own place, so how the
// terminal passes on keys has to be as it is at the prompt. A shell nobody has
// entered a line into may still be starting. It must be called with p.mu held.
func (p *pane) readsLine() bool {
	switch {
	case p.lines.enteredAt.IsZero():
		return true
	case p.pty == nil, p.unsent.Load() > 0, p.undrawn.Load() > 0, time.Since(p.lines.enteredAt) < lineSettle:
		return false
	}
	// These are several questions, and all of the answers hold at once only if the
	// shell did not run in between.
	pid := p.cmd.Process.Pid
	before, asleep := sleeping(pid)
	if !asleep {
		return false
	}
	atPrompt, lasting := p.promptState(pid)
	if after, asleep := sleeping(pid); !atPrompt || !asleep || before != after {
		return false
	}
	if p.lines.idleSince.IsZero() || p.lines.idle != before {
		p.lines.idle, p.lines.idleSince = before, time.Now()
	}
	return time.Since(p.lines.idleSince) >= lasting
}

// promptState is what readsLine asks while the shell sleeps, and lasting is
// how long that sleep has to be for the answer to count.
func (p *pane) promptState(pid int) (atPrompt bool, lasting time.Duration) {
	s, ok := readLineState(p.pty)
	if !ok || s.unread > 0 || s.unshown > 0 {
		return false, 0
	}
	group, starting, ok := shellProcesses(pid)
	if !ok || p.hasCommand(group) {
		return false, 0
	}
	switch {
	case s.raw && p.shellPastes():
		return p.pasteMode && p.lines.taken && p.shellInFront(), 0
	case s.raw && p.emu.CursorPosition().X > 0:
		return p.shellInFront(), 0
	case s.raw:
		// Without a prompt before the cursor, the last it printed may be the end of
		// the line that it just took, which it waits for before it runs that.
		return p.shellInFront(), drainSettle
	}
	if name, _ := processName(pid); p.lines.raw || p.shellPastes() || slices.Contains(lineEditors, name) {
		return false, 0
	}
	// A shell without an editor for its lines, such as dash, leaves the terminal
	// as it is for its commands, so only its processes tell. A command puts itself
	// in front before it becomes a program, so what is in front is asked last. On
	// macOS one that has ended is gone a moment before its shell wakes.
	return !starting && p.shellInFront(), lineSettle
}
