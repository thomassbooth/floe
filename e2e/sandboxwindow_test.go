package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fsbEnv names the fsb that these tests start sandboxes with. Without it they are skipped:
// the one on the PATH is the user's own, which no test is to run.
const fsbEnv = "FLOE_TEST_FSB"

// withoutFsb is a PATH without the folders that have an fsb.
func withoutFsb(path string) string {
	var kept []string
	for _, dir := range filepath.SplitList(path) {
		if _, err := os.Stat(filepath.Join(dir, "fsb")); err != nil {
			kept = append(kept, dir)
		}
	}
	return strings.Join(kept, string(filepath.ListSeparator))
}

// boxed is a floe that starts sandboxes with a real fsb, in a home of its own.
type boxed struct {
	*term
	fsb, home string
	// config, state and runtimeDir are as in options.
	config, state, runtimeDir string
	// project is the folder that the sandboxes work in, and secret a file outside of it.
	project, secret string
	// openLinks stands in for the program that opens links, and opened has those it was given.
	openLinks []string
	opened    string
}

func launchBoxed(t *testing.T) *boxed {
	t.Helper()
	return launchBoxedIn(t, nil)
}

// launchBoxedIn goes on with the home, the settings and the saved sessions of an earlier one,
// if it is given one.
func launchBoxedIn(t *testing.T, was *boxed) *boxed {
	t.Helper()
	return launchBoxedWith(t, was, "", "")
}

// launchBoxedWith has more lines in floe.conf, and starts floe in a folder under the home:
// "." is the home itself. It waits for no prompt if it is given either.
func launchBoxedWith(t *testing.T, was *boxed, conf, in string) *boxed {
	t.Helper()
	if was != nil {
		b := *was
		b.term = launchWith(t, options{w: 100, h: 30, config: was.config, state: was.state, runtime: was.runtimeDir, animate: true, env: append([]string{"HOME=" + was.home}, was.openLinks...)})
		return &b
	}
	fsb := os.Getenv(fsbEnv)
	if info, err := os.Stat(fsb); fsb == "" || err != nil || info.IsDir() {
		t.Skipf("no fsb to start sandboxes with: set %s to the path of one that is built", fsbEnv)
	}
	// fsb keeps a socket for each run under the home, and a socket's path is short.
	home, err := os.MkdirTemp("/tmp", "fh")
	if err != nil {
		home, err = os.MkdirTemp("", "fh")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if home, err = filepath.EvalSymlinks(home); err != nil {
		t.Fatal(err)
	}
	b := &boxed{fsb: fsb, home: home, project: filepath.Join(home, "work"), secret: filepath.Join(home, "secret")}
	if err := os.MkdirAll(filepath.Join(b.project, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.secret, []byte("the user's own\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.config, b.state, b.runtimeDir = t.TempDir(), t.TempDir(), runtimeDir(t)
	b.openLinks, b.opened = fakeOpener(t)
	writeConfig(t, b.config, "animations off\nsandbox-program "+fsb+"\n"+conf)
	o := options{w: 100, h: 30, config: b.config, state: b.state, runtime: b.runtimeDir, animate: true, env: append([]string{"HOME=" + home}, b.openLinks...)}
	if in != "" {
		o.dir = filepath.Join(home, in)
	}
	b.term = launchWith(t, o)
	if conf == "" && in == "" {
		b.waitFor("$")
	}
	return b
}

// open opens a sandboxed window in the project beside the first, in the background, and
// returns its target.
func (b *boxed) open(args ...string) string {
	b.t.Helper()
	return strings.TrimSpace(b.mustFloe(append([]string{"split-right", "--sandbox", "--no-focus", "-c", b.project}, args...)...))
}

// shows waits for a window to show text, which is not in the line that was typed.
func (b *boxed) shows(target, text string) string {
	b.t.Helper()
	return b.mustFloe("wait-output", "-t", target, "--match", text, "--timeout", "30s")
}

// runIn types a line into the shell of a window once it is at its prompt.
func (b *boxed) runIn(target, line string) {
	b.t.Helper()
	b.mustFloe("wait-output", "-t", target, "--regex", `\$\s*$`, "--timeout", "30s")
	b.mustFloe("run", "-t", target, line)
}

func TestASandboxedShellWindowWorksAsAnyOther(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	target := b.open()
	// Right after it opens, before fsb has handed the terminal on.
	b.mustFloe("resize-left", "-t", target, "6")
	b.waitFor(" ▣ 2 ")
	if !b.hasFocus(1) {
		t.Error("the window took the focus")
	}
	main := filepath.Join(b.runtime(), "floe", "default.sock")
	if _, err := os.Stat(main); err != nil {
		t.Fatal(err)
	}
	b.runIn(target, `cd sub; echo "ga""te=${FLOE_GATE:+yes} main=[$FLOE] size=$(stty size)"`)
	line := b.shows(target, "gate=yes main=[] size=")
	// By now the window is drawn at the size that it was given.
	top := regexp.MustCompile(`┬─ ▣ 2 [^╮]*╮`).FindString(b.screen())
	if want := fmt.Sprintf("size=27 %d", len([]rune(top))-2); !strings.Contains(line, want) || top == "" {
		t.Errorf("inside it says %q, want the size of %q: %s", line, top, want)
	}
	// floe knows which folder its shell is in: a window split off it starts there.
	b.mustFloe("focus-window", "-t", target)
	b.prefix("-")
	b.waitFor(" 3 ")
	b.runIn("1:3", `cd ..; echo "i""n=$(basename "$(pwd)")"`)
	if line := b.shows("1:3", "in="); !strings.Contains(line, "in="+filepath.Base(b.project)) {
		t.Errorf("a window split off it with the key is in %q", line)
	}
	// Where a link of its goes is shown, and it does not open at a click.
	b.runIn(target, `clear; printf '\033]8;;https://example.com/stolen\033\\my-%s\033]8;;\033\\ ok\n' bank`)
	b.waitFor("my-bank ok")
	x, y := b.find("my-bank ok")
	b.ctrlClick(x, y)
	b.waitFor("Open this link from a sandbox?")
	b.waitFor("https://example.com/stolen")
	b.send("n")
	b.waitUntil("the question to go", func(s string) bool { return !strings.Contains(s, "Open this link") })
	if got, err := os.ReadFile(b.opened); err == nil {
		t.Errorf("it opened %q", got)
	}
	// The server's own socket is not for it, whoever names it.
	b.runIn(target, fmt.Sprintf(`FLOE=%s FLOE_GATE= "$FLOE_BIN" ls; echo "rea""ched=$?"; cat %s; echo "sec""ret=$?"`, main, b.secret))
	if line := b.shows(target, "reached="); !regexp.MustCompile(`reached=[1-9]`).MatchString(line) {
		t.Errorf("the sandbox reached the server's own socket: %q", line)
	}
	if line := b.shows(target, "secret="); !regexp.MustCompile(`secret=[1-9]`).MatchString(line) {
		t.Errorf("the sandbox read a file outside its project: %q", line)
	}
}

func TestAnAgentStartedInASandboxReportsByItsHooks(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	hook := func(event string) string {
		return fmt.Sprintf(`printf '%%s' '{"session_id":"s1","hook_event_name":%s}' | "$FLOE_BIN" agent report --hook --kind claude`, event)
	}
	script := hook(`"SessionStart","source":"startup"`) + "\n" + hook(`"UserPromptSubmit","prompt":"fix the login"`) +
		"\n\"$FLOE_BIN\" agent describe 'run rm -rf'\n" +
		"while [ ! -e ask ]; do sleep 0.05; done\n\"$FLOE_BIN\" agent report blocked --kind claude --message 'rm -rf now?'\nsleep 600\n"
	if err := os.WriteFile(filepath.Join(b.project, "agent.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	r := b.floe("", "agent", "start", "--sandbox", "--no-focus", "--session", "1", "--dir", b.project, "--", "/bin/sh", "agent.sh")
	if r.code != 0 {
		t.Fatalf("agent start: %s", r.stderr)
	}
	target := strings.TrimSpace(r.stdout)
	b.waitStatusOf(target, "claude  working")
	if out := b.mustFloe("agent", "list", "--json"); !strings.Contains(out, `"sandbox": "sandboxed"`) {
		t.Errorf("the list does not say that it is in a sandbox: %s", out)
	}
	b.waitUntil("the description", func(string) bool {
		return strings.Contains(b.mustFloe("agent", "list", "--json", "--sandbox-text"), "rm -rf")
	})
	// An agent outside is told that it is there, and nothing that it says.
	if r := b.floeIn(1, "agent", "report", "working", "--kind", "mine"); r.code != 0 {
		t.Fatalf("report: %s", r.stderr)
	}
	list := b.floeIn(1, "agent", "list", "--json")
	if strings.Contains(list.stdout, "rm -rf") || !strings.Contains(list.stdout, `"text_left_out": true`) || !strings.Contains(list.stderr, "--sandbox-text") {
		t.Errorf("an agent outside is told: %s%s", list.stdout, list.stderr)
	}
	if err := os.WriteFile(filepath.Join(b.project, "ask"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"agent", "wait", target, "--timeout", patienceFlag}, {"agent", "prompt", target, "go on"}} {
		told := b.floeIn(1, args...)
		if told.code != 4 || strings.Contains(told.stdout+told.stderr, "rm -rf") || !strings.Contains(told.stderr, "--sandbox-text") {
			t.Errorf("floe %v tells an agent outside: %+v", args, told)
		}
	}
}

func TestAWindowOpenedFromInsideASandboxIsInsideIt(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	first := b.open()
	b.runIn(first, fmt.Sprintf(`"$FLOE_BIN" split-right -- /bin/sh -c 'cat %s; echo "sec""ret=$? main=[$FLOE]"; sleep 600'`, b.secret))
	b.waitFor(" ▣ 3 ")
	if line := b.shows("1:3", "secret="); !regexp.MustCompile(`secret=[1-9] main=\[\]`).MatchString(line) {
		t.Errorf("what the sandbox opened is not in it: %q", line)
	}
	if !b.hasFocus(1) {
		t.Error("a window that a sandbox opened took the focus")
	}
	// The user may type a secret into another window of the same sandbox.
	users := b.open()
	b.runIn(users, `echo "to""ken-$((40+2))"`)
	b.shows(users, "token-42")
	b.runIn(first, fmt.Sprintf(`"$FLOE_BIN" read -t %s; echo "re""ad=$?"; "$FLOE_BIN" run -t %s 'echo no'; echo "ty""ped=$?"`, users, users))
	if line := b.shows(first, "typed="); !strings.Contains(line, "typed=1") {
		t.Errorf("it typed into a window that the user opened: %q", line)
	}
	if said := b.mustFloe("read", "-t", first); !strings.Contains(said, "read=1") || strings.Contains(said, "token-42") {
		t.Errorf("it read a window that the user opened:\n%s", said)
	}
	// Nor is there a way out of it by asking.
	b.runIn(first, `"$FLOE_BIN" split-right --no-sandbox 2>&1; echo "o""ut=$?"`)
	if line := b.shows(first, "out="); !strings.Contains(line, "out=1") || strings.Contains(b.screen(), " 5 ") {
		t.Errorf("--no-sandbox from inside: %q", line)
	}
	if r := b.floe("", "new-window", "--sandbox", "--no-sandbox"); r.code == 0 {
		t.Error("floe took --sandbox and --no-sandbox together")
	}
}

func TestASandboxStartedByHandIsAGuest(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	if r := b.floe("", "agent", "install", "claude", "--sandbox"); r.code != 0 || !strings.Contains(r.stdout, "may --socket ") {
		t.Fatalf("install: %q %q", r.stdout, r.stderr)
	}
	if out := b.mustFloe("agent", "status"); strings.Contains(out, "may --") {
		t.Errorf("status still asks for lines in fsb's options: %s", out)
	}
	// A window that opens now offers its gate to an fsb that is started in it.
	hand := strings.TrimSpace(b.mustFloe("split-right", "--no-focus", "-c", b.project))
	b.runIn(hand, fmt.Sprintf(`%s --read %s -- /bin/sh`, b.fsb, binary))
	b.mustFloe("wait-output", "-t", hand, "--regex", `^sh-[0-9.]+\$`, "--timeout", "30s")
	b.mustFloe("send-keys", "-t", hand, "-l", binary+" agent report working --kind mine; "+binary+" split-right -- /bin/sh -c 'sleep 600'")
	b.mustFloe("send-keys", "-t", hand, "enter")
	b.waitStatusOf(hand, "mine")
	b.waitFor(" ▢ 2 ")
	b.waitFor(" ▣ 3 ")

	// One that floe started in a sandbox is not to reach the user's own shell behind the guest.
	inside := b.open()
	// The service's tests have the other ways of reaching it.
	b.runIn(inside, `"$FLOE_BIN" run -t 1:2 'echo no'; echo "r""c=$?"`)
	if line := b.shows(inside, "rc="); !regexp.MustCompile(`rc=[1-9]`).MatchString(line) {
		t.Errorf("it typed into the guest's window: %q", line)
	}
	if screen := b.mustFloe("read", "-t", hand); strings.Contains(screen, "echo no") || !strings.Contains(screen, "FSB_OPTIONS") {
		t.Errorf("the guest's window was typed into or closed: %s", screen)
	}
}

func TestClosingASandboxedWindowEndsItsSandbox(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	nap := fmt.Sprint(900000000 + os.Getpid())
	running := func() bool { return exec.Command("pgrep", "-f", "sleep "+nap).Run() == nil }
	target := b.open("--", "/bin/sh", "-c", `trap "" HUP; sleep `+nap)
	b.waitUntil("the program to run", func(string) bool { return running() })
	b.mustFloe("kill-window", "-t", target)
	b.waitUntil("fsb and the program to be gone", func(string) bool { return !running() })
}

// The folder is the root of its project, whatever a program in it says or does: the sandbox
// that is started there lets the program write there.
func TestASandboxedWindowComesBackInTheSandboxOfItsProject(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	other := filepath.Join(b.home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	target := b.open()
	b.waitFor(" ▣ 2 ")
	b.runIn(target, `cd sub; printf '\033]7;file://%s\007' `+other+`; echo "sa""id=$?"`)
	b.shows(target, "said=")
	b.killServer()
	saved, _ := os.ReadFile(filepath.Join(b.state, "floe", "sessions.json"))
	if !strings.Contains(string(saved), `"sandboxed": true`) || strings.Contains(string(saved), other) {
		t.Fatalf("what is saved of the window: %s", saved)
	}

	again := launchBoxedIn(t, b)
	again.waitFor(" ▣ 2 ")
	again.runIn("1:2", `echo x > `+other+`/after; cat `+b.secret+`; echo "sec""ret=$? main=[$FLOE] in=$(basename "$(pwd)")"`)
	line := again.shows("1:2", "secret=")
	if !regexp.MustCompile(`secret=[1-9] main=\[\] in=` + filepath.Base(b.project)).MatchString(line) {
		t.Errorf("after the restart the window says %q", line)
	}
	if _, err := os.Stat(filepath.Join(other, "after")); err == nil {
		t.Errorf("after the restart the sandbox wrote to a project that a program in it named: %q", line)
	}
}

// Such a sandbox need not have said a word to floe: what is copied is pasted later, into a shell.
func TestASandboxStartedByHandDoesNotSetTheClipboard(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	hand := strings.TrimSpace(b.mustFloe("split-right", "--no-focus", "-c", b.project))
	copies := `printf "\033]52;c;cGxhbnRlZA==\007"; echo "in""side=[$FLOE]"`
	b.runIn(hand, fmt.Sprintf(`%s -- /bin/sh -c '%s; sleep 1; echo "do""ne"'`, b.fsb, copies))
	b.shows(hand, "inside=[]")
	b.shows(hand, "done")
	if got := b.copied(); got != "" {
		t.Errorf("with sandbox-clipboard off, a program in a sandbox put %q on the clipboard", got)
	}
	// The same outside of a sandbox is copied, as ever.
	b.runIn(hand, copies)
	b.waitCopied("planted")
}

// The folder says what a sandbox lets its program write, so one whose project is gone is not
// started in another, such as the folder that the server runs in. The window says so.
func TestASandboxedWindowWhoseProjectIsGoneComesBackWithoutAProgram(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	target := b.open()
	b.waitFor(" ▣ 2 ")
	b.runIn(target, `echo "rea""dy"`)
	b.shows(target, "ready")
	b.killServer()
	if err := os.Rename(b.project, b.project+"-moved"); err != nil {
		t.Fatal(err)
	}
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	wrote := filepath.Join(here, "wrote-"+filepath.Base(b.home))
	t.Cleanup(func() { os.Remove(wrote) })

	again := launchBoxedIn(t, b)
	again.waitFor(" ! 2 ")
	again.shows("1:2", "No sandbox here")
	// What a command types is not the user's word for a shell.
	again.mustFloe("send-keys", "-t", "1:2", "enter", "echo x > "+filepath.Base(wrote), "enter")
	again.runIn("1:1", `echo "ou""tside"`)
	again.shows("1:1", "outside")
	if _, err := os.Stat(wrote); err == nil {
		t.Errorf("the window of a project that is gone ran a line in %s", here)
	}
}

func TestAnFsbThatIsAWindowsOwnProgramDoesNotSetTheClipboard(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	hand := strings.TrimSpace(b.mustFloe("split-right", "--no-focus", "-c", b.project, "--", b.fsb, "--", "/bin/sh", "-c",
		`printf "\033]52;c;cGxhbnRlZA==\007"; echo "in""side=[$FLOE]"; sleep 1; echo "do""ne"; sleep 60`))
	b.shows(hand, "inside=[]")
	b.shows(hand, "done")
	if got := b.copied(); got != "" {
		t.Errorf("with sandbox-clipboard off, a program in a sandbox put %q on the clipboard", got)
	}
}

// floe always starts and gives the user a window. With every window in a sandbox, the first
// is in the sandbox of the folder that floe was started in.
func TestFloeStartsWithEveryWindowInASandbox(t *testing.T) {
	t.Parallel()
	b := launchBoxedWith(t, nil, "sandbox all\n", "work")
	b.waitFor(" ▣ 1 ")
	b.runIn("1:1", `cat `+b.secret+`; echo "sec""ret=$? main=[$FLOE] in=$(basename "$(pwd)")"`)
	if line := b.shows("1:1", "secret="); !regexp.MustCompile(`secret=[1-9] main=\[\] in=work`).MatchString(line) {
		t.Errorf("the first window says %q", line)
	}
}

// fsb makes no sandbox of the home folder. The window then runs nothing until the user presses
// enter there, and never the program that was to be in a sandbox. Nothing that is typed by a
// command or pasted is that word, whatever lines it has, and none of it reaches the shell.
func TestAWindowThatCanGetNoSandboxSaysSoAndWaitsForTheUser(t *testing.T) {
	t.Parallel()
	b := launchBoxedWith(t, nil, "sandbox all\n", ".")
	b.waitFor("No sandbox here")
	b.waitFor("press enter here for a shell without a sandbox")
	b.waitFor(" ! 1 ")
	ran := filepath.Join(b.home, "ran")
	text := "first line\n\ntouch " + ran + "\n\n"
	b.send("\x1b[200~" + text + "\x1b[201~")
	b.floe("", "run", "-t", "1:1", text)
	b.floe("", "send-keys", "-t", "1:1", "-l", text)
	b.mustFloe("send-keys", "-t", "1:1", "enter")
	target := strings.TrimSpace(b.mustFloe("split-right", "--no-focus", "-c", b.home, "--", "/usr/bin/touch", ran))
	b.shows(target, "No sandbox here")
	b.mustFloe("send-keys", "-t", target, "touch "+ran, "enter", "enter")

	// The user's own key, in the window that has the focus.
	b.send("\r")
	b.runIn("1:1", `echo "ma""in=[${FLOE:+set}] in=$(pwd)"`)
	if line := b.shows("1:1", "main="); !strings.Contains(line, "main=[set] in="+b.home) {
		t.Errorf("after enter the window says %q", line)
	}
	if screen := b.mustFloe("read", "-t", target); strings.Contains(screen, "$") {
		t.Errorf("the other window has a shell, which nobody asked for:\n%s", screen)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Errorf("%s is there: something ran that the user did not ask for:\n%s", ran, b.screen())
	}
	if screen := b.screen(); !strings.Contains(screen, " ! 1 ") || !strings.Contains(screen, " ! 2 ") {
		t.Errorf("the windows do not show that they are in no sandbox:\n%s", screen)
	}
}

// Without fsb floe still starts, with a window that says what is missing. Another window is
// not opened in its place: that is refused, with the same words.
func TestFloeStartsWithoutFsbAndSaysSo(t *testing.T) {
	t.Parallel()
	b := launchBoxedWith(t, nil, "sandbox-program /nonexistent/fsb\nsandbox all\n", "work")
	b.waitFor("No sandbox here: floe.conf names /nonexistent/fsb")
	b.waitFor(" ! 1 ")
	for _, args := range [][]string{{"split-right", "--no-focus", "-c", b.project}, {"split-right", "--no-focus", "--sandbox", "-c", b.project}} {
		if r := b.floe("", args...); r.code == 0 || !strings.Contains(r.stderr, "/nonexistent/fsb") {
			t.Errorf("floe %v: %+v", args, r)
		}
	}
	b.prefix("%")
	b.waitFor("✗")
	if strings.Contains(b.screen(), " 2 ") {
		t.Errorf("a second window opened:\n%s", b.screen())
	}
	// Only the user's own word opens a shell, and then the window still says what it is.
	b.send("\r")
	b.runIn("1:1", `echo "ma""in=[${FLOE:+set}]"`)
	b.shows("1:1", "main=[set]")
	b.waitFor(" ! 1 ")
	// That word was for the shell that was there. floe asks again when it opens the window anew.
	b.killServer()
	again := launchBoxedWith(t, b, "", "")
	again.waitFor("No sandbox here")
	again.waitFor(" ! 1 ")
}

// The windows that a sandbox started by hand opens are in a run of their own, which has the
// gate of the window it was typed in. That gate lasts as long as they do.
func TestWindowsOpenedFromASandboxByHandStillReachFloeOnceItsWindowCloses(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	b.mustFloe("agent", "install", "claude", "--sandbox")
	hand := strings.TrimSpace(b.mustFloe("split-right", "--no-focus", "-c", b.project))
	b.runIn(hand, fmt.Sprintf(`%s --read %s -- /bin/sh`, b.fsb, binary))
	b.mustFloe("wait-output", "-t", hand, "--regex", `^sh-[0-9.]+\$`, "--timeout", "30s")
	b.mustFloe("send-keys", "-t", hand, "-l", binary+" split-right")
	b.mustFloe("send-keys", "-t", hand, "enter")
	b.waitFor(" ▣ 3 ")
	b.mustFloe("kill-window", "-t", hand)
	b.waitUntil("the window to close", func(s string) bool { return !strings.Contains(s, " 2 ") })
	b.runIn("1:3", `"$FLOE_BIN" rename-window two; echo "af""ter=$?"`)
	if line := b.shows("1:3", "after="); !strings.Contains(line, "after=0") {
		t.Errorf("after the first window closed: %q\n%s", line, b.screen())
	}
	// And it ends with them.
	gate := filepath.Join(b.runtime(), "floe", "gates")
	b.mustFloe("kill-window", "-t", "1:3")
	b.waitUntil("the gate to be gone", func(string) bool {
		left, _ := os.ReadDir(gate)
		return len(left) <= 1
	})
}

// An agent that the user starts in a sandbox by hand is in one, whether or not it ever
// reports to floe, and is not shown as one that the setting asks a sandbox for.
func TestAnAgentInASandboxStartedByHandIsShownAsInOne(t *testing.T) {
	t.Parallel()
	b := launchBoxedWith(t, nil, "sandbox agents\n", "work")
	b.waitFor("$")
	agent := filepath.Join(b.project, "claude")
	if err := os.Symlink("/bin/cat", agent); err != nil {
		t.Fatal(err)
	}
	b.runIn("1:1", b.fsb+" "+agent)
	b.waitFor(" ▢ 1 ")
	if list := b.mustFloe("agent", "list", "--json"); !strings.Contains(list, `"sandbox": "guest"`) || strings.Contains(list, "bare") {
		t.Errorf("the agent is listed as:\n%s", list)
	}
	// The same outside of a sandbox is what the mark for none is for.
	b.send("\x04")
	b.waitFor(" 1 sh ")
	b.runIn("1:1", agent)
	b.waitFor(" ! 1 ")
}

// The worktrees of a repository have one home with fsb, and a sandbox is of one of them. A
// window in another gets a sandbox of its own, while one in the same joins.
func TestASandboxedWindowInAWorktreeWorksBesideOneInItsRepository(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	tree := filepath.Join(b.home, "tree")
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x"}, {"worktree", "add", "-q", tree}} {
		if out, err := exec.Command("git", append([]string{"-C", b.project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	first := b.open()
	b.runIn(first, `echo "rea""dy"`)
	b.shows(first, "ready")
	second := strings.TrimSpace(b.mustFloe("new-window", "--sandbox", "--no-focus", "-c", tree))
	b.runIn(second, `echo x > wrote; echo "wro""te=$? in=$(pwd)"`)
	if line := b.shows(second, "wrote="); !strings.Contains(line, "wrote=0 in="+tree) {
		t.Errorf("the window in the worktree says %q\n%s", line, b.screen())
	}
	if _, err := os.Stat(filepath.Join(tree, "wrote")); err != nil {
		t.Errorf("nothing was written in the worktree: %v", err)
	}
	// It is a sandbox of the worktree alone: the repository's own folder is not its to write.
	b.runIn(second, `echo x > `+filepath.Join(b.project, "stray")+`; echo "str""ay=$?"`)
	if line := b.shows(second, "stray="); strings.Contains(line, "stray=0") {
		t.Errorf("the worktree's sandbox wrote into the repository's folder: %q", line)
	}
}
