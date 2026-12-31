// Package terminal implements service.PaneHost: it runs panes in
// pseudo-terminals with a virtual screen each, and watches them for titles
// and for what coding agents in them are doing.
package terminal

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/queue"
)

// Options configures the processes a Host starts.
type Options struct {
	// Shell is started as a login shell.
	Shell string
	// Env is added to the inherited environment.
	Env []string
	// PaneEnv, when set, names a variable set to each pane's ID.
	PaneEnv string
}

// Host keeps the running panes and passes on what happens in them. Its lock
// and a pane's are never held together.
type Host struct {
	opts      Options
	shellName string
	mu        sync.Mutex // guards panes and dirty
	panes     map[domain.PaneID]*pane
	dirty     map[domain.PaneID]struct{}
	exited    chan domain.PaneExit
	changed   chan struct{}
	notices   *queue.Unbounded[domain.PaneNotice]
	watcher   *watcher
}

// NewHost returns a host with no panes. Call Close when done with it.
func NewHost(opts Options) *Host {
	h := &Host{
		opts:      opts,
		shellName: filepath.Base(opts.Shell),
		panes:     make(map[domain.PaneID]*pane),
		dirty:     make(map[domain.PaneID]struct{}),
		exited:    make(chan domain.PaneExit, 64),
		changed:   make(chan struct{}, 1),
		notices:   queue.New[domain.PaneNotice](),
	}
	h.watcher = newWatcher(h.livePanes, h.publish)
	go h.watcher.run()
	return h
}

// NameAgents has programs of the names in agents taken for coding agents,
// besides those floe knows, and none of those in others, in place of any named
// before.
func (h *Host) NameAgents(agents, others []string) {
	h.watcher.named.Store(&agentscreen.Naming{Agents: slices.Clone(agents), Others: slices.Clone(others)})
	h.watcher.wake()
}

// Close stops the host's background work and ends every pane.
func (h *Host) Close() {
	h.watcher.close()
	for _, p := range h.livePanes() {
		p.kill()
	}
}

// Spawn starts a shell, or prog when set, in dir, or else in like's
// directory, or else floe's. It returns at once; a shell that cannot start is
// reported on Exited.
func (h *Host) Spawn(id domain.PaneID, size domain.Size, dir string, like domain.PaneID, prog domain.Program) {
	size = clampSize(size)
	notify := func(kind domain.NoticeKind, text string) {
		h.notices.Push(domain.PaneNotice{Pane: id, Kind: kind, Text: text})
	}
	p := newPane(size, prog.Title(h.shellName), dir, prog, notify, h.watcher.wake)
	p.failed = func() { h.forget(id) }
	h.mu.Lock()
	h.panes[id] = p
	h.mu.Unlock()

	p.forwarding.Go(p.forwardInput)
	go h.run(id, p, dir, like, prog)
}

func (h *Host) run(id domain.PaneID, p *pane, dir string, like domain.PaneID, prog domain.Program) {
	err := p.run(func() *exec.Cmd {
		if dir == "" && like != 0 {
			dir, _ = h.WorkingDir(like)
		}
		return h.command(id, p.token, dir, prog)
	}, func() { h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeStarted}) }, func() { h.markChanged(id) })
	h.forget(id)
	h.exited <- domain.PaneExit{Pane: id, Err: err}
}

func (h *Host) forget(id domain.PaneID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.panes, id)
}

func (h *Host) command(id domain.PaneID, token, dir string, prog domain.Program) *exec.Cmd {
	cmd := exec.Command(h.opts.Shell)
	cmd.Args[0] = "-" + filepath.Base(h.opts.Shell)
	cmd.Env = os.Environ()
	if !prog.IsShell() {
		cmd = exec.Command(prog.Args[0], prog.Args[1:]...)
		if len(prog.Env) > 0 {
			cmd.Env = slices.Clone(prog.Env)
		}
	}
	cmd.Env = append(cmd.Env, h.opts.Env...)
	cmd.Env = append(cmd.Env, resumeEnv+"="+token)
	if h.opts.PaneEnv != "" {
		cmd.Env = append(cmd.Env, h.opts.PaneEnv+"="+strconv.Itoa(int(id)))
	}
	if info, err := os.Stat(dir); dir != "" && err == nil && info.IsDir() {
		cmd.Dir = dir
	}
	return cmd
}

// Resize changes a pane's screen size.
func (h *Host) Resize(id domain.PaneID, size domain.Size) {
	if p, ok := h.pane(id); ok {
		p.resize(clampSize(size))
	}
}

// SendKey types a key into a pane.
func (h *Host) SendKey(id domain.PaneID, key domain.Key) {
	if p, ok := h.pane(id); ok {
		p.sendKey(key)
	}
}

// Paste sends pasted text to a pane, bracketed if the program asked for it.
func (h *Host) Paste(id domain.PaneID, text string) {
	if p, ok := h.pane(id); ok {
		p.paste(text)
	}
}

// ReadsPrompts reports whether the agent in a pane has begun to read keys. Those
// that give no sign of it are taken to. It goes by called only if the program in
// front is none that floe knows.
func (h *Host) ReadsPrompts(id domain.PaneID, called string) bool {
	p, ok := h.pane(id)
	if ok {
		called = cmp.Or(p.agentKind(), called)
	}
	if agent, _ := harness.Named(called); !agent.Pastes {
		return true
	}
	return ok && p.wantsPaste()
}

// Prompt pastes text and presses enter, unless the pane's screen shows its agent
// waiting for an answer. It takes called as ReadsPrompts does, and reports
// whether it typed.
func (h *Host) Prompt(id domain.PaneID, called, text string) bool {
	p, ok := h.pane(id)
	return !ok || p.prompt(called, text)
}

// Dialog reads what the agent on a pane's screen asks, and the screen's version
// for TypeAt.
func (h *Host) Dialog(id domain.PaneID) (d domain.Dialog, version uint64, ok bool) {
	p, alive := h.pane(id)
	if !alive {
		return domain.Dialog{}, 0, false
	}
	driver, known := agentscreen.DriverFor(p.agentKind())
	if !known {
		return domain.Dialog{}, 0, false
	}
	rows, version := p.screen()
	if found := driver.Read(rows); found != nil {
		return *found, version, true
	}
	return domain.Dialog{}, version, false
}

// TypeAt pastes text, or with none types key, only if the pane's screen is
// still at the version Dialog gave.
func (h *Host) TypeAt(id domain.PaneID, version uint64, key domain.Key, text string) bool {
	p, ok := h.pane(id)
	return ok && p.typeAt(version, key, text)
}

// TypeLine types a line and enter into a pane's shell, unless that has yet to deal
// with one typed before, and reports whether it did.
func (h *Host) TypeLine(id domain.PaneID, line string) bool {
	p, ok := h.pane(id)
	return ok && p.typeLine(line)
}

// AtPrompt reports whether a pane's shell is in the foreground or has yet to
// start. A pane running a program is never at a prompt.
func (h *Host) AtPrompt(id domain.PaneID) (atPrompt, known bool) {
	p, ok := h.pane(id)
	if !ok {
		return false, false
	}
	now := p.snapshot()
	switch {
	case !p.shell:
		return false, true
	case now.pid == 0:
		return true, true
	}
	pgid, ok := foreground(now.pty)
	if !ok {
		return false, false
	}
	return pgid == now.pid, true
}

// Running names what runs in the panes, leaving out those whose shell is at its
// prompt with no jobs in the background. It asks the system, so it can be slow.
func (h *Host) Running() (map[domain.PaneID]string, error) {
	sessions, err := process.BySession()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	out := make(map[domain.PaneID]string)
	for id, p := range h.livePanes() {
		if name := p.running(sessions); name != "" {
			out[id] = name
		}
	}
	return out, nil
}

// SetAgentDir takes only an absolute directory.
func (h *Host) SetAgentDir(id domain.PaneID, dir string) {
	if p, ok := h.pane(id); ok && filepath.IsAbs(dir) {
		p.setAgentDir(dir)
	}
}

// Kill hangs up a pane's shell, killing it if it does not exit in time.
func (h *Host) Kill(id domain.PaneID) {
	if p, ok := h.pane(id); ok {
		p.kill()
	}
}

// View implements service.PaneHost.
func (h *Host) View(id domain.PaneID, top int) (domain.Grid, domain.PaneState, bool) {
	p, ok := h.pane(id)
	if !ok {
		return domain.Grid{}, domain.PaneState{}, false
	}
	g, state := p.view(top)
	return g, state, true
}

// Text implements service.PaneHost.
func (h *Host) Text(id domain.PaneID, from, to domain.Place, lines bool) (string, bool) {
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	return p.text(from, to, lines), true
}

// Search implements service.PaneHost.
func (h *Host) Search(ctx context.Context, id domain.PaneID, query string) (matches []domain.Match, more, ok bool) {
	p, ok := h.pane(id)
	if !ok {
		return nil, false, false
	}
	matches, more = p.search(ctx, query)
	return matches, more, true
}

// State describes a pane's history and screen mode.
func (h *Host) State(id domain.PaneID) (domain.PaneState, bool) {
	p, ok := h.pane(id)
	if !ok {
		return domain.PaneState{}, false
	}
	return p.state(), true
}

// SendMouse passes a mouse event to a pane's program if it asked for that
// kind.
func (h *Host) SendMouse(id domain.PaneID, ev domain.MouseEvent) {
	if p, ok := h.pane(id); ok {
		p.sendMouse(ev)
	}
}

// WorkingDir returns a pane's directory: the one its shell last reported,
// or the start directory before it starts, or else the OS's answer.
func (h *Host) WorkingDir(id domain.PaneID) (string, bool) {
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	now := p.snapshot()
	switch {
	case now.oscDir != "":
		return now.oscDir, true
	case now.pid == 0:
		return now.startDir, now.startDir != ""
	}
	return workingDir(now.pid)
}

// Notices implements service.PaneHost.
func (h *Host) Notices() <-chan struct{} { return h.notices.Ready() }

// TakeNotices implements service.PaneHost.
func (h *Host) TakeNotices() []domain.PaneNotice { return h.notices.Drain() }

// Exited implements service.PaneHost.
func (h *Host) Exited() <-chan domain.PaneExit { return h.exited }

// Changed implements service.PaneHost.
func (h *Host) Changed() <-chan struct{} { return h.changed }

// TakeChanged implements service.PaneHost.
func (h *Host) TakeChanged() []domain.PaneID {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]domain.PaneID, 0, len(h.dirty))
	for id := range h.dirty {
		out = append(out, id)
	}
	clear(h.dirty)
	return out
}

func (h *Host) pane(id domain.PaneID) (*pane, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.panes[id]
	return p, ok
}

func (h *Host) livePanes() map[domain.PaneID]*pane {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.panes)
}

// publish passes on the watcher's notices, less those of panes that ended
// while it looked.
func (h *Host) publish(notices []domain.PaneNotice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, n := range notices {
		if _, alive := h.panes[n.Pane]; alive {
			h.notices.Push(n)
		}
	}
}

func (h *Host) markChanged(id domain.PaneID) {
	h.mu.Lock()
	h.dirty[id] = struct{}{}
	h.mu.Unlock()
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

func clampSize(s domain.Size) domain.Size {
	return domain.Size{W: max(s.W, 1), H: max(s.H, 1)}
}

// ErrNoShell is returned by DefaultShell when no shell can be found.
var ErrNoShell = errors.New("no shell found")

// DefaultShell returns $SHELL, falling back to /bin/sh.
func DefaultShell() (string, error) {
	for _, s := range []string{os.Getenv("SHELL"), "/bin/sh"} {
		if s == "" {
			continue
		}
		if _, err := os.Stat(s); err == nil {
			return s, nil
		}
	}
	return "", ErrNoShell
}
