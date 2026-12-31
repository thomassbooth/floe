package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests drive floe from outside, as a script in another terminal would.

func TestNewWindowWithoutFocusLeavesTheUserTyping(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	if out := tm.mustFloe("new-window", "--no-focus", "--name", "helper"); out != "1:2\n" {
		t.Fatalf("new-window printed %q, want 1:2", out)
	}
	// Its number shows, but it opened behind window 1, which keeps focus.
	tm.waitStatus(" 1  2 ")
	tm.typeLine("echo still-typing-here")
	tm.waitFor("still-typing-here")
	if s := tm.screen(); strings.Contains(s, "╭─ 2 helper") || !strings.HasPrefix(s, "╭─ ") {
		t.Fatalf("window 1 should stay in front:\n%s", s)
	}

	// Without --no-focus a window opens on top, with focus, as ctrl+b c
	// opens one.
	if out := tm.mustFloe("new-window"); out != "1:3\n" {
		t.Fatalf("new-window printed %q, want 1:3", out)
	}
	tm.waitFor(" 3 ")
	tm.waitPrompts(2)
	tm.typeLine("echo in-three")
	tm.waitFor("in-three")
	for _, l := range tm.lines() {
		if c := column(l, "in-three"); c >= 0 && c < 25 {
			t.Fatalf("typing should go to the centered window 3: %q", l)
		}
	}

	// Asked to, a script brings a window to the front.
	tm.mustFloe("focus-window", "-t", "helper")
	tm.waitFor(" 2 helper")
}

func TestSplitRunsACommandInADirectoryAndDescribesTheWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	out := tm.mustFloe("split-right", "-t", "1:1", "--json", "-c", dir, "--name", "where", "/bin/sh", "-c", "pwd; exec sleep 60")
	var win struct {
		Target, Session, Name string
		Window, Pane          int
	}
	if err := json.Unmarshal([]byte(out), &win); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if win.Target != "1:2" || win.Session != "1" || win.Window != 2 || win.Name != "where" {
		t.Fatalf("split-right --json: %+v", win)
	}
	tm.waitFor("┬─ 2 where ")
	tm.waitFor(filepath.Base(dir))

	// Splitting a window named by its name.
	if out := tm.mustFloe("split-down", "-t", "where", "--no-focus"); out != "1:3\n" {
		t.Fatalf("split-down printed %q", out)
	}
	tm.waitUntil("window 3 below window 2", func(string) bool {
		for _, l := range tm.lines() {
			if column(l, "├─ 3 sh ") == 50 {
				return true
			}
		}
		return false
	})
}

func TestRunWaitOutputAndRead(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	target := strings.TrimSpace(tm.mustFloe("new-window", "--no-focus", "--name", "work"))

	tm.mustFloe("run", "-t", target, "echo hi-$((40+2))")
	if out := tm.mustFloe("wait-output", "-t", target, "--match", "hi-42", "--timeout", patienceFlag); out != "hi-42\n" {
		t.Fatalf("wait-output printed %q", out)
	}
	if out := tm.mustFloe("read", "-t", target); !strings.Contains(out, "echo hi-$((40+2))\nhi-42\n") {
		t.Fatalf("read:\n%s", out)
	}
	if out := tm.mustFloe("wait-output", "-t", "work", "--regex", "^hi-[0-9]+$"); out != "hi-42\n" {
		t.Fatalf("wait-output --regex printed %q", out)
	}

	// A prompt is waited for as it is, with the space at its end.
	tm.mustFloe("run", "-t", target, `printf 'Pass%s: ' word; read answer`)
	if out := tm.mustFloe("wait-output", "-t", target, "--match", "Password: ", "--timeout", patienceFlag); out != "Password:\n" {
		t.Fatalf("wait-output for a prompt printed %q", out)
	}
	tm.mustFloe("send-keys", "-t", target, "enter")

	// While a program runs, run refuses and types nothing. The program
	// prints once it is in front, so the refusal cannot race it starting.
	tm.mustFloe("run", "-t", target, "sh -c 'echo st$((1))art; exec sleep 30'")
	tm.mustFloe("wait-output", "-t", target, "--match", "st1art", "--timeout", patienceFlag)
	tm.expectExit(1, "not at its prompt", "run", "-t", target, "echo never")
	tm.expectExit(124, `timed out waiting for 1:2 to show "never"`, "wait-output", "-t", target, "--match", "never", "--timeout", "300ms")

	// A wait that is under way sees what comes next.
	done := make(chan ran, 1)
	go func() {
		done <- tm.floe("", "wait-output", "-t", target, "--match", "after-sleep", "--timeout", patienceFlag)
	}()
	tm.mustFloe("send-keys", "-t", target, "ctrl+c")
	// The shell draws its prompt once it is back in front.
	if r := tm.floe("", "wait-output", "-t", target, "--regex", "[$]$", "--timeout", patienceFlag); r.code != 0 {
		t.Fatalf("%+v\n%s", r, tm.mustFloe("read", "-t", target))
	}
	tm.mustFloe("run", "-t", target, "echo after-$((1))sleep | tr -d 1")
	select {
	case r := <-done:
		if r.code != 0 || r.stdout != "after-sleep\n" {
			t.Fatalf("wait-output: %+v\n%s", r, tm.mustFloe("read", "-t", target))
		}
	case <-time.After(patience):
		t.Fatal("wait-output did not return")
	}

	// A window that closes ends a wait for it. Its shell exits a moment
	// after being told to, so that the wait has started by then.
	tm.mustFloe("run", "-t", target, "sleep 2; exit")
	go func() {
		done <- tm.floe("", "wait-output", "-t", target, "--match", "never", "--timeout", patienceFlag)
	}()
	select {
	case r := <-done:
		if r.code != 3 || !strings.Contains(r.stderr, "closed") {
			t.Fatalf("wait-output for a closing window: %+v", r)
		}
	case <-time.After(patience):
		t.Fatal("wait-output did not return")
	}
	tm.waitUntil("window 2 to close", func(s string) bool { return !strings.Contains(s, " 2 work ") })
}

func TestSendKeysTypesKeysAndText(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.mustFloe("send-keys", "-t", "1:1", "echo typed", "space", "words", "enter")
	tm.waitFor("│typed words")
	tm.mustFloe("send-keys", "-t", "1:1", "-l", "echo enter", "enter")
	tm.mustFloe("send-keys", "-t", "1:1", "Enter")
	tm.waitFor("│enterenter")
	// The names of tmux are keys too.
	tm.mustFloe("send-keys", "-t", "1:1", "cat -v", "enter", "keys:", "BTab", "PgDn", "DC", "C-S-Left", "C-M-x", "enter")
	tm.waitFor("│keys:^[[Z^[[6~^[[3~^[[1;6D^[^X")
	tm.mustFloe("send-keys", "-t", "1:1", "C-c")

	// A bad key is caught before anything is typed.
	tm.expectExit(2, `"ctrl+nope" is not a key`, "send-keys", "-t", "1:1", "echo oops", "enter", "ctrl+nope")
	tm.mustFloe("send-keys", "-t", "1:1", "echo after-$((2+2))", "enter")
	tm.waitFor("after-4")
	if strings.Contains(tm.screen(), "oops") {
		t.Fatalf("nothing should be typed when a key is bad:\n%s", tm.screen())
	}
	// Outside floe the window must be named.
	tm.expectExit(1, "not inside floe", "send-keys", "x")
}

func TestRenameAndKillWindowsFromTheCommandLine(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	tm.mustFloe("rename-window", "-t", "1:1", "build", "logs")
	tm.waitFor(" 1 build logs ")
	tm.mustFloe("kill-window", "-t", "build logs")
	tm.waitUntil("window 1 to close", func(s string) bool { return !strings.Contains(s, "build logs") })
	tm.mustFloe("close", "-t", "2")
	tm.waitExit()
}

// A script that lost the variable holding a target passes an empty one, which
// must not close or type into the window the script itself is in.
func TestAnEmptyTargetIsNotTheWindowTheCommandRunsIn(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	for _, args := range [][]string{
		{"send-keys", "-t", "", "echo oops", "enter"},
		{"run", "-t", "", "echo oops"},
		{"read", "-t", ""},
		{"wait-output", "-t=", "--match", "x", "--timeout", "5s"},
		{"rename-window", "-t", "", "oops"},
		{"split-right", "-t", ""},
		{"new-window", "-t", ""},
		{"agent", "read", ""},
		{"agent", "wait", "", "--timeout", "5s"},
		{"agent", "prompt", "", "oops"},
		{"task", "give", "", "oops", "--name", "oops"},
		{"kill-session", "-t", ""},
		{"kill-session", ""},
		{"kill-window", "-t", ""},
	} {
		r := tm.floeIn(1, args...)
		if r.code != 2 || !strings.Contains(r.stderr, "is empty") {
			t.Errorf("floe %q: exit %d, %q; want exit 2 saying the target is empty", args, r.code, r.stderr)
		}
	}
	tm.typeLine("echo still-$((1+1))")
	tm.waitFor("still-2")
	if s := tm.screen(); strings.Contains(s, "oops") {
		t.Fatalf("nothing should reach the window:\n%s", s)
	}
	// Left out, the target is still the window the command runs in.
	if r := tm.floeIn(1, "agent", "read"); r.code != 0 || !strings.Contains(r.stdout, "still-2") {
		t.Fatalf("agent read without a target: exit %d, %q, %q", r.code, r.stdout, r.stderr)
	}
}

func TestCommandsActOnTheWindowTheyRunIn(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	// It prints the new window's target and leaves focus where it is.
	tm.typeLine(binary + " split-right --no-focus; " + binary + " rename-window mine")
	tm.waitFor("1:2")
	tm.waitFor(" 1 mine ")
	tm.waitFor(" 2 sh ")
	tm.typeLine("echo left-$((3))")
	tm.waitFor("│left-3")
	for _, l := range tm.lines() {
		if c := column(l, "│left-3"); c > 49 {
			t.Fatalf("window 1 should keep focus: %q", l)
		}
	}
}

func TestSessionsFromTheCommandLine(t *testing.T) {
	t.Parallel()
	runtime := runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, runtime: runtime})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	dir := namedDir(t, "work-dir")

	if out := tm.mustFloe("ls"); out != "NAME  WINDOWS  CLIENTS\n1     1        1\n" {
		t.Fatalf("ls:\n%s", out)
	}
	if out := tm.mustFloe("new", "-d", "-s", "work", "-c", dir); out != "work\n" {
		t.Fatalf("new -d printed %q", out)
	}
	// It runs with no one attached, and scripts can use it straight away.
	// The whole path could wrap, and wait-output reads a line at a time.
	tm.mustFloe("run", "-t", "work:1", "echo in-${PWD##*/}")
	if out := tm.mustFloe("wait-output", "-t", "work:1", "--match", "in-work-dir", "--timeout", patienceFlag); !strings.HasSuffix(out, "in-work-dir\n") {
		t.Fatalf("its first window should start in %s: %q", dir, out)
	}
	if out := tm.mustFloe("new-window", "-t", "work"); out != "work:2\n" {
		t.Fatalf("new-window -t work printed %q", out)
	}
	var sessions []struct {
		Name             string
		Windows, Clients int
	}
	if err := json.Unmarshal([]byte(tm.mustFloe("ls", "--json")), &sessions); err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[1].Name != "work" || sessions[1].Windows != 2 || sessions[1].Clients != 0 {
		t.Fatalf("ls --json: %+v", sessions)
	}
	if tm.badge() != "1" {
		t.Fatalf("the terminal should still show session 1, not %q", tm.badge())
	}
	tm.expectExit(1, "session already exists", "new", "-d", "-s", "work")

	// Another terminal attaches to it by name.
	other := launchWith(t, options{w: 100, h: 30, runtime: runtime, args: []string{"attach", "work"}})
	other.waitBadge("work")
	other.waitFor("work-dir")

	tm.mustFloe("rename-session", "-t", "work", "play")
	other.waitBadge("play")
	tm.mustFloe("kill-session", "play")
	other.waitBadge("1")
	if out := tm.mustFloe("ls"); out != "NAME  WINDOWS  CLIENTS\n1     1        2\n" {
		t.Fatalf("ls after kill-session:\n%s", out)
	}
	tm.expectExit(1, `no session called "play"`, "kill-session", "-t", "play")
}

func TestAttachAndNewSayWhatIsWrongBeforeTakingTheTerminal(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	r := tm.floe("", "attach", "nope")
	if r.code != 1 || !strings.Contains(r.stderr, `session "nope": unknown session`) {
		t.Fatalf("attach nope: %+v", r)
	}
	// Inside floe there is a session on screen already.
	tm.typeLine(binary + " attach 1; echo code=$?")
	tm.waitFor("code=1")
	tm.waitFor("already inside floe")
	tm.typeLine(binary + " new -d -s inner; echo code=$?")
	tm.waitFor("inner")
	tm.waitFor("code=0")
}

func TestNewMakesASessionAndShowsIt(t *testing.T) {
	t.Parallel()
	dir := namedDir(t, "fresh-dir")
	tm := launchWith(t, options{w: 100, h: 30, args: []string{"new", "-s", "fresh", "-c", dir}})
	tm.waitBadge("fresh")
	tm.waitPrompts(1)
	tm.typeLine("basename \"$PWD\"") // the whole path can wrap in the middle of the name
	tm.waitFor("fresh-dir")
}

// namedDir makes a directory with a short name to look for on screen,
// where a long temporary path might be cut off.
func namedDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCommandsRefuseADirectoryThatIsNotThere(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	gone := filepath.Join(t.TempDir(), "gone")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	tm.expectExit(1, gone+": no such directory", "new-window", "-c", gone)
	tm.expectExit(1, gone+": no such directory", "split-right", "-c", gone)
	tm.expectExit(1, gone+": no such directory", "new", "-s", "other", "-c", gone)
	tm.expectExit(1, gone+": no such directory", "agent", "start", "--dir", gone, "--", "sleep", "60")
	tm.expectExit(1, file+": not a directory", "new-window", "-c", file)
	if out := tm.mustFloe("new-window"); strings.TrimSpace(out) != "1:2" {
		t.Fatalf("a refused command opened a window: the next one is %s", out)
	}
}

func TestCommandsExplainMistakes(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.expectExit(2, `unknown command "frobnicate"`, "frobnicate")
	tm.expectExit(2, "only works from the keyboard", "theme")
	tm.expectExit(2, "flag provided but not defined: -x", "new-window", "-x")
	tm.expectExit(2, "rename-window takes the NAME", "rename-window")
	tm.expectExit(2, "give either --match TEXT or --regex RE", "wait-output", "-t", "1:1")
	tm.expectExit(2, "--regex", "wait-output", "-t", "1:1", "--regex", "(")
	tm.expectExit(1, `"1:9": no such window`, "read", "-t", "1:9")
	tm.expectExit(1, "no such window", "kill-window", "-t", "nope:1")
	tm.expectExit(1, "no session or window", "new-window", "-t", "nope")

	help := tm.mustFloe("help")
	for _, want := range []string{"new-window", "split-right", "send-keys", "wait-output", "kill-session", "tidy", "Exit codes:"} {
		if !strings.Contains(help, want) {
			t.Errorf("floe help should list %s:\n%s", want, help)
		}
	}
	if out := tm.mustFloe("send-keys", "--help"); !strings.HasPrefix(out, "usage: floe send-keys [-t TARGET] [-l] KEYS...") {
		t.Errorf("send-keys --help:\n%s", out)
	}
	if out := tm.mustFloe("help", "run"); !strings.HasPrefix(out, "usage: floe run ") {
		t.Errorf("help run:\n%s", out)
	}
}

func TestCommandsWithoutAServerSaySoAndStartNone(t *testing.T) {
	t.Parallel()
	runtime := runtimeDir(t)
	// No FLOE variables, which would point at the floe these tests may run in.
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"),
		"FLOE_RUNTIME_DIR=" + runtime, "XDG_STATE_HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir()}
	tm := &term{t: t, env: env}
	for _, args := range [][]string{{"ls"}, {"new-window"}, {"run", "-t", "1:1", "ls"}, {"kill-session"}} {
		tm.expectExit(1, "no floe server is running", args...)
	}
	tm.expectExit(1, "no floe server is running", "kill-server")
}

// floe run must wait for a slow shell to draw its prompt before typing.
func TestRunWaitsForANewShellToBeReady(t *testing.T) {
	t.Parallel()
	slow := filepath.Join(t.TempDir(), "slow-profile.sh")
	if err := os.WriteFile(slow, []byte("sleep 1\nPS1='$ '\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// dash, Linux's sh, has no line editor to redraw what was typed early,
	// so typing too soon shows.
	tm := launchWith(t, options{w: 100, h: 30, shell: "/bin/dash", env: []string{"ENV=" + slow}})
	tm.waitFor(" 1 dash ")
	tm.waitPrompts(1)
	target := strings.TrimSpace(tm.mustFloe("new-window", "--no-focus"))

	tm.mustFloe("run", "-t", target, "echo hi-$((40+2))")
	if out := tm.mustFloe("wait-output", "-t", target, "--match", "hi-42", "--timeout", patienceFlag); out != "hi-42\n" {
		t.Fatalf("wait-output printed %q:\n%s", out, tm.mustFloe("read", "-t", target))
	}
	if out := tm.mustFloe("read", "-t", target); !strings.Contains(out, "$ echo hi-$((40+2))\nhi-42\n") {
		t.Fatalf("read:\n%s", out)
	}
}

// A shell that is still starting has yet to read the line of the first run, so
// that of the second would be typed into the command which the first starts.
func TestRunTypesNothingIntoTheCommandOfTheRunBefore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	goOn, answer := filepath.Join(dir, "go"), filepath.Join(dir, "answer")
	slow := filepath.Join(dir, "slow-profile.sh")
	// The shell waits by itself. One that runs a program meanwhile, such as sleep, is
	// refused for that on Linux.
	if err := syscall.Mkfifo(goOn, 0o600); err != nil {
		t.Fatal(err)
	}
	fifo, err := os.OpenFile(goOn, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer fifo.Close()
	profile := "echo starting; [ -z \"$SLOW\" ] || read -r _ < " + goOn + "\nPS1='$ '\n"
	if err := os.WriteFile(slow, []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	tm := launchWith(t, options{w: 100, h: 30, env: []string{"ENV=" + slow, "SLOW=1"}})
	tm.waitFor(" 1 sh ")
	target := strings.TrimSpace(tm.mustFloe("new-window", "--no-focus"))

	tm.mustFloe("run", "-t", target, "sh -c 'echo as$((1))ks; read answer; echo \"$answer\" > "+answer+"'")
	second := make(chan ran, 1)
	go func() { second <- tm.floe("", "run", "-t", target, "echo second") }()
	// Typed too soon, it is so well within this time.
	var r ran
	select {
	case r = <-second:
		t.Errorf("run did not wait for the shell to read the line before: %+v", r)
	case <-time.After(time.Second):
	}
	// A line for each of the two shells.
	if _, err := fifo.WriteString("go\ngo\n"); err != nil {
		t.Fatal(err)
	}
	if !t.Failed() {
		r = <-second
	}
	// Which of the reasons it gives depends on how soon the shell gets to the line.
	if r.code != 1 || !strings.Contains(r.stderr, "not at its prompt") {
		t.Errorf("the second run: %+v", r)
	}
	tm.mustFloe("wait-output", "-t", target, "--match", "as1ks", "--timeout", patienceFlag)
	tm.mustFloe("send-keys", "-t", target, "mine", "enter")
	deadline := time.Now().Add(patience)
	for {
		got, _ := os.ReadFile(answer)
		if string(got) == "mine\n" {
			return
		}
		if len(got) > 0 || time.Now().After(deadline) {
			t.Fatalf("the first command read %q, want what was typed for it", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
