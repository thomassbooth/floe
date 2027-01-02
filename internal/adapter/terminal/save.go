package terminal

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// save writes down all of the pane but its process and its terminal, for
// restorePane to make one from that goes on as this one would have. Nothing may
// read the pane's output or write its input by then.
//
// It is the last thing to do with a pane. The emulator shows some of its state
// only by what it does with more output, which spoils the screen, and the pane
// takes no more input.
func (p *pane) save() (state []byte, err error) {
	// What the emulator had to say to the program is input to save as well.
	p.closeInput()
	p.forwarding.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() {
		if v := recover(); v != nil {
			logPanic("saving "+p.name, v)
			err = fmt.Errorf("save %s: %v", p.name, v)
		}
	}()
	s := p.savedFields()
	book := newLookBook()
	history := p.emu.Scrollback()
	s.History = make([]savedLine, history.Len())
	for i := range s.History {
		s.History[i] = book.line(history.Line(i))
	}
	if p.covered != nil {
		s.Covered = &savedCover{Resized: p.covered.resized}
		for _, row := range p.covered.rows.Lines() {
			s.Covered.Rows = append(s.Covered.Rows, book.line(row))
		}
	}
	p.probe(s, book)
	s.Looks = book.looks
	return s.encode()
}

// savedFields is what the pane knows of itself without the emulator.
func (p *pane) savedFields() *savedPane {
	fresh := cvt.NewEmulator(1, 1)
	s := &savedPane{
		W: p.emu.Width(), H: p.emu.Height(), InFull: p.emu.IsAltScreen(),
		Charsets: p.hidden.charsets, Shifted: p.hidden.shifted, Shift: p.repeater.shift,
		Foreground:  savedUnless(p.emu.ForegroundColor(), fresh.ForegroundColor()),
		Background:  savedUnless(p.emu.BackgroundColor(), fresh.BackgroundColor()),
		CursorColor: savedUnless(p.emu.CursorColor(), fresh.CursorColor()),
		Printed:     p.printed,
		Unfinished:  p.repeater.unfinished, Last: p.repeater.last,
		Unsent: append(p.unwritten, slices.Concat(p.input.Drain()...)...),
		Name:   p.name, Args: p.args, StartDir: p.startDir, Boxed: p.boxed, Inner: p.inner, Root: p.root, Waiting: p.waiting.Load(),
		Title: p.oscTitle, TitledBy: p.titledBy, Dir: p.oscDir,
		Token: p.token, ResumePID: p.resume.pid, ResumeArgv: p.resume.argv,
		Ending: p.ending, AgentDir: p.agentDir, AtWork: p.motion.AtWork(time.Now()), Kind: p.kind, TypedInto: p.typedInto,
		Lines: savedLineEditing{
			EnteredAt: p.lines.enteredAt, Raw: p.lines.raw, Pastes: p.lines.pastes, Taken: p.lines.taken,
			Workers: p.lines.workers, Idle: p.lines.idle, IdleSince: p.lines.idleSince,
		},
		Seq: p.seq, PID: p.pid,
	}
	select {
	case <-p.readsLines:
		s.ReadsLines = true
	default:
	}
	for mode, on := range p.hidden.modes {
		_, isANSI := mode.(ansi.ANSIMode)
		s.Modes = append(s.Modes, savedMode{Number: mode.Mode(), ANSI: isANSI, On: on})
	}
	slices.SortFunc(s.Modes, func(a, b savedMode) int {
		if a.ANSI != b.ANSI {
			return map[bool]int{false: -1, true: 1}[a.ANSI]
		}
		return a.Number - b.Number
	})
	return s
}

// probe reads the screens, and by writing to them what else there is to the
// emulator.
func (p *pane) probe(s *savedPane, book *lookBook) {
	shown := &s.Main
	if s.InFull {
		shown = &s.Full
	}
	shown.Rows, shown.Cursor = p.savedRows(book), p.savedCursor()
	// From here on nobody is to hear of what the output does.
	p.emu.SetCallbacks(cvt.Callbacks{})
	p.write("\x18") // ends a string that is half sent
	shown.Region = p.probeRegion()
	s.Wraps = p.probeWrap()
	shown.Cursor.Look = p.probePen(book)
	s.Tabs = p.probeTabs()
	shown.Saved = p.probeSavedCursor(book)

	if s.InFull {
		p.write("\x1b[?1047l")
		s.Main.Rows, s.Main.Cursor = p.savedRows(book), p.savedCursor()
		s.Main.Region = p.probeRegion()
		s.Main.Cursor.Look = p.probePen(book)
		s.Main.Saved = p.probeSavedCursor(book)
		return
	}
	size := p.hidden.fullScreen
	if size == (domain.Size{}) {
		return // no program has used the other screen
	}
	p.emu.Resize(size.W, size.H)
	p.write("\x1b[?1047h")
	if s.Full.Region = p.probeRegion(); s.Full.Region != nil {
		s.FullW, s.FullH = size.W, size.H
	}
	s.Full.Saved = p.probeSavedCursor(book)
}

func (p *pane) write(output string) { _, _ = p.emu.WriteString(output) }

func (p *pane) savedRows(book *lookBook) []savedLine {
	rows := make([]savedLine, p.emu.Height())
	cells := make(uv.Line, p.emu.Width())
	for y := range rows {
		for x := range cells {
			cells[x] = *p.emu.CellAt(x, y)
		}
		rows[y] = book.line(cells)
	}
	return rows
}

// savedCursor is the cursor without its look, which takes printing to see.
func (p *pane) savedCursor() savedCursor {
	at := p.emu.CursorPosition()
	shape, blinks := p.emu.CursorStyle()
	return savedCursor{X: at.X, Y: at.Y, Shape: int(shape), Steady: !blinks, Hidden: p.emu.CursorHidden()}
}

// probeMark fills the screen before a probe and probeChar is printed on it.
// No character set changes either.
const probeMark, probeChar = "M", "A"

func (p *pane) fill() {
	for y := range p.emu.Height() {
		for x := range p.emu.Width() {
			p.emu.SetCell(x, y, &uv.Cell{Content: probeMark, Width: 1})
		}
	}
}

func (p *pane) marked(x, y int) bool { return p.emu.CellAt(x, y).Content == probeMark }

// probeRegion scrolls a full screen, which leaves a blank row at the edge of the
// region. That neither moves the cursor nor changes whether the next character wraps.
func (p *pane) probeRegion() *savedRegion {
	w, h := p.emu.Width(), p.emu.Height()
	blank := func(scroll string) (r savedRegion) {
		p.fill()
		p.write(scroll)
		for y := range h {
			for x := range w {
				if p.marked(x, y) {
					continue
				}
				if r.Right == 0 {
					r.Left, r.Top = x, y
				}
				r.Right, r.Bottom = x+1, y+1
			}
		}
		return r
	}
	r := blank("\x1b[S")
	r.Top = blank("\x1b[T").Top
	if r == (savedRegion{Right: w, Bottom: h}) {
		return nil
	}
	return &r
}

// probeWrap reports whether the next character goes on the next row, by printing
// it. ESC M first takes the cursor up to where that row is within the region, as
// it changes nothing about the answer.
func (p *pane) probeWrap() bool {
	w, h := p.emu.Width(), p.emu.Height()
	if w == 1 && h == 1 {
		// There is no other cell to print in. A wider screen shows it, and one this
		// small has no region or tabs to lose by that.
		p.emu.Resize(3, 1)
		wraps := p.emu.CursorPosition().X == 1
		p.emu.Resize(1, 1)
		return wraps
	}
	p.write(strings.Repeat("\x1bM", h))
	p.fill()
	at := p.emu.CursorPosition()
	p.write("\x1b[?7h" + probeChar)
	if p.emu.CellAt(at.X, at.Y).Content != probeChar {
		return true
	}
	// On a screen of one row the next is the same one, scrolled.
	return h == 1 && at.X == 0 && !p.marked(1, 0)
}

// probePen also turns off origin mode, so that later probes start in the corner.
func (p *pane) probePen(book *lookBook) int {
	p.write("\x1b[?6l\x1b[H" + probeChar)
	c := p.emu.CellAt(0, 0)
	return book.look(c.Style, c.Link)
}

func (p *pane) probeSavedCursor(book *lookBook) savedCursor {
	p.write("\x1b8")
	c := p.savedCursor()
	c.Look = p.probePen(book)
	return c
}

// probeTabs undoes the scroll region, whose right edge would stop a tab.
func (p *pane) probeTabs() []int {
	p.write("\x1b[?69h\x1b[s\x1b[r\x1b[?69l\x1b[H")
	var tabs []int
	for {
		p.write("\t")
		x := p.emu.CursorPosition().X
		if x >= p.emu.Width()-1 {
			return tabs
		}
		tabs = append(tabs, x)
	}
}

func (p *pane) sizeNow() domain.Size { return domain.Size{W: p.emu.Width(), H: p.emu.Height()} }
