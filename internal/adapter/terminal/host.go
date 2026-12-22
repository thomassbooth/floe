// Package terminal implements service.PaneHost: it runs panes in
// pseudo-terminals with a virtual screen each, and watches them for titles
// and for what coding agents in them are doing.
package terminal

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/creack/pty"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// killGrace is how long a pane's process gets after SIGHUP before SIGKILL.
const killGrace = 2 * time.Second

const scrollbackLines = 10_000

// maxClipboard keeps a runaway program from flooding the clipboard.
const maxClipboard = 1 << 20

// watchInterval is how often panes are polled for a new foreground program,
// which the terminal gives no notice of, and for agents' states.
const watchInterval = 500 * time.Millisecond

// Options configures the processes a Host starts.
type Options struct {
	// Shell is started as a login shell.
	Shell string
	// Env is added to the inherited environment.
	Env []string
	// PaneEnv, when set, names a variable set to each pane's ID.
	PaneEnv string
}

// Host runs one shell per pane.
type Host struct {
	opts      Options
	shellName string
	mu        sync.Mutex
	panes     map[domain.PaneID]*pane
	dirty     map[domain.PaneID]struct{}
	exited    chan domain.PaneExit
	changed   chan struct{}

	titles map[domain.PaneID]string
	// looks is touched only by the watcher goroutine.
	looks   map[domain.PaneID]*paneLook
	notices *queue.Unbounded[domain.PaneNotice]
	// poke wakes the watcher early, when a program sets a title.
	poke chan struct{}
	stop chan struct{}
	once sync.Once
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
		titles:    make(map[domain.PaneID]string),
		looks:     make(map[domain.PaneID]*paneLook),
		notices:   queue.New[domain.PaneNotice](),
		poke:      make(chan struct{}, 1),
		stop:      make(chan struct{}),
	}
	go h.watch()
	return h
}

// Close stops the host's background work and ends every pane.
func (h *Host) Close() {
	h.once.Do(func() { close(h.stop) })
	h.mu.Lock()
	panes := make([]*pane, 0, len(h.panes))
	for _, p := range h.panes {
		panes = append(panes, p)
	}
	h.mu.Unlock()
	for _, p := range panes {
		p.kill()
	}
}

// Spawn starts a shell, or prog when set, in dir, or else in like's
// directory, or else floe's. It returns at once, since finding like's
// directory can be slow; a shell that cannot start is reported on Exited.
func (h *Host) Spawn(id domain.PaneID, size domain.Size, dir string, like domain.PaneID, prog domain.Program) {
	size = clampSize(size)
	name := h.shellName
	if !prog.IsShell() {
		name = filepath.Base(prog.Args[0])
	}
	p := &pane{
		name:       name,
		shell:      prog.IsShell(),
		args:       prog.Args,
		startDir:   dir,
		emu:        vt.NewEmulator(size.W, size.H),
		mouseModes: make(map[ansi.DECMode]bool),
		input:      queue.New[[]byte](),
		done:       make(chan struct{}),
	}
	p.repeater = newRepeater(p.emu)
	p.emu.SetScrollbackSize(scrollbackLines)
	// Callbacks run inside emu.Write with p.mu held, so they only record
	// and poke; they never take the host lock.
	p.emu.SetCallbacks(vt.Callbacks{
		Title: func(t string) {
			p.oscTitle = cleanTitle(t)
			h.pokeWatcher()
		},
		WorkingDirectory: func(dir string) {
			p.oscDir = dir
		},
		Bell: func() {
			h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeBell})
		},
		EnableMode: func(m ansi.Mode) {
			if d, ok := m.(ansi.DECMode); ok && isMouseMode(d) {
				p.mouseModes[d] = true
			}
			if m == ansi.ModeBracketedPaste {
				p.pasteMode = true
			}
		},
		DisableMode: func(m ansi.Mode) {
			if d, ok := m.(ansi.DECMode); ok {
				delete(p.mouseModes, d)
			}
			if m == ansi.ModeBracketedPaste {
				p.pasteMode = false
			}
		},
	})
	p.emu.RegisterOscHandler(52, func(data []byte) bool {
		if text, ok := clipboardText(data); ok {
			h.notices.Push(domain.PaneNotice{Pane: id, Kind: domain.NoticeClipboard, Text: text})
		}
		return true
	})
	h.mu.Lock()
	h.panes[id] = p
	h.titles[id] = name
	h.mu.Unlock()

	go p.forwardInput()
	go h.run(id, p, dir, like, prog)
}

func (h *Host) run(id domain.PaneID, p *pane, dir string, like domain.PaneID, prog domain.Program) {
	if dir == "" && like != 0 {
		dir, _ = h.WorkingDir(like)
	}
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
	if h.opts.PaneEnv != "" {
		cmd.Env = append(cmd.Env, h.opts.PaneEnv+"="+strconv.Itoa(int(id)))
	}
	if info, err := os.Stat(dir); dir != "" && err == nil && info.IsDir() {
		cmd.Dir = dir
	}

	// Under the pane's lock, so a resize or a kill that came first is not
	// missed: the shell starts at the screen's size now, or not at all.
	var err error
	p.mu.Lock()
	p.startDir = cmd.Dir
	if !p.killed {
		var f *os.File
		size := domain.Size{W: p.emu.Width(), H: p.emu.Height()}
		if f, err = pty.StartWithSize(cmd, winsize(size)); err == nil {
			p.cmd, p.pty = cmd, f
		} else {
			err = fmt.Errorf("start %s: %w", cmd.Path, err)
		}
	}
	started := p.cmd != nil
	p.mu.Unlock()

	if started {
		go p.readOutput(func() { h.markChanged(id) })
		go p.writeInput()
		_ = cmd.Wait()
	}
	p.shutdown()
	h.mu.Lock()
	delete(h.panes, id)
	delete(h.titles, id)
	h.mu.Unlock()
	h.exited <- domain.PaneExit{Pane: id, Err: err}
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
		p.mu.Lock()
		p.emu.SendKey(toVTKey(key))
		p.mu.Unlock()
	}
}

// Paste sends pasted text to a pane, bracketed if the program asked for it.
func (h *Host) Paste(id domain.PaneID, text string) {
	if p, ok := h.pane(id); ok {
		p.mu.Lock()
		p.emu.Paste(text)
		p.mu.Unlock()
	}
}

// ReadsPrompts reports whether an agent of the given kind has begun to read
// keys. Those that give no sign of it are taken to.
func (h *Host) ReadsPrompts(id domain.PaneID, kind string) bool {
	if !slices.ContainsFunc(agentPrograms, func(a agentProgram) bool { return a.kind == kind && a.pastes }) {
		return true
	}
	p, ok := h.pane(id)
	if !ok {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pasteMode
}

// Dialog reads what an agent of the given kind asks on a pane's screen, and
// the screen's version for TypeAt.
func (h *Host) Dialog(id domain.PaneID, kind string) (d domain.Dialog, version uint64, ok bool) {
	p, alive := h.pane(id)
	read, known := dialogReaders[kind]
	if !alive || !known {
		return domain.Dialog{}, 0, false
	}
	rows, version := p.screen()
	if found := read(rows); found != nil {
		return *found, version, true
	}
	return domain.Dialog{}, version, false
}

// TypeAt pastes text, or with none types key, only if the pane's screen is
// still at the version Dialog gave.
func (h *Host) TypeAt(id domain.PaneID, version uint64, key domain.Key, text string) bool {
	p, ok := h.pane(id)
	if !ok {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seq != version {
		return false
	}
	if text != "" {
		p.emu.Paste(text)
	} else {
		p.emu.SendKey(toVTKey(key))
	}
	return true
}

// AtPrompt reports whether a pane's shell is in the foreground or has yet to
// start. A pane running a program is never at a prompt.
func (h *Host) AtPrompt(id domain.PaneID) (atPrompt, known bool) {
	p, ok := h.pane(id)
	if !ok {
		return false, false
	}
	p.mu.Lock()
	shell, cmd, f := p.shell, p.cmd, p.pty
	p.mu.Unlock()
	switch {
	case !shell:
		return false, true
	case cmd == nil:
		return true, true
	}
	pgid, ok := foreground(f)
	if !ok {
		return false, false
	}
	return pgid == cmd.Process.Pid, true
}

// SetAgentDir takes only an absolute directory.
func (h *Host) SetAgentDir(id domain.PaneID, dir string) {
	p, ok := h.pane(id)
	if !ok || !filepath.IsAbs(dir) {
		return
	}
	p.mu.Lock()
	p.agentDir = dir
	p.mu.Unlock()
}

// Kill hangs up a pane's shell, killing it if it does not exit in time.
func (h *Host) Kill(id domain.PaneID) {
	if p, ok := h.pane(id); ok {
		p.kill()
	}
}

// Grid copies a pane's screen, scrolled scroll lines up into its history.
func (h *Host) Grid(id domain.PaneID, scroll int) (domain.Grid, bool) {
	p, ok := h.pane(id)
	if !ok {
		return domain.Grid{}, false
	}
	return p.grid(scroll), true
}

// State describes a pane's history and screen mode.
func (h *Host) State(id domain.PaneID) (domain.PaneState, bool) {
	p, ok := h.pane(id)
	if !ok {
		return domain.PaneState{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return domain.PaneState{
		Scrollback: p.emu.ScrollbackLen(),
		AltScreen:  p.emu.IsAltScreen(),
		Mouse:      p.mouseReport(),
	}, true
}

// SendMouse passes a mouse event to a pane's program if it asked for that
// kind.
func (h *Host) SendMouse(id domain.PaneID, ev domain.MouseEvent) {
	p, ok := h.pane(id)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	report := p.mouseReport()
	if report == domain.MouseReportOff {
		return
	}
	if ev.Action == domain.MouseMove {
		held := ev.Button != domain.ButtonNone
		if report == domain.MouseReportClicks || (report == domain.MouseReportDrags && !held) {
			return
		}
	}
	p.emu.SendMouse(toVTMouse(ev))
}

// WorkingDir returns a pane's directory: the one its shell last reported,
// or the start directory before it starts, or else the OS's answer, which
// can be slow.
func (h *Host) WorkingDir(id domain.PaneID) (string, bool) {
	p, ok := h.pane(id)
	if !ok {
		return "", false
	}
	p.mu.Lock()
	reported, shell, startDir := p.oscDir, p.cmd, p.startDir
	p.mu.Unlock()
	switch {
	case reported != "":
		return reported, true
	case shell == nil:
		return startDir, startDir != ""
	}
	return workingDir(shell.Process.Pid)
}

// Notices implements service.PaneHost.
func (h *Host) Notices() <-chan struct{} { return h.notices.Ready() }

// TakeNotices implements service.PaneHost.
func (h *Host) TakeNotices() []domain.PaneNotice { return h.notices.Drain() }

// clipboardText decodes an OSC 52 "52;c;<base64>". Reads ("?") are refused
// so programs in floe never see what was copied elsewhere.
func clipboardText(data []byte) (string, bool) {
	parts := bytes.SplitN(data, []byte{';'}, 3)
	if len(parts) != 3 || string(parts[2]) == "?" || base64.StdEncoding.DecodedLen(len(parts[2])) > maxClipboard {
		return "", false
	}
	text, err := base64.StdEncoding.DecodeString(string(parts[2]))
	if err != nil {
		return "", false
	}
	return string(text), true
}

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

func (h *Host) markChanged(id domain.PaneID) {
	h.mu.Lock()
	h.dirty[id] = struct{}{}
	h.mu.Unlock()
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

// pane is one running shell and its virtual screen. Data flows through three
// goroutines so that no lock is held while waiting on the shell:
//
//	readOutput:   pty  -> emulator
//	forwardInput: emulator input (keys, query replies) -> queue
//	writeInput:   queue -> pty
type pane struct {
	mu sync.Mutex // guards everything below but input and the closing
	// cmd and pty stay nil until the shell starts. killed is set by a kill
	// that came first.
	cmd    *exec.Cmd
	pty    *os.File
	killed bool
	// name is the shell's or program's name, for the title.
	name  string
	shell bool
	args  []string
	// startDir is kept so a pane opened from this one before its shell is
	// up still gets it.
	startDir string

	emu *vt.Emulator
	// repeater is how output gets to emu.
	repeater *repeater
	// seq counts screen changes, so the watcher rereads only on change.
	seq uint64
	// oscTitle and oscDir are what programs last reported by escape
	// sequence.
	oscTitle string
	oscDir   string
	// agentDir is where the pane's agent says it works.
	agentDir   string
	mouseModes map[ansi.DECMode]bool
	// pasteMode is set while the program asks for bracketed paste.
	pasteMode bool

	input    *queue.Unbounded[[]byte]
	done     chan struct{}
	stopOnce sync.Once
	killOnce sync.Once
}

// mouseReport must be called with p.mu held.
func (p *pane) mouseReport() domain.MouseReport {
	switch {
	case p.mouseModes[ansi.ModeMouseAnyEvent]:
		return domain.MouseReportMotion
	case p.mouseModes[ansi.ModeMouseButtonEvent]:
		return domain.MouseReportDrags
	case p.mouseModes[ansi.ModeMouseNormal], p.mouseModes[ansi.ModeMouseHighlight], p.mouseModes[ansi.ModeMouseX10]:
		return domain.MouseReportClicks
	}
	return domain.MouseReportOff
}

func isMouseMode(d ansi.DECMode) bool {
	switch d {
	case ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseHighlight,
		ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent:
		return true
	}
	return false
}

func (p *pane) readOutput(changed func()) {
	buf := make([]byte, 32*1024)
	for {
		n, err := p.pty.Read(buf)
		if n > 0 {
			for rest := buf[:n]; len(rest) > 0; {
				p.mu.Lock()
				rest = p.repeater.write(rest)
				p.seq++
				p.mu.Unlock()
			}
			changed()
		}
		if err != nil {
			return
		}
	}
}

func (p *pane) forwardInput() {
	buf := make([]byte, 4096)
	for {
		n, err := p.emu.Read(buf)
		if n > 0 {
			p.input.Push(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}

func (p *pane) writeInput() {
	for {
		select {
		case <-p.done:
			return
		case <-p.input.Ready():
			for _, b := range p.input.Drain() {
				if _, err := p.pty.Write(b); err != nil {
					return
				}
			}
		}
	}
}

func (p *pane) resize(size domain.Size) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.emu.Resize(size.W, size.H)
	p.seq++
	if p.pty != nil {
		_ = pty.Setsize(p.pty, winsize(size))
	}
}

// grid copies the screen as seen scroll lines up into the history.
func (p *pane) grid(scroll int) domain.Grid {
	p.mu.Lock()
	defer p.mu.Unlock()

	w, h := p.emu.Width(), p.emu.Height()
	history := p.emu.ScrollbackLen()
	scroll = min(max(scroll, 0), history)
	g := domain.Grid{
		Size:          domain.Size{W: w, H: h},
		Cells:         make([]domain.Cell, w*h),
		CursorVisible: !p.emu.CursorHidden() && scroll == 0,
	}
	cur := p.emu.CursorPosition()
	g.Cursor = domain.Point{X: cur.X, Y: cur.Y}

	top := history - scroll // first row, counting history then screen
	numbers := make(map[uv.Link]int)
	for y := range h {
		line := top + y
		for x := range w {
			var c *uv.Cell
			if line < history {
				c = p.emu.ScrollbackCellAt(x, line)
			} else {
				c = p.emu.CellAt(x, line-history)
			}
			cell := fromVTCell(c)
			if c != nil && !c.Link.IsZero() {
				cell.Link = linkNumber(&g, numbers, c.Link)
			}
			g.Cells[y*w+x] = cell
		}
	}
	return g
}

// linkNumber returns a cell's link number in g, adding the link on first
// sight. Unsafe links come back as 0, no link.
func linkNumber(g *domain.Grid, numbers map[uv.Link]int, sent uv.Link) int {
	n, seen := numbers[sent]
	if seen {
		return n
	}
	if link, ok := domain.NewLink(sent.URL, sent.Params); ok {
		g.Links = append(g.Links, link)
		n = len(g.Links)
	}
	numbers[sent] = n
	return n
}

func (p *pane) kill() {
	p.mu.Lock()
	started := p.cmd != nil
	p.killed = !started
	p.mu.Unlock()
	if !started {
		return // run sees killed and never starts the shell
	}
	p.killOnce.Do(func() {
		pid := p.cmd.Process.Pid
		// The shell leads its own process group, so this reaches its
		// foreground jobs too.
		_ = syscall.Kill(-pid, syscall.SIGHUP)
		time.AfterFunc(killGrace, func() {
			select {
			case <-p.done:
			default:
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
		})
	})
}

func (p *pane) shutdown() {
	p.stopOnce.Do(func() {
		close(p.done)
		if p.pty != nil {
			_ = p.pty.Close()
		}
		// Ends forwardInput. Closing the pipe rather than the emulator
		// avoids racing with its unsynchronized closed flag.
		if c, ok := p.emu.InputPipe().(io.Closer); ok {
			_ = c.Close()
		}
	})
}

func clampSize(s domain.Size) domain.Size {
	return domain.Size{W: max(s.W, 1), H: max(s.H, 1)}
}

func winsize(s domain.Size) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(s.W), Rows: uint16(s.H)}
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
