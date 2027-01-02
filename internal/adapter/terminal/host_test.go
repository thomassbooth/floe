package terminal

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

func gridText(g domain.Grid) string {
	var b strings.Builder
	for y := range g.Size.H {
		for x := range g.Size.W {
			c := g.At(x, y)
			if c.Width == 0 {
				continue
			}
			b.WriteString(c.Content)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func waitForText(t *testing.T, h *Host, id domain.PaneID, want string) domain.Grid {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		g, _, ok := h.View(id, domain.Live)
		if ok && strings.Contains(gridText(g), want) {
			return g
		}
		if time.Now().After(deadline) {
			t.Fatalf("screen never showed %q:\n%s", want, gridText(g))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitExited(t *testing.T, h *Host, id domain.PaneID) {
	t.Helper()
	select {
	case got := <-h.Exited():
		if got.Pane != id || got.Err != nil {
			t.Fatalf("exit = %+v, want pane %d ending normally", got, id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pane did not exit")
	}
	if _, _, ok := h.View(id, domain.Live); ok {
		t.Fatal("exited pane should be forgotten")
	}
}

// Keys typed before the shell has started still reach it.
func TestHostStartsInTheDirectoryOfAnotherPane(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	h.Spawn(1, domain.Size{W: 250, H: 10}, dir, 0, domain.Program{})
	h.Spawn(2, domain.Size{W: 250, H: 10}, "", 1, domain.Program{})
	h.Paste(2, "pwd\r")
	waitForText(t, h, 2, dir)
}

// On macOS it once took lsof, which a busy machine did not run in time.
func TestAProgramsDirectoryIsFoundWithoutAnotherProgram(t *testing.T) {
	t.Setenv("PATH", "")
	want, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	want, _ = filepath.EvalSymlinks(want)
	if got, ok := workingDir(os.Getpid()); !ok || got != want {
		t.Errorf("directory = %q, %v; want %q", got, ok, want)
	}
}

func TestHostKillBeforeTheShellStarts(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	h.Kill(1)
	waitExited(t, h, 1)
}

func newTestHost(t *testing.T) *Host {
	// The server gives every pane this TERM, and clear prints nothing without one.
	h := NewHost(Options{Shell: "/bin/sh", Env: []string{"TERM=xterm-256color", "PS1=$ ", "ENV="}})
	t.Cleanup(h.Close)
	return h
}

func TestHostRunsShellAndTypesKeys(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })

	for _, r := range "echo $((6*7))" {
		h.SendKey(1, domain.Key{Code: r, Text: string(r)})
	}
	h.SendKey(1, domain.Key{Code: domain.KeyEnter})
	waitForText(t, h, 1, "42")

	select {
	case <-h.Changed():
	default:
		t.Fatal("expected a change signal after output")
	}
	if got := h.TakeChanged(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("changed panes = %v, want [1]", got)
	}
}

func TestHostTellsEachPaneItsID(t *testing.T) {
	t.Parallel()
	h := NewHost(Options{Shell: "/bin/sh", Env: []string{"PS1=$ ", "ENV="}, PaneEnv: "TEST_PANE"})
	t.Cleanup(h.Close)
	for _, id := range []domain.PaneID{3, 7} {
		h.Spawn(id, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
		t.Cleanup(func() { h.Kill(id) })
		for _, r := range "echo pane=$TEST_PANE." {
			h.SendKey(id, domain.Key{Code: r, Text: string(r)})
		}
		h.SendKey(id, domain.Key{Code: domain.KeyEnter})
	}
	waitForText(t, h, 3, "pane=3.")
	waitForText(t, h, 7, "pane=7.")
}

func TestAPaneHasWhatIsOpenedForItUntilItIsOver(t *testing.T) {
	t.Parallel()
	over := make(chan domain.PaneID, 2)
	h := NewHost(Options{
		Shell: "/bin/sh", Env: []string{"PS1=$ ", "ENV=", "TEST_GATE=old"},
		PaneOpens: func(id domain.PaneID) []string { return []string{fmt.Sprintf("TEST_GATE=of %d", id)} },
		PaneOver:  func(id domain.PaneID) { over <- id },
	})
	t.Cleanup(h.Close)
	h.Spawn(4, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	h.Paste(4, "echo gate $TEST_GATE.\r")
	waitForText(t, h, 4, "gate of 4.")
	h.Spawn(5, domain.Size{W: 40, H: 10}, "", 0, domain.Program{Args: []string{"/no/such/program"}})
	for _, want := range []domain.PaneID{5, 4} {
		if want == 4 {
			h.Kill(4)
		}
		select {
		case got := <-over:
			if got != want {
				t.Errorf("pane %d is over, not %d", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("pane %d is not over", want)
		}
	}
}

func TestHostKeepsLinksProgramsPrint(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })

	// Two cells of one link, one of another that is not safe, one of none.
	cmd := `printf '\033]8;id=a;https://example.com\033\\%s\033]8;;javascript:x\033\\%s\033]8;;\033\\%s\n' a$((1+1)) b c`
	for _, r := range cmd {
		h.SendKey(1, domain.Key{Code: r, Text: string(r)})
	}
	h.SendKey(1, domain.Key{Code: domain.KeyEnter})
	g := waitForText(t, h, 1, "a2bc")

	if want := []domain.Link{{URL: "https://example.com", ID: "a"}}; !slices.Equal(g.Links, want) {
		t.Fatalf("links = %+v, want %+v", g.Links, want)
	}
	for y := range g.Size.H {
		for x := range g.Size.W {
			if g.At(x, y).Content != "a" || g.At(x+1, y).Content != "2" {
				continue
			}
			for i, want := range []int{1, 1, 0, 0} {
				if got := g.At(x+i, y).Link; got != want {
					t.Errorf("cell %d of a2bc has link %d, want %d", i, got, want)
				}
			}
			return
		}
	}
	t.Fatalf("a2bc is not on screen:\n%s", gridText(g))
}

func TestHostResizeReachesTheShell(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })

	h.Resize(1, domain.Size{W: 50, H: 12})
	h.Paste(1, "stty size\r")
	g := waitForText(t, h, 1, "12 50")
	if g.Size != (domain.Size{W: 50, H: 12}) {
		t.Fatalf("grid size = %+v", g.Size)
	}
}

func TestHostSpawnFailure(t *testing.T) {
	t.Parallel()
	h := NewHost(Options{Shell: "/nonexistent/shell"})
	t.Cleanup(h.Close)
	h.Spawn(1, domain.Size{W: 10, H: 10}, "", 0, domain.Program{})
	select {
	case exit := <-h.Exited():
		if exit.Pane != 1 || exit.Err == nil {
			t.Fatalf("exit = %+v, want pane 1 with the reason", exit)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a shell that cannot start should be reported as exited")
	}
}

func TestHostStartsInDirectoryAndReportsIt(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	// Wide enough that the long temporary path does not wrap.
	h.Spawn(1, domain.Size{W: 250, H: 10}, dir, 0, domain.Program{})
	h.Paste(1, "pwd\r")
	waitForText(t, h, 1, dir)

	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	h.Paste(1, "cd sub\r")
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, ok := h.WorkingDir(1)
		if ok && got == sub {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("working dir = %q, %v; want %q", got, ok, sub)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A directory that no longer exists falls back to the default.
	h.Spawn(2, domain.Size{W: 60, H: 10}, filepath.Join(dir, "gone"), 0, domain.Program{})
	h.Paste(2, "echo up-$((40+2))\r")
	waitForText(t, h, 2, "up-42")
}

// Whoever reads a title has to know whether the program that is there now gave it.
func TestATitleThatOutlastsItsProgramIsToldApart(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	// A program of its own, in front, which stays until a key is pressed.
	h.Paste(1, "/bin/sh -c 'printf \"\\033]2;from a program\\007\"; exec sleep 30'\r")
	waitForNotice := func(what string, is func(domain.PaneNotice) bool) {
		t.Helper()
		for deadline := time.After(10 * time.Second); ; {
			select {
			case <-h.Notices():
				if slices.ContainsFunc(h.TakeNotices(), is) {
					return
				}
			case <-deadline:
				t.Fatalf("floe never told of %s", what)
			}
		}
	}
	waitForNotice("the program", func(n domain.PaneNotice) bool { return n.Kind == domain.NoticeTitle && n.Text == "sleep" })
	h.SendKey(1, domain.Key{Code: 'c', Mod: domain.ModCtrl})
	prompt := false
	waitForNotice("the title that is left", func(n domain.PaneNotice) bool {
		prompt = prompt || n.Kind == domain.NoticeAgent && n.AtPrompt
		if n.Kind != domain.NoticeTitle || n.Text != "from a program" {
			return false
		}
		if !n.Left || !prompt {
			t.Errorf("it is told as %+v, and that the shell is back before it: %v", n, prompt)
		}
		return true
	})
	h.Paste(1, "printf '\\033]2;from a program\\007'\r")
	waitForNotice("the same title from the shell", func(n domain.PaneNotice) bool {
		return n.Kind == domain.NoticeTitle && n.Text == "from a program" && !n.Left
	})
}

func TestHostTitleFollowsForegroundProgramAndShellTitle(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	waitTitle := func(want string) {
		t.Helper()
		waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeTitle, Text: want})
	}

	h.Paste(1, "sleep 30\r")
	waitTitle("sleep")
	h.SendKey(1, domain.Key{Code: 'c', Mod: domain.ModCtrl})
	waitTitle("sh")

	// A title set by the shell itself wins over the shell's name.
	h.Paste(1, "printf '\\033]2;my title\\007'\r")
	waitTitle("my title")
}

func TestHostScrollsIntoHistory(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 5}, "", 0, domain.Program{})
	h.Paste(1, "for i in $(seq 1 30); do echo line-$i; done\r")
	waitForText(t, h, 1, "line-30")

	st, _ := h.State(1)
	if st.Scrollback < 25 || st.AltScreen {
		t.Fatalf("state = %+v", st)
	}
	g, _, _ := h.View(1, st.LiveTop()-10)
	text := gridText(g)
	if !strings.Contains(text, "line-20") || strings.Contains(text, "line-30") {
		t.Fatalf("scrolled 10 lines up:\n%s", text)
	}
	if g.CursorVisible {
		t.Fatal("the cursor is hidden while scrolled up")
	}
	// Scrolling past the top stops at the oldest line: the command itself.
	g, _, _ = h.View(1, 0)
	if first := strings.SplitN(gridText(g), "\n", 2)[0]; !strings.Contains(first, "for i in") {
		t.Fatalf("the top row should be the first line printed, got %q", first)
	}
}

// Typing in any window waits for a pane's lock, so a flooding program must not
// keep it for a whole read.
func TestAFloodLetsGoOfThePaneInBetween(t *testing.T) {
	t.Parallel()
	p := newPane(domain.Size{W: 80, H: 24}, "sh", "", domain.Program{}, func(domain.NoticeKind, string) {}, func() {})
	const lines = 50 * scrollbackLines
	flood := []byte(strings.Repeat("y\r\n", lines))
	turns := 0
	for rest := flood; len(rest) > 0; turns++ {
		rest = p.show(rest)
	}
	// It all takes at least tens of milliseconds on any machine.
	if turns < 5 {
		t.Fatalf("%d lines took the lock only %d times", lines, turns)
	}
	if got := p.state().Scrollback; got < scrollbackLines-24 {
		t.Fatalf("only %d lines were kept", got)
	}
}

func TestHostForwardsMouseOnlyWhenAskedFor(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	click := domain.MouseEvent{Action: domain.MousePress, Button: domain.ButtonLeft, X: 4, Y: 2}
	if st, _ := h.State(1); st.Mouse != domain.MouseReportOff {
		t.Fatalf("a shell does not want the mouse, got %v", st.Mouse)
	}

	// A program turns on click reporting with SGR encoding, then echoes
	// what it reads.
	h.Paste(1, "printf '\\033[?1000h\\033[?1006h'; stty raw -echo; cat -v\r")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if st, _ := h.State(1); st.Mouse == domain.MouseReportClicks {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the program's mouse mode was never seen")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // let cat start reading

	h.SendMouse(1, domain.MouseEvent{Action: domain.MouseMove, Button: domain.ButtonLeft, X: 9, Y: 9})
	h.SendMouse(1, click)
	waitForText(t, h, 1, "^[[<0;5;3M")
	if g, _, _ := h.View(1, domain.Live); strings.Contains(gridText(g), ";10;10") {
		t.Fatal("click-only programs must not get motion")
	}
}

// waitNotice waits for all of want, in any order, ignoring other notices and
// which process an agent is, as long as that is known.
func waitNotice(t *testing.T, h *Host, want ...domain.PaneNotice) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var got []domain.PaneNotice
	for {
		select {
		case <-h.Notices():
			for _, n := range h.TakeNotices() {
				got = append(got, n)
				if n.Kind == domain.NoticeAgent && (n.Agent != domain.AgentNone) != (n.Process.PID != 0) {
					t.Errorf("process %d of %+v", n.Process.PID, n)
				}
				n.Process = observed.Process{}
				if i := slices.Index(want, n); i >= 0 {
					want = slices.Delete(want, i, i+1)
				}
			}
			if len(want) == 0 {
				return
			}
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			g, _, _ := h.View(want[0].Pane, domain.Live)
			t.Fatalf("never got notices %+v\ngot %+v\nscreen:\n%s", want, got, gridText(g))
		}
	}
}

func TestHostReportsClipboardCopiesAndBells(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	// "aGVsbG8gbXV4" is base64 for "hello mux".
	h.Paste(1, "printf '\\033]52;c;aGVsbG8gbXV4\\007'\r")
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeClipboard, Text: "hello mux"})

	h.Paste(1, "printf '\\007'\r")
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeBell})
}

func TestClipboardTextRefusesReadsAndJunk(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"52;c;?", "52;c;!!notbase64", "52;c", ""} {
		if text, ok := clipboardText([]byte(in)); ok {
			t.Errorf("%q should be refused, got %q", in, text)
		}
	}
	if text, ok := clipboardText([]byte("52;c;aGk=")); !ok || text != "hi" {
		t.Fatalf("got %q, %v", text, ok)
	}
}

func TestHostKeepsPaletteColorsAsPaletteColors(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })

	h.Paste(1, "printf '\\033[31mR\\033[38;5;200mI\\033[38;2;10;20;30mT\\033[0mD\\n'\r")
	g := waitForText(t, h, 1, "RITD")
	text := gridText(g)
	i := strings.Index(text, "RITD")
	y := strings.Count(text[:i], "\n")
	x := i - (strings.LastIndex(text[:i], "\n") + 1)

	want := []domain.Color{
		domain.BasicColor(1),
		domain.IndexedColor(200),
		domain.RGBColor(10, 20, 30),
		{},
	}
	for n, c := range want {
		if got := g.At(x+n, y).Style.Fg; got != c {
			t.Errorf("cell %d fg = %+v, want %+v", n, got, c)
		}
	}
}

// realTempDir is a t.TempDir named without symlinks, as the system names a
// process's directory.
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeScript returns what runs body as a script of that name. The file is not
// executable, as macOS scans each new executable the first time it runs, which
// takes many seconds when others are waiting for theirs. Run directly or by sh,
// a script's process has the same arguments.
func writeScript(t *testing.T, name, body string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return []string{"/bin/sh", path}
}

// fakeClaude prints a Claude Code permission prompt, then waits.
const fakeClaude = `printf ' Do you want to proceed?\n \342\235\257 1. Yes\n   2. No, and tell Claude what to do differently (esc)\n'
sleep 30`

func TestHostSeesAnAgentAndTheShellComingBack(t *testing.T) {
	t.Parallel()
	// The agent runs in a git repository, on a branch.
	repo := realTempDir(t)
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/fix-login\n")
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 80, H: 10}, repo, 0, domain.Program{})
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})

	h.Paste(1, strings.Join(writeScript(t, "claude", fakeClaude), " ")+"\r")
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentBlocked, Sure: true, Branch: "fix-login", Path: repo})

	h.SendKey(1, domain.Key{Code: 'c', Mod: domain.ModCtrl})
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
}

// TestHelperProcess is a program other tests run. Unlike /bin/sleep it is
// not a system binary, so macOS lets others read its environment.
func TestHelperProcess(t *testing.T) {
	t.Parallel()
	if os.Getenv("FLOE_TEST_HELPER") == "sleep" {
		time.Sleep(30 * time.Second)
	}
}

func TestHostTakesAnAgentsNameFromItsEnvironment(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	dir := realTempDir(t)
	h.Spawn(1, domain.Size{W: 80, H: 10}, dir, 0, domain.Program{})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h.Paste(1, "FLOE_AGENT=mystery FLOE_TEST_HELPER=sleep "+exe+" -test.run=TestHelperProcess\r")
	waitNotice(t, h,
		domain.PaneNotice{Pane: 1, Kind: domain.NoticeTitle, Text: "mystery"},
		domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "mystery", Agent: domain.AgentQuiet, Dir: filepath.Base(dir), Path: dir},
	)
}

func TestHostSeesAnAgentRunAsAProgram(t *testing.T) {
	// A server started outside a terminal may have no locale, and the path
	// must still come out exactly as it is.
	t.Setenv("LC_ALL", "C")
	h := newTestHost(t)
	dir := filepath.Join(realTempDir(t), "café  notes")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	h.Spawn(1, domain.Size{W: 80, H: 10}, dir, 0, domain.Program{Args: writeScript(t, "claude", fakeClaude)})
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentBlocked, Sure: true, Dir: "café  notes", Path: dir})
	h.Kill(1)
	waitExited(t, h, 1)
}

func TestHostRunsAProgramInsteadOfTheShell(t *testing.T) {
	t.Parallel()
	h := NewHost(Options{Shell: "/bin/sh", Env: []string{"FLOE_TEST=yes"}, PaneEnv: "TEST_PANE"})
	t.Cleanup(h.Close)
	// A link has a name of its own, but is no new executable to scan.
	tool := filepath.Join(t.TempDir(), "tool")
	if err := os.Symlink("/bin/sh", tool); err != nil {
		t.Fatal(err)
	}
	const script = `echo "pane=$TEST_PANE test=$FLOE_TEST only=$ONLY arg=$1 home=${HOME:-none}"; read line`
	h.Spawn(4, domain.Size{W: 80, H: 10}, "", 0, domain.Program{Args: []string{tool, "-c", script, tool, "one"}, Env: []string{"ONLY=1"}})
	// The program's environment is its own plus floe's variables, not
	// the server's.
	waitForText(t, h, 4, "pane=4 test=yes only=1 arg=one home=none")
	p, ok := h.pane(4)
	if !ok {
		t.Fatal("the pane has gone")
	}
	if title, _, _ := newPaneLook(p, func() {}).look(p); title != "tool" {
		t.Fatalf("title = %q, want the program's name", title)
	}
	h.Paste(4, "bye\r")
	waitExited(t, h, 4)
}

func waitForNotice(t *testing.T, h *Host, what string, is func(domain.PaneNotice) bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-h.Notices():
			if slices.ContainsFunc(h.TakeNotices(), is) {
				return
			}
		case <-deadline:
			t.Fatalf("no notice of %s", what)
		}
	}
}

// Finding a process's directory runs a program on macOS, and the watcher looks
// at every pane.
func TestASlowDirectoryDoesNotHoldUpTheWatcher(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	started, real := realTempDir(t), realTempDir(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, started, 0, domain.Program{Args: writeScript(t, "claude", "sleep 30")})
	t.Cleanup(func() { h.Kill(1) })
	waitForNotice(t, h, "the agent", func(n domain.PaneNotice) bool { return n.Kind == domain.NoticeAgent && n.Text == "claude" })
	p, ok := h.pane(1)
	if !ok {
		t.Fatal("the pane has gone")
	}

	woken := make(chan struct{}, 1)
	l := newPaneLook(p, func() { woken <- struct{}{} })
	answer := make(chan string)
	l.findDir = func(int) (string, bool) { return <-answer, true }
	looked := make(chan sighting)
	look := func() sighting {
		go func() {
			_, s, _ := l.look(p)
			looked <- s
		}()
		select {
		case s := <-looked:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("the look waits for the directory")
			return sighting{}
		}
	}
	if s := look(); s.path != started {
		t.Fatalf("meanwhile the agent is in %q, want where its pane started, %q", s.path, started)
	}
	answer <- real
	select {
	case <-woken:
	case <-time.After(5 * time.Second):
		t.Fatal("nothing has the watcher look again")
	}
	if s := look(); s.path != real {
		t.Fatalf("the agent is in %q, want %q", s.path, real)
	}
}

func TestHostTellsThatAProgramRuns(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	timeout := time.After(5 * time.Second)
	for {
		select {
		case <-h.Notices():
			for _, n := range h.TakeNotices() {
				if n.Pane == 1 && n.Kind == domain.NoticeStarted {
					return
				}
			}
		case <-timeout:
			t.Fatal("never told that the shell runs")
		}
	}
}
