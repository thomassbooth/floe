// Package drive runs a real floe in a terminal that nobody sees, apart from the
// user's own floe, and reads its screen. The end-to-end tests use it, and the
// command in cmd. It is not part of floe.
package drive

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

// errRedriveOpen is what macOS at times says of a terminal when others are opened
// at the same moment, with nothing started. The terminal adapter tells why.
const errRedriveOpen = ^syscall.Errno(5) // -6

// Place is where a floe under trial finds and keeps everything, so that it never
// touches the settings, sessions or server of whoever runs it.
type Place struct {
	Home, Shell string
	// Profile is what an interactive sh reads as it starts.
	Profile string
	// Config, State and Runtime are XDG_CONFIG_HOME, XDG_STATE_HOME and
	// FLOE_RUNTIME_DIR. Socket paths are short on macOS, so Runtime must be too.
	Config, State, Runtime string
}

// Env is the environment for a floe in that place, in a true color xterm.
func (p Place) Env() []string {
	// This may itself run inside floe, whose FLOE variables must not leak in:
	// they lead to the user's own server.
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "FLOE" || strings.HasPrefix(name, "FLOE_") || name == "COLORTERM" || name == "NO_COLOR" ||
			strings.HasPrefix(name, "TERM") || strings.HasPrefix(name, "CLICOLOR")
	})
	// Without a UTF-8 locale, as in a shell that a tool starts, sh reads the
	// bytes of a name one by one.
	utf8 := func(v string) bool {
		name, value, _ := strings.Cut(v, "=")
		return (name == "LC_ALL" || name == "LC_CTYPE" || name == "LANG") && value != ""
	}
	if !slices.ContainsFunc(env, utf8) {
		env = append(env, "LC_ALL=en_US.UTF-8")
	}
	return append(env,
		"ENV="+p.Profile,
		"HOME="+p.Home,
		"SHELL="+p.Shell,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"XDG_CONFIG_HOME="+p.Config,
		"XDG_STATE_HOME="+p.State,
		"FLOE_RUNTIME_DIR="+p.Runtime,
	)
}

// Options say which floe to start, and in what terminal.
type Options struct {
	Binary string
	Args   []string
	// Env is the whole environment, usually that of a Place.
	Env           []string
	Width, Height int
	// Background is what the terminal reports when floe asks, if not nil.
	Background color.Color
	// Dir is the folder that it starts in, or that of whoever starts it.
	Dir string
}

// Terminal is an outer terminal running floe.
type Terminal struct {
	cmd           *exec.Cmd
	pty           *os.File
	done          chan struct{}
	mu            sync.Mutex
	emu           *cvt.Emulator
	clipboard     string
	notifications []string
	tap           func([]byte)
	// printed is when floe last printed something.
	printed time.Time
	// frame is the part of one that has come so far. See show.
	frame []byte
}

// Start runs floe in a terminal of its own. Close ends it, but not the server it
// started: see StopServer.
func Start(o Options) (*Terminal, error) {
	cmd := exec.Command(o.Binary, o.Args...)
	cmd.Env, cmd.Dir = o.Env, o.Dir
	size := &pty.Winsize{Cols: uint16(o.Width), Rows: uint16(o.Height)}
	f, tty, err := start(cmd, size)
	for range 100 {
		if !errors.Is(err, errRedriveOpen) {
			break
		}
		f, tty, err = start(cmd, size)
	}
	if err != nil {
		return nil, err
	}
	t := &Terminal{cmd: cmd, pty: f, emu: cvt.NewEmulator(o.Width, o.Height), done: make(chan struct{})}
	if o.Background != nil {
		t.emu.SetDefaultBackgroundColor(o.Background)
	}
	// Knowing the mode by now, it tells floe so when asked.
	t.emu.Write([]byte(ansi.ResetModeSynchronizedOutput))
	// Play the outer terminal's clipboard: keep what floe copies with OSC 52.
	t.emu.RegisterOscHandler(52, func(data []byte) bool {
		parts := strings.SplitN(string(data), ";", 3)
		if len(parts) == 3 {
			if text, err := base64.StdEncoding.DecodeString(parts[2]); err == nil {
				t.clipboard = string(text) // runs inside Write, under t.mu
			}
		}
		return true
	})
	// Desktop notifications come as OSC 9.
	t.emu.RegisterOscHandler(9, func(data []byte) bool {
		if _, text, ok := strings.Cut(string(data), ";"); ok {
			t.notifications = append(t.notifications, text) // under t.mu
		}
		return true
	})

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				t.mu.Lock()
				if t.tap != nil {
					t.tap(buf[:n])
				}
				t.printed = time.Now()
				t.show(buf[:n])
				t.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	// Answer the terminal queries Bubble Tea sends at startup.
	go io.Copy(f, t.emu)
	go func() {
		cmd.Wait()
		tty.Close()
		close(t.done)
	}()
	return t, nil
}

// start is pty.StartWithSize, but also returns the end of the terminal that the
// program has, to be closed once it is over. While nobody else has that open, macOS
// now and then drops what a program printed right before it exited.
func start(cmd *exec.Cmd, size *pty.Winsize) (f, tty *os.File, err error) {
	f, tty, err = pty.Open()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err = pty.Setsize(f, size); err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = f.Close()
		_ = tty.Close()
		return nil, nil, err
	}
	return f, tty, nil
}

// show puts what floe printed on the screen, a frame only once all of it is
// there, as terminals with synchronized output do. Whoever reads the screen would
// else get half of one, with some of the frame before still below it.
func (t *Terminal) show(printed []byte) {
	t.frame = append(t.frame, printed...)
	whole := len(t.frame)
	if begun := bytes.LastIndex(t.frame, []byte(ansi.SetModeSynchronizedOutput)); begun > bytes.LastIndex(t.frame, []byte(ansi.ResetModeSynchronizedOutput)) {
		whole = begun
	} else {
		// The mark that begins one can come in two parts too.
		for n := min(len(ansi.SetModeSynchronizedOutput)-1, whole); n > 0; n-- {
			if strings.HasPrefix(ansi.SetModeSynchronizedOutput, string(t.frame[whole-n:])) {
				whole -= n
				break
			}
		}
	}
	t.emu.Write(t.frame[:whole])
	t.frame = append(t.frame[:0], t.frame[whole:]...)
}

// Close kills floe's client and closes its terminal.
func (t *Terminal) Close() {
	t.cmd.Process.Kill()
	<-t.done
	t.pty.Close()
}

// Process is floe's client.
func (t *Terminal) Process() *os.Process { return t.cmd.Process }

// Done is closed once floe's client has ended.
func (t *Terminal) Done() <-chan struct{} { return t.done }

// Send types bytes as the terminal would send them.
func (t *Terminal) Send(s string) error {
	_, err := t.pty.WriteString(s)
	return err
}

// Click presses and releases the left mouse button on a cell, counted from 0.
func (t *Terminal) Click(x, y int) error {
	return t.Send(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x+1, y+1, x+1, y+1))
}

// Resize changes the size of the terminal floe runs in.
func (t *Terminal) Resize(w, h int) error {
	t.mu.Lock()
	t.emu.Resize(w, h)
	t.mu.Unlock()
	return pty.Setsize(t.pty, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
}

// Tap has f get all that floe prints, as it comes, until the next Tap. It may be nil.
func (t *Terminal) Tap(f func([]byte)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tap = f
}

// Look gives see the emulator while nothing changes it.
func (t *Terminal) Look(see func(*cvt.Emulator)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	see(t.emu)
}

// Cell is what is at a place on the screen, the zero cell if nothing is.
func (t *Terminal) Cell(x, y int) (c uv.Cell) {
	t.Look(func(emu *cvt.Emulator) {
		if at := emu.CellAt(x, y); at != nil {
			c = *at
		}
	})
	return c
}

// Screen is the text on the screen, a line for each row.
func (t *Terminal) Screen() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	for y := range t.emu.Height() {
		for x := 0; x < t.emu.Width(); {
			c := t.emu.CellAt(x, y)
			if c == nil || c.Content == "" {
				b.WriteByte(' ')
				x++
				continue
			}
			b.WriteString(c.Content)
			x += max(c.Width, 1)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// Clipboard is what floe last copied.
func (t *Terminal) Clipboard() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.clipboard
}

// Notifications are the desktop notifications floe has sent.
func (t *Terminal) Notifications() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.notifications)
}

// WaitUntil waits until ok says yes to the screen, which it returns with whether
// that came within the limit.
func (t *Terminal) WaitUntil(limit time.Duration, ok func(screen string) bool) (screen string, came bool) {
	deadline := time.Now().Add(limit)
	for {
		s := t.Screen()
		if ok(s) {
			return s, true
		}
		if time.Now().After(deadline) {
			return s, false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Settle waits until floe has printed nothing for as long as quiet, counted from now
// at the earliest, but no longer than limit.
func (t *Terminal) Settle(quiet, limit time.Duration) {
	began := time.Now()
	for {
		t.mu.Lock()
		last := t.printed
		t.mu.Unlock()
		if last.Before(began) {
			last = began
		}
		if time.Since(last) >= quiet || time.Since(began) >= limit {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
