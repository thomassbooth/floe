package terminal

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
	"github.com/thomassbooth/floe/internal/stage"
)

// killGrace is how long a pane's process gets after SIGHUP before SIGKILL.
const killGrace = 2 * time.Second

const scrollbackLines = 10_000

// maxHold is about how long output may keep a pane locked, since typing in any
// window waits for the pane.
const maxHold = time.Millisecond

// maxClipboard keeps a runaway program from flooding the clipboard.
const maxClipboard = 1 << 20

// pane is one running shell and its virtual screen. Data flows through three
// goroutines so that no lock is held while waiting on the shell:
//
//	readOutput:   pty  -> emulator
//	forwardInput: emulator input (keys, query replies) -> queue
//	writeInput:   queue -> pty
type pane struct {
	mu sync.Mutex // guards everything below but input and the closing
	// pid stays 0 and pty nil until the shell starts. killed is set by a kill
	// that came first.
	pid    int
	pty    *tty
	killed bool
	// ending is set by any kill. Its program can take until killGrace to go.
	ending bool
	// name is the shell's or program's name, for the title.
	name  string
	shell bool
	args  []string
	// boxed is set for a pane whose first process is the one that makes a sandbox, with the
	// shell or program as a command of that, in a process group of its own. inner is that
	// group once it was seen in front, which is before anyone could have started another.
	boxed bool
	inner int
	// root is the folder of the project that the pane's sandbox is for.
	root string
	// copies says whether a program in a sandbox may set the clipboard, if it is set at all.
	copies *atomic.Bool
	// makesSandbox, when set, says whether a command line is that of a program that makes a
	// sandbox, as one that the user typed in the pane.
	makesSandbox func(args []string) bool
	// held, when set, returns the HEAD file of the repository that is held for a folder of
	// a sandbox, if there is one.
	held func(dir string) (string, bool)
	// waiting is set while the pane shows why it is in no sandbox, until the user asks for a
	// shell there. Nothing that is typed or pasted reaches its terminal until then.
	waiting atomic.Bool
	// startDir is kept so a pane opened from this one before its shell is
	// up still gets it.
	startDir string

	emu *cvt.Emulator
	// repeater is how output gets to emu.
	repeater *repeater
	// printed counts the lines that ever left the screen for the history, so
	// it is also the number of the screen's first line.
	printed int
	// covered is nil unless a full-screen program runs.
	covered *coveredScreen
	hidden  hiddenState
	// seq counts screen changes, so the watcher rereads only on change.
	seq uint64
	// motion follows how the screen changes while an agent is in front.
	motion agentscreen.Motion
	// oscTitle and oscDir are what programs last reported by escape
	// sequence. oscDir is "" after a report of no directory on this machine.
	oscTitle string
	oscDir   string
	// titledBy is the process group in front when the title was set, as a
	// shell's title outlasts the start of a program.
	titledBy int
	// token signs what the pane's programs say of how to resume them, and
	// resume is the last of it.
	token  string
	resume resumeReport
	// agentDir is where the pane's agent says it works. Its hooks set it,
	// through Host.SetAgentDir, and the watcher clears it once that agent is
	// gone.
	agentDir string
	// kind is that of the agent in front as the watcher last saw, or "".
	kind string
	// pasteMode is set while the program asks for bracketed paste.
	pasteMode bool
	// readsLines is closed once a program has asked for bracketed paste, as
	// shells do when they first read a line. typedInto is set once anyone typed.
	readsLines chan struct{}
	readsOnce  sync.Once
	// resuming is set until typeFirst has typed its line or given up.
	resuming  atomic.Bool
	typedInto bool
	lines     lineEditing

	// failure is the first panic that contain caught, which ends the pane. broken
	// is set at once then, as the screen may be left half written.
	failure error
	broken  atomic.Bool

	input *queue.Unbounded[[]byte]
	// forwarding is done once forwardInput has ended, and passing once readOutput
	// and writeInput have.
	forwarding sync.WaitGroup
	passing    sync.WaitGroup
	// unwritten is what writeInput took from the queue and did not write, as it was
	// told to stop. It is to be read only once passing is done.
	unwritten []byte
	// unsent counts the bytes of input that have yet to get to the terminal.
	unsent atomic.Int64
	// undrawn counts the bytes of output that were read and are not on the screen.
	undrawn atomic.Int64
	// exited is closed once the process has ended, and left once the pane was let
	// go of while it runs on.
	exited, left chan struct{}
	// up is set once the program runs and what passes on its output and input does.
	up atomic.Bool
	// adopted is set for a pane whose program an earlier host started.
	adopted  bool
	done     chan struct{}
	stopOnce sync.Once
	killOnce sync.Once
}

// newPane returns a pane whose process has yet to start. Its programs' bells
// and copied text go to notify, and retitled is called when one sets a title.
func newPane(size domain.Size, name, dir string, prog domain.Program, notify func(kind domain.NoticeKind, text string), retitled func()) *pane {
	p := &pane{
		name:       name,
		shell:      prog.IsShell(),
		args:       prog.Args,
		boxed:      prog.Sandbox,
		startDir:   dir,
		emu:        cvt.NewEmulator(size.W, size.H),
		hidden:     hiddenState{modes: make(map[ansi.Mode]bool)},
		input:      queue.New[[]byte](),
		readsLines: make(chan struct{}),
		exited:     make(chan struct{}),
		left:       make(chan struct{}),
		done:       make(chan struct{}),
		token:      newResumeToken(),
	}
	p.repeater = newRepeater(p.emu)
	p.emu.SetScrollbackSize(scrollbackLines)
	p.countLines()
	p.watchCovers()
	p.followHidden()
	// Callbacks and handlers run inside emu.Write with p.mu held, so notify and
	// retitled must never take the host lock.
	p.emu.SetCallbacks(cvt.Callbacks{
		Bell: func() {
			notify(domain.NoticeBell, "")
		},
		EnableMode: func(m ansi.Mode) {
			p.hidden.modes[m] = true
			if m == ansi.ModeBracketedPaste {
				p.pasteMode = true
				p.readsOnce.Do(func() { close(p.readsLines) })
				p.lines.pastes = p.lines.pastes || p.shellAlone()
			}
		},
		DisableMode: func(m ansi.Mode) {
			p.hidden.modes[m] = false
			if m == ansi.ModeBracketedPaste {
				p.pasteMode = false
				p.lines.taken = true
			}
		},
	})
	// In the library's place, which takes no title and no path with a semicolon in it.
	for _, command := range []int{0, 2} {
		p.emu.RegisterOscHandler(command, func(data []byte) bool {
			if _, title, ok := bytes.Cut(data, []byte{';'}); ok {
				p.oscTitle = cleanTitle(string(title))
				p.titledBy = 0
				if p.pty != nil {
					p.titledBy, _ = foreground(p.pty)
				}
				retitled()
			}
			return true
		})
	}
	p.emu.RegisterOscHandler(7, func(data []byte) bool {
		if _, report, ok := bytes.Cut(data, []byte{';'}); ok {
			p.oscDir = reportedDir(string(report))
		}
		return true
	})
	p.emu.RegisterOscHandler(7577, func(data []byte) bool {
		_, report, _ := bytes.Cut(data, []byte{';'})
		if r, ok := readResume(report, p.token, time.Now()); ok {
			p.resume = r
			retitled()
		}
		return true
	})
	p.emu.RegisterOscHandler(52, func(data []byte) bool {
		// What is copied is pasted elsewhere later, such as into a shell outside.
		if (p.copies == nil || !p.copies.Load()) && (p.boxed || p.holdsSandbox()) {
			return true
		}
		if text, ok := clipboardText(data); ok {
			notify(domain.NoticeClipboard, text)
		}
		return true
	})
	return p
}

// run starts what command returns and returns once it has exited, or could
// not start, or the pane has failed. started gets its process ID, and has p.exited
// closed once that has ended. ours is false if the pane was let go of instead.
func (p *pane) run(command func() (*exec.Cmd, error), started func(pid int), changed func()) (ours bool, err error) {
	ours = true
	defer func() {
		if v := recover(); v != nil {
			p.fail("starting the program", v)
		}
		if !ours {
			return
		}
		p.shutdown()
		if failure := p.failedWith(); failure != nil {
			err = failure
		}
	}()
	cmd, err := command()
	if err != nil {
		return ours, err
	}
	runs, err := p.start(cmd)
	if runs {
		started(p.pid)
		ours = p.follow(changed)
	}
	return ours, err
}

// follow passes on what the program prints and gets until it has exited, or until
// the pane is let go of, when it returns false.
func (p *pane) follow(changed func()) bool {
	p.passing.Go(func() { p.readOutput(changed) })
	p.passing.Go(p.writeInput)
	if p.boxed {
		go p.findInner()
	}
	p.up.Store(true)
	select {
	case <-p.exited:
		return true
	case <-p.left:
		return false
	}
}

// letGoLimit is far longer than it takes to show what was read last.
const letGoLimit = 2 * time.Second

// letGo stops reading and writing the terminal, which stays open, with all that was
// read on the screen and all that was not written kept. The process may have exited
// since, which is then for whoever takes the pane up to find out.
func (p *pane) letGo() error {
	p.pty.Stop()
	p.stopOnce.Do(func() { close(p.done) })
	close(p.left)
	stopped := make(chan struct{})
	go func() {
		p.passing.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
		return nil
	case <-time.After(letGoLimit):
		return fmt.Errorf("stop reading %s: it takes too long", p.name)
	}
}

// start holds the lock throughout, so a resize or a kill that came first is
// not missed: the process starts at the screen's size now, or not at all.
func (p *pane) start(cmd *exec.Cmd) (started bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.startDir = cmd.Dir
	if p.killed {
		return false, nil
	}
	size := domain.Size{W: p.emu.Width(), H: p.emu.Height()}
	f, err := redriven(func() (*os.File, error) { return startInTerminal(cmd, size) })
	if err != nil {
		return false, fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	if p.pty, err = ownTTY(f); err != nil {
		_ = cmd.Process.Kill()
		go func() { _ = cmd.Wait() }()
		return false, fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	p.pid = cmd.Process.Pid
	// The host waits for it, as a wait of Go's own could not be called off.
	_ = cmd.Process.Release()
	return true, nil
}

// errRedriveOpen is EREDRIVEOPEN, by which the kernel of macOS tells itself to
// open a file again. It gets out when several terminals are opened at once.
const errRedriveOpen = ^syscall.Errno(5) // -6

// redriven starts a program in a new terminal, again if the kernel should have
// opened that again itself. Nothing has been started by then.
func redriven(start func() (*os.File, error)) (f *os.File, err error) {
	for range 100 {
		if f, err = start(); !errors.Is(err, errRedriveOpen) {
			break
		}
	}
	return f, err
}

// innerLook is how often a pane in a sandbox looks for its command to come in front. It is
// far shorter than anyone takes to start another program there.
const innerLook = 5 * time.Millisecond

// findInner waits until what makes the sandbox has put its command in front.
func (p *pane) findInner() {
	for {
		if p.own() != 0 {
			return
		}
		select {
		case <-p.done:
			return
		case <-p.left:
			return
		case <-time.After(innerLook):
		}
	}
}

// own is the process that a pane is for: its shell or its program. In a sandbox that is not
// the pane's first process, and it is 0 until it is known.
func (p *pane) own() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ownNow()
}

// ownNow must be called with p.mu held.
func (p *pane) ownNow() int {
	if !p.boxed {
		return p.pid
	}
	if p.inner == 0 && p.pty != nil {
		if pgid, ok := foreground(p.pty); ok && pgid != p.pid {
			p.inner = pgid
		}
	}
	return p.inner
}

// paneSnapshot is a pane as it was at one moment, for work that is too slow
// to do under its lock.
type paneSnapshot struct {
	// pid is 0 and pty nil until the process has started. own is as pane.own says.
	pid, own int
	pty      *tty
	seq      uint64
	oscTitle string
	titledBy int
	resume   resumeReport
	oscDir   string
	startDir string
	boxed    bool
	root     string
}

func (p *pane) snapshot() paneSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return paneSnapshot{pid: p.pid, own: p.ownNow(), pty: p.pty, seq: p.seq, oscTitle: p.oscTitle, titledBy: p.titledBy, resume: p.resume, oscDir: p.oscDir, startDir: p.startDir, boxed: p.boxed, root: p.root}
}

// unbox makes the pane one of a shell outside of any sandbox, before anything has started.
func (p *pane) unbox() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.boxed, p.root, p.shell, p.args = false, "", true, nil
	// A conversation that was to go on in the sandbox is not resumed in a shell outside.
	p.typedInto = true
	p.waiting.Store(true)
}

// startShell has a pane that waits without a sandbox become the user's shell, and reports
// whether it waited. Nothing that came before reaches that shell.
func (p *pane) startShell() bool {
	p.mu.Lock()
	pid := p.pid
	p.mu.Unlock()
	if pid == 0 || !p.waiting.Load() {
		return false
	}
	// Input is passed on one read at a time: once the second of these is taken, all that was
	// typed before the first has been dropped.
	p.emu.SendText(" ")
	p.emu.SendText(" ")
	p.waiting.Store(false)
	return syscall.Kill(pid, syscall.SIGUSR1) == nil
}

// wrapped reports whether a process of the pane is, or was started by, a program that makes a
// sandbox and that floe did not start itself: its own command line or that of one above it,
// up to the pane's first process.
func (p *pane) wrapped(pid, first int) bool {
	if p.makesSandbox == nil || pid == 0 {
		return false
	}
	p.mu.Lock()
	boxed := p.boxed
	p.mu.Unlock()
	if boxed {
		return false
	}
	if p.makesSandbox(process.Args(pid)) {
		return true
	}
	for _, above := range process.Ancestors(pid) {
		if p.makesSandbox(process.Args(above.PID)) {
			return true
		}
		if above.PID == first {
			break
		}
	}
	return false
}

// holdsSandbox reports whether a sandbox that was started by hand runs in the pane's
// terminal, in front or not. Which program printed something is not known, so all that is
// printed while there is one counts as its.
func (p *pane) holdsSandbox() bool {
	switch {
	case p.makesSandbox == nil:
		return false
	case p.makesSandbox(p.args):
		// The window's own program, which may have ended by the time its last words are read.
		return true
	case p.pid == 0:
		return false
	}
	sessions, err := process.BySession()
	if err != nil {
		// Better no clipboard than one that a sandbox set.
		return true
	}
	for _, pid := range sessions[p.pid] {
		if p.makesSandbox(process.Args(pid)) {
			return true
		}
	}
	return false
}

// running names a program in the pane other than an idle shell, or is "".
// sessions are the system's processes by session, each pane being one.
func (p *pane) running(sessions map[int][]int) string {
	now := p.snapshot()
	switch {
	case !p.shell:
		return p.name
	case now.pid == 0:
		return ""
	}
	pgid, known := foreground(now.pty)
	if !known {
		return "a program"
	}
	if pgid != now.own {
		name, _ := processName(pgid)
		return cmp.Or(name, "a program")
	}
	shell, _ := processName(now.own)
	for _, pid := range sessions[now.pid] {
		// Shells run copies of themselves in the background, as for a prompt
		// that is drawn bit by bit. One that runs a job has that in the session.
		if name, ok := processName(pid); ok && pid != now.pid && pid != now.own && name != shell {
			return name + " in the background"
		}
	}
	return ""
}

func (p *pane) setAgentDir(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.agentDir = dir
}

// agentSays is where the pane's agent says it works, if it has. It is not in
// the snapshot, since a hook can set it while the watcher is still looking.
func (p *pane) agentSays() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.agentDir
}

func (p *pane) sees(kind string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.kind = kind
}

func (p *pane) agentKind() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.kind
}

func (p *pane) sendKey(key domain.Key) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.typedInto = true
	p.motion.Typed(time.Now())
	if key.Code == domain.KeyEnter && key.Mod&(domain.ModShift|domain.ModCtrl) != 0 {
		// The emulator would send a plain enter, which submits a prompt that is
		// not finished. There is no other code for these.
		return
	}
	if key.Code == domain.KeyEnter {
		p.entered()
	}
	p.press(key)
}

// press must be called with p.mu held.
func (p *pane) press(key domain.Key) {
	if p.hidden.modes[ansi.ModeCursorKeys] && key.Mod == 0 {
		// The library sends these two as if the program had not asked.
		switch key.Code {
		case domain.KeyHome:
			p.emu.SendText("\x1bOH")
			return
		case domain.KeyEnd:
			p.emu.SendText("\x1bOF")
			return
		}
	}
	p.emu.SendKey(toVTKey(key))
}

// pastable is text without the mark that ends a paste, so that none of it
// can pass for keys typed after one. Taking a mark out can leave another.
func pastable(text string) string {
	for strings.Contains(text, ansi.BracketedPasteEnd) {
		text = strings.ReplaceAll(text, ansi.BracketedPasteEnd, "")
	}
	return text
}

func (p *pane) paste(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.typedInto = true
	p.motion.Typed(time.Now())
	if strings.ContainsAny(text, "\r\n") {
		p.entered()
	}
	p.emu.Paste(pastable(text))
}

// typeAt pastes text, or with none types key, only if the screen is still at
// version.
func (p *pane) typeAt(version uint64, key domain.Key, text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seq != version {
		return false
	}
	p.motion.Typed(time.Now())
	if text != "" {
		p.emu.Paste(pastable(text))
	} else {
		p.press(key)
	}
	return true
}

// prompt holds the lock throughout, so no dialog can come between the look at
// the screen and the keys.
func (p *pane) prompt(called, text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if kind := cmp.Or(p.kind, called); kind != "" && agentscreen.Look(kind, p.rows(), p.oscTitle).State == domain.AgentBlocked {
		return false
	}
	p.motion.Typed(time.Now())
	p.emu.Paste(pastable(text))
	p.emu.SendKey(toVTKey(domain.Key{Code: domain.KeyEnter}))
	return true
}

func (p *pane) sendMouse(ev domain.MouseEvent) {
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
	p.motion.Typed(time.Now())
	p.emu.SendMouse(toVTMouse(ev))
}

func (p *pane) wantsPaste() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pasteMode
}

func (p *pane) state() domain.PaneState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stateNow()
}

// stateNow must be called with p.mu held.
func (p *pane) stateNow() domain.PaneState {
	history := p.emu.ScrollbackLen()
	return domain.PaneState{
		Scrollback: history,
		Dropped:    p.printed - history,
		AltScreen:  p.emu.IsAltScreen(),
		Mouse:      p.mouseReport(),
	}
}

// mouseReport must be called with p.mu held.
func (p *pane) mouseReport() domain.MouseReport {
	switch {
	case p.hidden.modes[ansi.ModeMouseAnyEvent]:
		return domain.MouseReportMotion
	case p.hidden.modes[ansi.ModeMouseButtonEvent]:
		return domain.MouseReportDrags
	case p.hidden.modes[ansi.ModeMouseNormal], p.hidden.modes[ansi.ModeMouseHighlight], p.hidden.modes[ansi.ModeMouseX10]:
		return domain.MouseReportClicks
	}
	return domain.MouseReportOff
}

func (p *pane) readOutput(changed func()) {
	defer p.contain("showing the output")
	buf := make([]byte, 32*1024)
	var burst burst
	for {
		n, err := p.pty.Read(buf)
		read := time.Now()
		if n > 0 {
			p.undrawn.Store(int64(n))
			for rest := buf[:n]; len(rest) > 0; {
				rest = p.show(rest)
			}
			p.undrawn.Store(0)
			changed()
		}
		if err != nil {
			return
		}
		if d := burst.wait(n, read); d > 0 {
			time.Sleep(d)
		}
	}
}

// show writes output to the screen for up to maxHold and returns the rest.
func (p *pane) show(output []byte) []byte {
	defer stage.Parse.Begin().End()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	for start := time.Now(); len(output) > 0 && time.Since(start) < maxHold; {
		output = p.repeater.write(output)
		if p.covered != nil && !p.emu.IsAltScreen() {
			p.uncover()
		}
	}
	if now := time.Now(); p.motion.Due(now) {
		p.motion.See(p.rows(), now)
	}
	return output
}

func (p *pane) forwardInput() {
	defer p.contain("reading the input")
	buf := make([]byte, 4096)
	for {
		n, err := p.emu.Read(buf)
		if n > 0 && !p.waiting.Load() {
			p.unsent.Add(int64(n))
			p.input.Push(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}

func (p *pane) writeInput() {
	defer p.contain("passing on the input")
	for {
		select {
		case <-p.done:
			return
		case <-p.input.Ready():
			taken := p.input.Drain()
			for i, b := range taken {
				n, err := p.pty.Write(b)
				p.unsent.Add(-int64(n))
				if err != nil {
					p.unwritten = slices.Concat(b[n:], slices.Concat(taken[i+1:]...))
					return
				}
			}
		}
	}
}

func (p *pane) resize(size domain.Size) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.keepNewest(size.W, size.H)
	p.emu.Resize(size.W, size.H)
	if p.emu.IsAltScreen() {
		p.hidden.fullScreen = size
	}
	p.seq++
	p.motion.Resized(time.Now())
	if p.pty != nil {
		setSize(p.pty, size)
	}
}

// view copies a screenful from line top on, or from as near to it as there is,
// and the state the pane was in then.
func (p *pane) view(top int) (domain.Grid, domain.PaneState) {
	defer stage.Copy.Begin().End()
	p.mu.Lock()
	defer p.mu.Unlock()

	w, h := p.emu.Width(), p.emu.Height()
	state := p.stateNow()
	history := state.Scrollback
	top = min(max(top, state.Dropped), state.LiveTop())
	g := domain.Grid{
		Top:           top,
		Size:          domain.Size{W: w, H: h},
		Cells:         make([]domain.Cell, w*h),
		CursorVisible: !p.emu.CursorHidden() && top == state.LiveTop(),
	}
	cur := p.emu.CursorPosition()
	g.Cursor = domain.Point{X: cur.X, Y: cur.Y}

	numbers := make(map[uv.Link]int)
	for y := range h {
		line := top - state.Dropped + y // counting history then screen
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
	return g, state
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

// works reports whether the screen of the agent that is process pid keeps
// changing.
func (p *pane) works(pid int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.motion.Follow(pid)
	now := time.Now()
	// The last of a burst of output can have come too soon to be looked at.
	if p.motion.Due(now) {
		p.motion.See(p.rows(), now)
	}
	return p.motion.Works(now)
}

// screen returns the live screen's rows as text and the change count they
// are as of.
func (p *pane) screen() ([]string, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rows(), p.seq
}

// rows must be called with p.mu held.
func (p *pane) rows() []string {
	w, h := p.emu.Width(), p.emu.Height()
	rows := make([]string, h)
	var b strings.Builder
	for y := range h {
		b.Reset()
		for x := range w {
			c := p.emu.CellAt(x, y)
			switch {
			case c == nil || c.Content == "" && c.Width > 0:
				b.WriteByte(' ')
			case c.Width > 0:
				b.WriteString(c.Content)
			}
		}
		rows[y] = b.String()
	}
	return rows
}

func (p *pane) kill() {
	p.mu.Lock()
	pid := p.pid
	started := pid != 0
	p.killed = !started
	p.ending = true
	p.mu.Unlock()
	if !started {
		return // start sees killed and never starts the shell
	}
	p.killOnce.Do(func() {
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
		p.closeInput()
	})
}

// closeInput ends forwardInput. Closing the pipe rather than the emulator
// avoids racing with its unsynchronized closed flag.
func (p *pane) closeInput() {
	if c, ok := p.emu.InputPipe().(io.Closer); ok {
		_ = c.Close()
	}
}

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
