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
	"sync/atomic"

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
	// PaneOpens, when set, returns what else to put in the environment of a pane's
	// program, which is about to start. PaneOver is told once that is over, also if it
	// never ran.
	PaneOpens func(domain.PaneID) []string
	PaneOver  func(domain.PaneID)
	// Sandbox, when set, returns how to start a pane's program in a sandbox, with the pane's
	// terminal handed on to the program, given the folder and the environment that it would
	// have had outside. Without it, or if it fails, a program that is to be in a sandbox
	// does not start. PaneOpens is not asked about such a pane, and PaneOver is told of it
	// all the same.
	Sandbox func(id domain.PaneID, dir string, prog domain.Program, env []string) (Sandboxed, error)
	// MakesSandbox, when set, says whether a command line is that of a program that makes a
	// sandbox. What runs beside one that the user typed in a pane sets the clipboard only if
	// AllowClipboard said so.
	MakesSandbox func(args []string) bool
	// HeldHead, when set, returns the HEAD file of the repository that is held for a folder
	// that a sandbox works in: the one that whoever makes sandboxes vouches for. Without
	// it a window in a sandbox shows no branch.
	HeldHead func(dir string) (string, bool)
	// Unboxed, when set, returns the command line of a program that says why a pane is in
	// no sandbox, and becomes the user's shell only once the user asks it to. A pane that
	// was to start in a sandbox and can get none runs it in place of its program, unless
	// it was opened from inside a sandbox. Without it such a pane does not start.
	Unboxed func(why string) []string
}

// Sandboxed is the command that starts a program in a sandbox: its absolute path and its
// arguments, its environment and the folder to start it in. Root is the folder of the project
// that the sandbox is for, which nothing inside can change.
type Sandboxed struct {
	Args, Env []string
	Dir       string
	Root      string
}

// ErrNoSandbox is why a program that is to be in a sandbox does not start on a host that
// has no way to make one.
var ErrNoSandbox = errors.New("this floe has no way to start a sandbox")

// ErrNoFolder is why a program that is to be in a sandbox does not start without a folder
// that is there.
var ErrNoFolder = errors.New("floe knows no folder for this window that is there")

// Host keeps the running panes and passes on what happens in them. Its lock
// and a pane's are never held together.
type Host struct {
	opts      Options
	shellName string
	// using is held shared by all that looks at panes or waits for their processes,
	// and by HandOver alone until TakeBack: see handover.go. It comes before every
	// other lock.
	using sync.RWMutex
	// held are the panes that HandOver let go of.
	held   []heldPane
	reaper *reaper
	// copies is set if programs in a sandbox may set the clipboard.
	copies  atomic.Bool
	mu      sync.Mutex // guards panes and dirty
	panes   map[domain.PaneID]*pane
	dirty   map[domain.PaneID]struct{}
	exited  chan domain.PaneExit
	changed chan struct{}
	notices *queue.Unbounded[domain.PaneNotice]
	watcher *watcher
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
	h.reaper = newReaper(&h.using)
	go h.reaper.run()
	h.watcher = newWatcher(&h.using, h.livePanes, h.publish)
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

// Close stops the host's background work and ends every pane, with all that was started
// there. It returns once that is over, as nobody would end what is left when floe has gone.
func (h *Host) Close() {
	h.watcher.close()
	defer h.use()()
	panes := h.livePanes()
	// Found first, as a shell takes with it what tells that its jobs were its own.
	started := programsOf(panes)
	for _, p := range panes {
		p.kill()
	}
	started.end()
	h.reaper.close()
}

// Spawn starts a shell, or prog when set, in dir, or else in like's
// directory, or else floe's. It returns at once; a shell that cannot start is
// reported on Exited.
func (h *Host) Spawn(id domain.PaneID, size domain.Size, dir string, like domain.PaneID, prog domain.Program) {
	p := newPane(clampSize(size), prog.Title(h.shellName), dir, prog, h.notifier(id), h.watcher.wake)
	p.copies, p.makesSandbox, p.held = &h.copies, h.opts.MakesSandbox, h.opts.HeldHead
	h.add(id, p)
	go h.run(id, p, dir, like, prog)
}

func (h *Host) notifier(id domain.PaneID) func(domain.NoticeKind, string) {
	return func(kind domain.NoticeKind, text string) {
		h.notices.Push(domain.PaneNotice{Pane: id, Kind: kind, Text: text})
	}
}

func (h *Host) add(id domain.PaneID, p *pane) {
	h.mu.Lock()
	h.panes[id] = p
	h.mu.Unlock()
	p.forwarding.Go(p.forwardInput)
}

func (h *Host) run(id domain.PaneID, p *pane, dir string, like domain.PaneID, prog domain.Program) {
	ours, err := p.run(func() (*exec.Cmd, error) {
		if dir == "" && like != 0 {
			dir, _ = h.dirNow(like)
		}
		cmd, err := h.command(id, p, dir, prog)
		if err == nil || !prog.Sandbox || prog.Join != 0 || h.opts.Unboxed == nil {
			return cmd, err
		}
		// Never the program itself, which was not to run outside of a sandbox.
		p.unbox()
		h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeNoSandbox, Text: err.Error()})
		return h.command(id, p, dir, domain.Program{Args: h.opts.Unboxed(err.Error()), Env: os.Environ()})
	}, func(pid int) {
		h.reaper.watch(pid, p.exited)
		h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeStarted})
	}, func() { h.markChanged(id) })
	if ours {
		h.over(id, err)
	}
}

func (h *Host) over(id domain.PaneID, err error) {
	if h.opts.PaneOver != nil {
		h.opts.PaneOver(id)
	}
	h.forget(id)
	h.exited <- domain.PaneExit{Pane: id, Err: err}
}

func (h *Host) forget(id domain.PaneID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.panes, id)
}

func (h *Host) command(id domain.PaneID, p *pane, dir string, prog domain.Program) (*exec.Cmd, error) {
	token := p.token
	cmd := exec.Command(h.opts.Shell)
	cmd.Args[0] = "-" + filepath.Base(h.opts.Shell)
	cmd.Env = os.Environ()
	if !prog.IsShell() {
		cmd = exec.Command(prog.Args[0], prog.Args[1:]...)
		switch {
		case len(prog.Env) > 0:
			cmd.Env = slices.Clone(prog.Env)
		case prog.Sandbox:
			// One that is opened from inside a sandbox comes without an environment, and
			// fsb needs the user's own to find the project. It passes on little of it.
			cmd.Env = os.Environ()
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
	if prog.Sandbox {
		return h.sandboxed(id, p, cmd, prog)
	}
	if h.opts.PaneOpens != nil {
		cmd.Env = append(cmd.Env, h.opts.PaneOpens(id)...)
	}
	return cmd, nil
}

// sandboxed is the command that starts prog in a sandbox, in place of the one that would
// start it outside. It is the first program of the pane's terminal, and not a shell's child,
// as that which makes the sandbox hands its terminal on only then.
func (h *Host) sandboxed(id domain.PaneID, p *pane, plain *exec.Cmd, prog domain.Program) (*exec.Cmd, error) {
	if h.opts.Sandbox == nil {
		return nil, ErrNoSandbox
	}
	// The folder says what the sandbox lets its program write, so there is none in place of
	// one that is not named or no longer there, such as the folder that floe runs in.
	if plain.Dir == "" {
		return nil, ErrNoFolder
	}
	start, err := h.opts.Sandbox(id, plain.Dir, prog, plain.Env)
	if err != nil {
		return nil, err
	}
	if len(start.Args) == 0 || !filepath.IsAbs(start.Args[0]) {
		return nil, ErrNoSandbox
	}
	p.mu.Lock()
	p.root = start.Root
	p.mu.Unlock()
	cmd := exec.Command(start.Args[0], start.Args[1:]...)
	cmd.Env, cmd.Dir = start.Env, start.Dir
	return cmd, nil
}

// AllowClipboard says whether programs in a sandbox may set the clipboard, which they may not
// until it is called.
func (h *Host) AllowClipboard(allowed bool) { h.copies.Store(allowed) }

// ProcessDir returns the folder that the first process of a pane is in, as the system has
// it. Unlike WorkingDir it does not go by what a program in the pane printed.
func (h *Host) ProcessDir(id domain.PaneID) (string, bool) {
	defer h.use()()
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	now := p.snapshot()
	if now.pid == 0 {
		return "", false
	}
	return workingDir(now.pid)
}

// PaneOf returns the pane whose first process is one of pids, or 0 if there is none.
func (h *Host) PaneOf(pids []int) domain.PaneID {
	defer h.use()()
	for id, p := range h.livePanes() {
		if now := p.snapshot(); now.pid != 0 && slices.Contains(pids, now.pid) {
			return id
		}
	}
	return 0
}

// Resize changes a pane's screen size.
func (h *Host) Resize(id domain.PaneID, size domain.Size) {
	defer h.use()()
	if p, ok := h.pane(id); ok {
		p.resize(clampSize(size))
	}
}

// SendKey types a key into a pane.
func (h *Host) SendKey(id domain.PaneID, key domain.Key) {
	defer h.use()()
	if p, ok := h.pane(id); ok {
		p.sendKey(key)
	}
}

// StartShell implements service.PaneHost.
func (h *Host) StartShell(id domain.PaneID) bool {
	defer h.use()()
	p, ok := h.pane(id)
	return ok && p.startShell()
}

// Paste sends pasted text to a pane, bracketed if the program asked for it.
func (h *Host) Paste(id domain.PaneID, text string) {
	defer h.use()()
	if p, ok := h.pane(id); ok {
		p.paste(text)
	}
}

// ReadsPrompts reports whether the agent in a pane has begun to read keys. Those
// that give no sign of it are taken to. It goes by called only if the program in
// front is none that floe knows.
func (h *Host) ReadsPrompts(id domain.PaneID, called string) bool {
	defer h.use()()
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
	defer h.use()()
	p, ok := h.pane(id)
	return !ok || p.prompt(called, text)
}

// Dialog reads what the agent on a pane's screen asks, and the screen's version
// for TypeAt.
func (h *Host) Dialog(id domain.PaneID) (d domain.Dialog, version uint64, ok bool) {
	defer h.use()()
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
	defer h.use()()
	p, ok := h.pane(id)
	return ok && p.typeAt(version, key, text)
}

// TypeLine types a line and enter into a pane's shell, unless that has yet to deal
// with one typed before, and reports whether it did.
func (h *Host) TypeLine(id domain.PaneID, line string) bool {
	defer h.use()()
	p, ok := h.pane(id)
	return ok && p.typeLine(line)
}

// AtPrompt reports whether a pane's shell is in the foreground or has yet to
// start. A pane running a program is never at a prompt.
func (h *Host) AtPrompt(id domain.PaneID) (atPrompt, known bool) {
	defer h.use()()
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
	// A shell in a sandbox that is not in front yet is still starting.
	return pgid == now.own || now.own == 0, true
}

// Running names what runs in the panes, leaving out those whose shell is at its
// prompt with no jobs in the background. It asks the system, so it can be slow.
func (h *Host) Running() (map[domain.PaneID]string, error) {
	defer h.use()()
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
	defer h.use()()
	if p, ok := h.pane(id); ok && filepath.IsAbs(dir) {
		p.setAgentDir(dir)
	}
}

// Kill hangs up a pane's shell, killing it if it does not exit in time.
func (h *Host) Kill(id domain.PaneID) {
	defer h.use()()
	if p, ok := h.pane(id); ok {
		p.kill()
	}
}

// View implements service.PaneHost.
func (h *Host) View(id domain.PaneID, top int) (domain.Grid, domain.PaneState, bool) {
	defer h.use()()
	p, ok := h.pane(id)
	if !ok {
		return domain.Grid{}, domain.PaneState{}, false
	}
	g, state := p.view(top)
	return g, state, true
}

// Text implements service.PaneHost.
func (h *Host) Text(id domain.PaneID, from, to domain.Place, lines bool) (string, bool) {
	defer h.use()()
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	return p.text(from, to, lines), true
}

// Search implements service.PaneHost.
func (h *Host) Search(ctx context.Context, id domain.PaneID, query string) (matches []domain.Match, more, ok bool) {
	defer h.use()()
	p, ok := h.pane(id)
	if !ok {
		return nil, false, false
	}
	matches, more = p.search(ctx, query)
	return matches, more, true
}

// State describes a pane's history and screen mode.
func (h *Host) State(id domain.PaneID) (domain.PaneState, bool) {
	defer h.use()()
	p, ok := h.pane(id)
	if !ok {
		return domain.PaneState{}, false
	}
	return p.state(), true
}

// SendMouse passes a mouse event to a pane's program if it asked for that
// kind.
func (h *Host) SendMouse(id domain.PaneID, ev domain.MouseEvent) {
	defer h.use()()
	if p, ok := h.pane(id); ok {
		p.sendMouse(ev)
	}
}

// WorkingDir returns the directory to open a pane in again: the one its shell last reported,
// or the start directory before it starts, or else the OS's answer. For a pane in a sandbox
// it is the root of the sandbox's project and never what a program in it says or does, as
// the sandbox that is started there lets the program write there.
func (h *Host) WorkingDir(id domain.PaneID) (string, bool) {
	defer h.use()()
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	now := p.snapshot()
	if now.boxed {
		return now.root, now.root != ""
	}
	return now.dir()
}

// dirNow is the directory that a pane's program is in, for a pane that is opened beside it.
// That of a pane in a sandbox counts only inside its project, and is never one it printed.
func (h *Host) dirNow(id domain.PaneID) (string, bool) {
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	now := p.snapshot()
	if !now.boxed {
		return now.dir()
	}
	if now.own != 0 {
		if dir, ok := workingDir(now.own); ok && inside(now.root, dir) {
			return dir, true
		}
	}
	return now.root, now.root != ""
}

// inside reports whether dir is root or a folder in it, with links followed.
func inside(root, dir string) bool {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || root == "" {
		return false
	}
	if to, err := filepath.EvalSymlinks(root); err == nil {
		root = to
	}
	rel, err := filepath.Rel(root, real)
	return err == nil && filepath.IsLocal(rel)
}

func (now paneSnapshot) dir() (string, bool) {
	switch {
	case now.oscDir != "":
		return now.oscDir, true
	case now.own == 0:
		return now.startDir, now.startDir != ""
	}
	return workingDir(now.own)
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
	return p, ok && !p.broken.Load()
}

// use has HandOver wait until the function it returns is called. Whoever calls it
// must not call another method of the host that does before that.
func (h *Host) use() (done func()) {
	h.using.RLock()
	return h.using.RUnlock
}

// livePanes leaves out those that failed, as pane does, whose programs are being ended.
func (h *Host) livePanes() map[domain.PaneID]*pane {
	h.mu.Lock()
	defer h.mu.Unlock()
	live := maps.Clone(h.panes)
	maps.DeleteFunc(live, func(_ domain.PaneID, p *pane) bool { return p.broken.Load() })
	return live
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
