// Package e2e runs the real floe binary in a pseudo-terminal and checks what
// a user would see on screen.
package e2e

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

var binary string

func TestMain(m *testing.M) {
	if dir := os.Getenv(fakeClaudeEnv); dir != "" {
		runFakeClaude(dir)
		return
	}
	if runBenchProgram() {
		return
	}
	if runPlayer() {
		return
	}
	dir, err := os.MkdirTemp("", "floe-e2e")
	if err != nil {
		panic(err)
	}
	sweep, err := startSweeper(dir)
	if err != nil {
		panic(err)
	}
	if err := putLauncher(dir); err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "floe")
	// One tag has it wait half a second where it would wait 30 to try a task again,
	// the other has windows glide for 1.5 seconds, of which a busy machine shows some.
	build := exec.Command("go", "build", "-tags", "hastyretry,slowmotion", "-o", binary, "../cmd/floe")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		panic(err)
	}
	// As in putLauncher, so the first test does not wait for its scan.
	if err := exec.Command(binary, "version").Run(); err != nil {
		panic(err)
	}
	// Floe asks the claude on PATH for its version. The machine's own must
	// neither run nor matter, so this one is found first and gives none.
	if err := putClaude(filepath.Join(dir, "bin"), ""); err != nil {
		panic(err)
	}
	os.Setenv("PATH", filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	stops = filepath.Join(dir, "stops")
	home = filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		panic(err)
	}
	code := m.Run()
	if noted, _ := os.ReadFile(stops); len(noted) > 0 {
		fmt.Fprintf(os.Stderr, "macOS stopped %d programs as they started, which their shells brought back\n", len(noted))
	}
	if err := checkNoServers(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = max(code, 1)
	}
	sweep()
	os.Exit(code)
}

// launcher is the one script that every program of the tests is a link to. It
// runs the text kept for the path it was started by, as that process.
var launcher string

// putLauncher writes the launcher in dir. macOS scans every new executable
// when it first runs, one after another for the whole machine, which takes
// longer than most tests when each has programs of its own. So this is the
// only one, and its first run is here, where nothing times it.
func putLauncher(dir string) error {
	launcher = filepath.Join(dir, "launcher")
	script := "#!/bin/sh\n[ \"$0\" != '" + launcher + "' ] || exit 0\n" + unstopped + "\n. \"" + programTexts(dir) + "$0\"\n"
	if err := writeExecutable(launcher, []byte(script)); err != nil {
		return err
	}
	return exec.Command(launcher).Run()
}

// programTexts is where the launcher in dir finds what to run, under the path
// of each program.
func programTexts(dir string) string { return filepath.Join(dir, "programs") }

// putProgram makes path a shell script to run by that path or its name.
// Another call changes what it does.
func putProgram(path, body string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("a program needs its whole path, not %q", path)
	}
	text := filepath.Join(programTexts(filepath.Dir(launcher)), path)
	if err := os.MkdirAll(filepath.Dir(text), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(text, []byte(body), 0o644); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Symlink(launcher, path)
}

// writeExecutable has no other test start a process meanwhile. That would hold
// the file open for a moment, and Linux refuses to run one open for writing.
// For a shell script use putProgram, which costs no scan.
func writeExecutable(path string, data []byte) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, data, 0o755)
}

// writeOwnProgram writes a shell script that is a file of its own, for where
// floe would see a link. macOS scans it, so its first run is here, where
// nothing times it, and does nothing.
func writeOwnProgram(t *testing.T, path, body string) {
	t.Helper()
	const firstRun = "FLOE_TEST_FIRST_RUN"
	script := "#!/bin/sh\n[ -z \"$" + firstRun + "\" ] || exit 0\n" + body
	if err := writeExecutable(path, []byte(script)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path)
	cmd.Env = append(os.Environ(), firstRun+"=1")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

func writeProgram(t *testing.T, path, body string) {
	t.Helper()
	if err := putProgram(path, body); err != nil {
		t.Fatal(err)
	}
}

// term is an outer terminal running floe.
type term struct {
	t   *testing.T
	cmd *exec.Cmd
	pty *os.File
	// env is floe's environment, which also finds its server.
	env           []string
	mu            sync.Mutex
	emu           *cvt.Emulator
	done          chan struct{}
	clipboard     string
	notifications []string
	// tap also gets all that floe prints, as it comes.
	tap func([]byte)
	// frame is the part of one that has come so far. See show.
	frame []byte
}

// show puts what floe printed on the screen, a frame only once all of it is
// there, as terminals with synchronized output do. A test would else read half
// of one, with some of the frame before still below it.
func (tm *term) show(printed []byte) {
	tm.frame = append(tm.frame, printed...)
	whole := len(tm.frame)
	if begun := bytes.LastIndex(tm.frame, []byte(ansi.SetModeSynchronizedOutput)); begun > bytes.LastIndex(tm.frame, []byte(ansi.ResetModeSynchronizedOutput)) {
		whole = begun
	} else {
		// The mark that begins one can come in two parts too.
		for n := min(len(ansi.SetModeSynchronizedOutput)-1, whole); n > 0; n-- {
			if strings.HasPrefix(ansi.SetModeSynchronizedOutput, string(tm.frame[whole-n:])) {
				whole -= n
				break
			}
		}
	}
	tm.emu.Write(tm.frame[:whole])
	tm.frame = append(tm.frame[:0], tm.frame[whole:]...)
}

func launch(t *testing.T, w, h int) *term {
	t.Helper()
	return launchShell(t, w, h, "/bin/sh")
}

func launchShell(t *testing.T, w, h int, shell string) *term {
	t.Helper()
	return launchWith(t, options{w: w, h: h, shell: shell})
}

type options struct {
	w, h  int
	shell string
	// config, state and runtime are XDG_CONFIG_HOME, XDG_STATE_HOME and
	// FLOE_RUNTIME_DIR. Reusing one carries settings, sessions or the server
	// across launches.
	config, state string
	runtime       string
	// binary replaces the floe built for the tests.
	binary string
	// background is what the outer terminal reports when floe asks.
	background color.Color
	// animate leaves floe.conf to the test. Otherwise animations are
	// off, so checks of a layout never see windows on the way to it.
	animate bool
	// sidebar leaves the sidebar at its default. Otherwise it is off, so
	// windows start at the left edge of the screen.
	sidebar bool
	env     []string
	args    []string
}

// shellProfile gives the shells in floe's windows a plain prompt. It also
// brings back a program that was stopped for reading or setting the terminal:
// on a busy Mac one that is quick gets there before its shell has put it in
// front. Each time is noted in stops. That comes too late for an stty with
// more after it on its line, which the shell goes on to, so stty is never
// stopped for it: see unstopped. Nor does it help cat, whose read then fails, so
// cat starts only once it is in front.
func shellProfile() string {
	return "PS1='$ '\nPROMPT_COMMAND='case $(jobs) in *\"Stopped(SIGTT\"*) echo >> \"" + stops + "\"; fg > /dev/null ;; esac'\n" +
		"stty() { ( " + unstopped + "; command stty \"$@\" ); }\n" +
		"cat() { /bin/sh -c 'until case $(ps -o stat= -p $$) in *+*) ;; *) false ;; esac; do sleep 0.01; done; exec cat \"$@\"' cat \"$@\"; }\n"
}

// unstopped has a shell and what it starts set the terminal even while they
// are not in front.
const unstopped = `trap "" TTOU`

// stops has a line for each program that shellProfile brought back.
var stops string

// home is every test's home directory unless it has one of its own, so that
// none can reach the settings of whoever runs the tests.
var home string

// errRedriveOpen is what macOS at times says of a terminal when others are opened
// at the same moment, with nothing started. The terminal adapter tells why.
const errRedriveOpen = ^syscall.Errno(5) // -6

func launchWith(t *testing.T, o options) *term {
	t.Helper()
	w, h, shell := o.w, o.h, o.shell
	if shell == "" {
		shell = "/bin/sh"
	}
	if o.config == "" {
		o.config = t.TempDir()
	}
	if o.state == "" {
		o.state = t.TempDir()
	}
	if o.runtime == "" {
		o.runtime = runtimeDir(t)
	}
	if testing.Short() {
		t.Skip("e2e tests are slow")
	}
	switch {
	case o.animate:
	case o.sidebar:
		writeConfigAsIs(t, o.config, "animations off\n")
	default:
		writeConfig(t, o.config, "animations off\n")
	}
	// Emulate a true color xterm. The tests may run inside floe, whose FLOE
	// variables must not leak in.
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "FLOE" || strings.HasPrefix(name, "FLOE_") || name == "COLORTERM" || name == "NO_COLOR" ||
			strings.HasPrefix(name, "TERM") || strings.HasPrefix(name, "CLICOLOR")
	})
	// A plain "$ " prompt is easy to find and never wraps, as one with a
	// long host name can. An interactive sh reads ENV after the profile.
	profile := filepath.Join(t.TempDir(), "profile.sh")
	if err := os.WriteFile(profile, []byte(shellProfile()), 0o644); err != nil {
		t.Fatal(err)
	}
	// Without a UTF-8 locale, as in a shell that a tool starts, sh reads the
	// bytes of a name one by one.
	utf8 := func(v string) bool {
		name, value, _ := strings.Cut(v, "=")
		return (name == "LC_ALL" || name == "LC_CTYPE" || name == "LANG") && value != ""
	}
	if !slices.ContainsFunc(env, utf8) {
		env = append(env, "LC_ALL=en_US.UTF-8")
	}
	env = append(env,
		"ENV="+profile,
		"HOME="+home,
		"SHELL="+shell,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"XDG_CONFIG_HOME="+o.config,
		"XDG_STATE_HOME="+o.state,
		"FLOE_RUNTIME_DIR="+o.runtime,
	)
	env = append(env, o.env...)
	if o.binary == "" {
		o.binary = binary
	}
	addServerState(o.runtime, o.state)
	cmd := exec.Command(o.binary, o.args...)
	cmd.Env = env
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
	for range 100 {
		if !errors.Is(err, errRedriveOpen) {
			break
		}
		f, err = pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)})
	}
	if err != nil {
		t.Fatal(err)
	}
	tm := &term{t: t, cmd: cmd, env: env, pty: f, emu: cvt.NewEmulator(w, h), done: make(chan struct{})}
	if o.background != nil {
		tm.emu.SetDefaultBackgroundColor(o.background)
	}
	// Knowing the mode by now, it tells floe so when asked.
	tm.emu.Write([]byte(ansi.ResetModeSynchronizedOutput))
	// Play the outer terminal's clipboard: keep what floe copies with OSC 52.
	tm.emu.RegisterOscHandler(52, func(data []byte) bool {
		parts := strings.SplitN(string(data), ";", 3)
		if len(parts) == 3 {
			if text, err := base64.StdEncoding.DecodeString(parts[2]); err == nil {
				tm.clipboard = string(text) // runs inside Write, under tm.mu
			}
		}
		return true
	})
	// Desktop notifications come as OSC 9.
	tm.emu.RegisterOscHandler(9, func(data []byte) bool {
		if _, text, ok := strings.Cut(string(data), ";"); ok {
			tm.notifications = append(tm.notifications, text) // under tm.mu
		}
		return true
	})

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				tm.mu.Lock()
				if tm.tap != nil {
					tm.tap(buf[:n])
				}
				tm.show(buf[:n])
				tm.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	// Answer the terminal queries Bubble Tea sends at startup.
	go io.Copy(f, tm.emu)
	go func() {
		cmd.Wait()
		close(tm.done)
	}()

	t.Cleanup(func() {
		cmd.Process.Kill()
		<-tm.done
		f.Close()
		// Never without env: that would find the user's own server.
		stopServer(t, env, o.runtime)
	})
	return tm
}

// runtimeDir returns a fresh directory for a server's socket. Socket paths
// are short on macOS, so it avoids the long t.TempDir.
func runtimeDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func (tm *term) killServer() {
	tm.t.Helper()
	cmd := exec.Command(binary, "kill-server")
	cmd.Env = tm.env
	if out, err := cmd.CombinedOutput(); err != nil {
		tm.t.Fatalf("kill-server: %v: %s", err, out)
	}
}

func (tm *term) tapOutput(tap func([]byte)) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.tap = tap
}

func (tm *term) send(s string) {
	tm.t.Helper()
	if _, err := tm.pty.WriteString(s); err != nil {
		tm.t.Fatal(err)
	}
}

func (tm *term) typeLine(s string) {
	tm.t.Helper()
	tm.send(s + "\r")
}

func (tm *term) prefix(key string) {
	tm.t.Helper()
	tm.send("\x02")
	time.Sleep(50 * time.Millisecond)
	tm.send(key)
}

func (tm *term) click(x, y int) {
	tm.t.Helper()
	tm.send(fmt.Sprintf("\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x+1, y+1, x+1, y+1))
}

// resize changes the size of the terminal floe runs in.
func (tm *term) resize(w, h int) {
	tm.t.Helper()
	tm.mu.Lock()
	tm.emu.Resize(w, h)
	tm.mu.Unlock()
	if err := pty.Setsize(tm.pty, &pty.Winsize{Cols: uint16(w), Rows: uint16(h)}); err != nil {
		tm.t.Fatal(err)
	}
}

func (tm *term) screen() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	var b strings.Builder
	for y := range tm.emu.Height() {
		for x := 0; x < tm.emu.Width(); {
			c := tm.emu.CellAt(x, y)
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

func (tm *term) fg(x, y int) color.Color {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if c := tm.emu.CellAt(x, y); c != nil {
		return c.Style.Fg
	}
	return nil
}

func (tm *term) lines() []string {
	return strings.Split(strings.TrimSuffix(tm.screen(), "\n"), "\n")
}

// column returns the screen column where substr starts in line, or -1.
func column(line, substr string) int {
	i := strings.Index(line, substr)
	if i < 0 {
		return -1
	}
	return len([]rune(line[:i]))
}

func (tm *term) waitUntil(desc string, ok func(screen string) bool) {
	tm.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := tm.screen()
		if ok(s) {
			return
		}
		if time.Now().After(deadline) {
			tm.t.Fatalf("timed out waiting for %s. Screen:\n%s", desc, s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (tm *term) waitFor(text string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("%q", text), func(s string) bool { return strings.Contains(s, text) })
}

// waitPrompts waits until n shells have drawn their prompt, so typing does
// not race the shell starting up. The list of keys, which can still be open after
// the prefix, has a "$" that is no prompt.
func (tm *term) waitPrompts(n int) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("%d prompts", n), func(s string) bool {
		return strings.Count(s, "$ ")-strings.Count(s, "$  name session") >= n
	})
}

func (tm *term) waitExit() {
	tm.t.Helper()
	select {
	case <-tm.done:
	case <-time.After(10 * time.Second):
		tm.t.Fatalf("floe did not exit. Screen:\n%s", tm.screen())
	}
}

func TestStartsWithOneFramedShell(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("echo hello-$((40+2))")
	tm.waitFor("hello-42")

	lines := tm.lines()
	t.Logf("screen:\n%s", tm.screen())
	if !strings.HasPrefix(lines[0], "╭─ 1 sh ") || !strings.HasSuffix(lines[0], "╮") {
		t.Errorf("top border looks wrong: %q", lines[0])
	}
	if !strings.HasPrefix(lines[22], "╰") || !strings.HasSuffix(lines[22], "╯") {
		t.Errorf("bottom border should sit just above the status bar: %q", lines[22])
	}
	if !strings.HasPrefix(lines[23], "  1   1  ") || !strings.Contains(lines[23], "ctrl+b keys") {
		t.Errorf("status bar looks wrong: %q", lines[23])
	}
}

func TestSplitFocusAndClose(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.typeLine("echo right-pane")
	tm.waitFor("right-pane")

	tm.prefix("-")
	tm.waitFor(" 3 sh ")
	tm.waitPrompts(3)
	t.Logf("after splits:\n%s", tm.screen())

	lines := tm.lines()
	if !strings.HasPrefix(lines[0], "╭─ 1 sh ") || !strings.Contains(lines[0], "┬─ 2 sh ") {
		t.Errorf("expected windows 1 and 2 side by side: %q", lines[0])
	}
	// Of 29 rows, the windows share row 14.
	if !strings.Contains(lines[14], "├─ 3 sh ") {
		t.Errorf("expected window 3 below window 2: %q", lines[14])
	}

	tm.prefix("h")
	tm.typeLine("echo left-pane")
	tm.waitFor("left-pane")
	for _, l := range tm.lines() {
		if i := column(l, "left-pane"); i > 50 {
			t.Fatalf("typed text appeared in the wrong window: %q", l)
		}
	}

	// Close window 1; window 2 and 3 take the full width.
	tm.prefix("x")
	tm.waitUntil("window 1 to close", func(s string) bool { return !strings.Contains(s, " 1 sh ") })
	if l := tm.lines()[0]; !strings.HasPrefix(l, "╭─ 2 sh ") {
		t.Errorf("expected window 2 at the top left: %q", l)
	}
}

func TestKeyboardResizeGrowsFocusedWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.prefix("h")

	// Window 1 is focused and on top; its right border branches off the top
	// one, which marks its width.
	before := column(tm.lines()[0], "┬")
	tm.prefix("L")
	tm.send("LL") // repeat without the prefix
	tm.waitUntil("window 1 to grow by 6", func(string) bool {
		return column(tm.lines()[0], "┬") == before+6
	})
	tm.waitFor("REPEAT")
	tm.send("\x1b")
	tm.waitFor("ctrl+b keys")
}

func TestShellExitClosesWindowAndLastExitQuits(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	tm.typeLine("exit")
	tm.waitUntil("window 2 to close", func(s string) bool { return !strings.Contains(s, " 2 sh ") })
	tm.typeLine("exit")
	tm.waitExit()
}

func TestQuitKillsEverything(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.prefix("q")
	tm.waitExit()
}

func TestClickFocusesWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	// Window 2 is focused: its frame uses the accent color, window 1's not.
	// The border between them is of both.
	accent, muted := tm.fg(99, 0), tm.fg(0, 0)
	if accent == nil || muted == nil || accent == muted {
		t.Fatalf("focused and unfocused frames should differ: %v vs %v", accent, muted)
	}

	tm.click(10, 10)
	tm.waitUntil("window 1 frame to take the accent", func(string) bool { return tm.fg(0, 0) == accent })
	if tm.fg(99, 0) != muted {
		t.Fatal("window 2 frame should lose the accent")
	}
	tm.typeLine("echo clicked-left")
	tm.waitFor("clicked-left")
	for _, l := range tm.lines() {
		if i := column(l, "clicked-left"); i > 50 {
			t.Fatalf("click did not move focus: %q", l)
		}
	}
}

func TestFullScreenAppRendersInsideWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.typeLine("vi -u NONE")
	tm.waitFor("~")
	t.Logf("vi:\n%s", tm.screen())
	tm.send("ihello from vi\x1b")
	tm.waitFor("hello from vi")
	tm.send(":q!\r")
	tm.waitUntil("vi to exit", func(s string) bool { return !strings.Contains(s, "hello from vi") })
}
