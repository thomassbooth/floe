package terminal

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// restorePane makes a pane from what save wrote, and returns the process that it
// had, or 0 if that had yet to start. The pane has neither that nor a terminal
// yet, and nothing reads its output or passes on its input. What was never sent
// of the input is in its queue. A pane that is ending is still to be killed.
func restorePane(state []byte, notify func(kind domain.NoticeKind, text string), retitled func()) (p *pane, pid int, err error) {
	s, err := decodePane(state)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if v := recover(); v != nil {
			logPanic("restoring "+s.Name, v)
			p, pid, err = nil, 0, fmt.Errorf("restore %s: %v", s.Name, v)
		}
	}()
	// A window made smaller can have left a cursor outside of its screen, where
	// one gets only on a screen that is large enough.
	size := domain.Size{W: max(s.W, s.FullW), H: max(s.H, s.FullH)}
	for _, c := range []savedCursor{s.Main.Cursor, s.Main.Saved, s.Full.Cursor, s.Full.Saved} {
		size = domain.Size{W: max(size.W, c.X+1), H: max(size.H, c.Y+1)}
	}
	p = newPane(size, s.Name, s.StartDir, domain.Program{Args: s.Args, Sandbox: s.Boxed}, notify, retitled)
	p.inner, p.root = s.Inner, s.Root
	p.waiting.Store(s.Waiting)
	r := &restorer{pane: p, savedPane: s}
	r.screens()
	r.rest()
	return p, s.PID, nil
}

type restorer struct {
	*pane
	*savedPane
}

// The modes that are more than a setting, as they also switch between the
// screens, save the cursor or hide it.
const (
	cursorShown     = 25
	fullScreen      = 1047
	cursorSaved     = 1048
	fullScreenSaved = 1049
)

func (r *restorer) isOn(number int) bool {
	return slices.Contains(r.Modes, savedMode{Number: number, On: true})
}

// screens brings back both screens with their cursors. The order matters: going
// to the full screen copies the cursor there and clears that screen, a resize
// undoes scroll regions and tabs, and cursors outside of the screen can only be
// made before it. ESC 8 brings those back later.
func (r *restorer) screens() {
	r.switchingModes()
	r.write(r.cursor(r.Main.Saved) + "\x1b7" + r.cursor(r.Main.Cursor))

	r.write("\x1b[?1047h" + r.cursor(r.Full.Saved) + "\x1b7")
	if r.FullW > 0 {
		r.emu.Resize(r.FullW, r.FullH)
	} else {
		r.emu.Resize(r.W, r.H)
	}
	if r.InFull {
		r.tabs() // the last resize is over, and the main screen's cursor is not to move
	}
	r.region(r.Full.Region)
	r.hidden.fullScreen = r.sizeNow()
	// Whether the cursor shows is also a setting that programs can ask for. It can
	// differ from what the cursor of the main screen has, and is set from here.
	r.write(r.onOff(cursorShown, !slices.Contains(r.Modes, savedMode{Number: cursorShown})))
	if !r.InFull && r.isOn(fullScreen) {
		r.write("\x1b[?1049l")
	} else {
		r.write("\x1b[?1047l")
	}

	if r.sizeNow() != (domain.Size{W: r.W, H: r.H}) {
		r.emu.Resize(r.W, r.H)
	}
	if !r.InFull {
		r.tabs()
	}
	r.region(r.Main.Region)
	r.place(r.Main, !r.InFull)
	r.rows(r.Main.Rows)
	if !r.InFull {
		return
	}
	if r.isOn(fullScreen) {
		r.write("\x1b[?1047h")
	} else {
		// This saves the main screen's cursor, as it did for the program.
		r.write("\x1b[?1049h")
	}
	r.place(r.Full, true)
	r.rows(r.Full.Rows)
}

// switchingModes sets those of the modes that switch screens and save the cursor
// whose setting no later step brings about. They do that now, when there is
// nothing yet to spoil.
func (r *restorer) switchingModes() {
	if r.isOn(cursorSaved) {
		r.write("\x1b[?1048h")
	}
	if r.isOn(fullScreenSaved) {
		r.write("\x1b[?1049h\x1b[?1047l")
	}
}

func (r *restorer) onOff(mode int, on bool) string {
	if on {
		return fmt.Sprintf("\x1b[?%dh", mode)
	}
	return fmt.Sprintf("\x1b[?%dl", mode)
}

func goTo(x, y int) string { return fmt.Sprintf("\x1b[%d;%dH", y+1, x+1) }

// cursor sets all there is to a cursor.
func (r *restorer) cursor(c savedCursor) string {
	return goTo(c.X, c.Y) + r.onOff(cursorShown, !c.Hidden) + r.drawing(c)
}

// drawing sets what a cursor looks like and prints with.
func (r *restorer) drawing(c savedCursor) string {
	style, link := r.look(c.Look)
	shape := 2*c.Shape + 1
	if c.Steady {
		shape++
	}
	return pen(style) + fmt.Sprintf("\x1b]8;%s;%s\x1b\\\x1b[%d q", link.Params, link.URL, shape)
}

// pen returns the sequences for a style. The library writes no transparency.
func pen(style uv.Style) string {
	var b strings.Builder
	for _, c := range []struct {
		code int
		of   *color.Color
	}{{38, &style.Fg}, {48, &style.Bg}, {58, &style.UnderlineColor}} {
		if of, ok := (*c.of).(color.RGBA64); ok && of.A != 0xffff {
			fmt.Fprintf(&b, "\x1b[%d:6::%d:%d:%d:%dm", c.code, of.R>>8, of.G>>8, of.B>>8, of.A>>8)
			*c.of = nil
		}
	}
	return "\x1b[m" + style.String() + b.String()
}

func (r *restorer) region(at *savedRegion) {
	if at == nil {
		return
	}
	r.write(fmt.Sprintf("\x1b[?69h\x1b[%d;%ds\x1b[%d;%dr\x1b[?69l", at.Left+1, at.Right, at.Top+1, at.Bottom))
}

func (r *restorer) tabs() {
	r.write("\x1b[3g")
	for _, x := range r.Tabs {
		r.write(goTo(x, 0) + "\x1bH")
	}
}

// place puts the cursor of the screen that shows where it was. With current it
// is the one the program uses, so Wraps is about it.
func (r *restorer) place(on savedScreen, current bool) {
	c := on.Cursor
	wraps := current && r.Wraps
	if r.emu.CursorHidden() != c.Hidden && on.Saved.Hidden == c.Hidden {
		r.write("\x1b8")
	}
	switch inside := c.X < r.W && c.Y < r.H; {
	case inside && wraps:
		r.placeWrapping(c)
	case inside:
		r.write(goTo(c.X, c.Y))
	default:
		if wraps {
			r.write(goTo(r.W-1, 0) + probeChar)
		}
		if at := r.emu.CursorPosition(); wraps || at.X != c.X || at.Y != c.Y {
			r.write("\x1b8")
		}
	}
	if r.emu.CursorHidden() != c.Hidden {
		r.write(r.onOff(cursorShown, !c.Hidden))
	}
	r.write(r.drawing(c))
}

// placeWrapping prints in the last column, so that the next character wraps, and
// goes back from there by a tab stop, as any other way would undo that.
func (r *restorer) placeWrapping(c savedCursor) {
	r.write(goTo(c.X, c.Y) + "\x1bH" + goTo(r.W-1, c.Y) + probeChar)
	if c.X < r.W-1 {
		back := 1
		for _, x := range r.Tabs {
			if x > c.X {
				back++
			}
		}
		r.write(fmt.Sprintf("\x1b[%dZ", back))
	}
	if !slices.Contains(r.Tabs, c.X) {
		r.write("\x1b[g")
	}
}

// rows puts back the cells of the screen that shows, exactly as they were:
// SetCell would mend a wide character that was cut in half.
func (r *restorer) rows(rows []savedLine) {
	buf := make(uv.Line, 0, r.W)
	for y, row := range rows {
		buf = r.cells(row, buf)
		// This has the emulator look at the whole row when it scrolls or clears.
		r.emu.SetCell(r.W-1, y, &uv.Cell{Content: probeMark, Width: 1})
		for x := range buf {
			if at := r.emu.CellAt(x, y); at != nil {
				*at = buf[x]
			}
		}
	}
}

// rest brings back all but the screens.
func (r *restorer) rest() {
	p, s := r.pane, r.savedPane
	var buf uv.Line
	for _, line := range s.History {
		buf = r.cells(line, buf)
		p.emu.Scrollback().Push(buf)
	}
	p.printed = s.Printed
	p.covered = nil
	if s.Covered != nil {
		p.covered = &coveredScreen{rows: cvt.NewScrollback(len(s.Covered.Rows)), resized: s.Covered.Resized}
		for _, row := range s.Covered.Rows {
			buf = r.cells(row, buf)
			p.covered.rows.Push(buf)
		}
	}

	for set, final := range s.Charsets {
		if final != 0 {
			r.write("\x1b" + string(rune('('+set)) + string(rune(final)))
		}
	}
	switch s.Shifted {
	case 2:
		r.write("\x1bn")
	case 3:
		r.write("\x1bo")
	}
	r.modes()
	if s.Foreground != nil {
		p.emu.SetForegroundColor(s.Foreground.color())
	}
	if s.Background != nil {
		p.emu.SetBackgroundColor(s.Background.color())
	}
	if s.CursorColor != nil {
		p.emu.SetCursorColor(s.CursorColor.color())
	}

	unfinished := s.Unfinished
	if s.Shift != 0 {
		unfinished = append([]byte{s.Shift}, unfinished...)
	}
	for len(unfinished) > 0 {
		unfinished = p.repeater.write(unfinished)
	}
	p.repeater.last = s.Last
	if len(s.Unsent) > 0 {
		p.unsent.Add(int64(len(s.Unsent)))
		p.input.Push(s.Unsent)
	}

	p.oscTitle, p.titledBy, p.oscDir = s.Title, s.TitledBy, s.Dir
	p.token, p.resume = s.Token, resumeReport{pid: s.ResumePID, argv: s.ResumeArgv}
	p.ending = s.Ending
	p.agentDir, p.kind, p.typedInto, p.seq = s.AgentDir, s.Kind, s.TypedInto, s.Seq
	p.motion.GoOn(s.AtWork, time.Now())
	p.lines = lineEditing{
		enteredAt: s.Lines.EnteredAt, raw: s.Lines.Raw, pastes: s.Lines.Pastes, taken: s.Lines.Taken,
		workers: s.Lines.Workers, idle: s.Lines.Idle, idleSince: s.Lines.IdleSince,
	}
	if s.ReadsLines {
		p.readsOnce.Do(func() { close(p.readsLines) })
	}
}

func (r *restorer) modes() {
	clear(r.hidden.modes)
	for _, mode := range r.Modes {
		var m ansi.Mode = ansi.DECMode(mode.Number)
		if mode.ANSI {
			m = ansi.ANSIMode(mode.Number)
		}
		switch m {
		case ansi.DECMode(cursorShown), ansi.DECMode(fullScreen), ansi.DECMode(cursorSaved), ansi.DECMode(fullScreenSaved):
		case ansi.ModeInBandResize:
			r.setInBandResize(mode.On)
		default:
			if mode.On {
				r.write(ansi.SetMode(m))
			} else {
				r.write(ansi.ResetMode(m))
			}
		}
		r.hidden.modes[m] = mode.On
	}
}

// setInBandResize drops the size that the emulator tells the program at once,
// which was told when the program set the mode.
func (r *restorer) setInBandResize(on bool) {
	if !on {
		r.write(ansi.ResetModeInBandResize)
		return
	}
	told := make(chan struct{})
	go func() {
		defer close(told)
		_, _ = r.emu.Read(make([]byte, 256))
	}()
	r.write(ansi.SetModeInBandResize)
	<-told
}

func savedUnless(c, usual color.Color) *savedColor {
	saved := saveColor(c)
	if saved == saveColor(usual) {
		return nil
	}
	return &saved
}
