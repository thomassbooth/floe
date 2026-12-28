package e2e

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// farMachine plays another machine: what the fake ssh runs there has a home,
// settings, sessions and a server of its own.
type farMachine struct {
	*term // to run commands for scripts there; it has no screen
	t     *testing.T
	root  string
	run   string // its FLOE_RUNTIME_DIR
	// near is what launching floe here takes to find the fake ssh.
	near []string
	// fleet is where that ssh and the machines it knows are.
	fleet string
}

// fakeSSH checks how floe calls ssh, then runs the command for the other
// machine as sshd would: through a login shell, with little in its environment.
// $FLEET has a file for each machine, which sets FAR, its root, and FAR_RUN. With
// $FAR/off it is not there. With $FAR/ask it asks for a password on the terminal
// first, or fails if it may not. It is replaced by what it runs, so its process
// is the bridge. $FAR/before is printed first, as by a startup file, and
// $FAR/later goes to stderr once it is there, as when ssh has something to say
// while the UI runs.
const fakeSSH = `
quiet= port=
if [ "$1" = -p ]; then
	port=:$2
	shift 2
fi
if [ "$4 $5 $6" = "BatchMode=yes -o LogLevel=INFO" ]; then
	quiet=yes
	shift 6
	set -- -T -C "$@"
fi
[ $# = 11 ] && [ "$1 $2 $3 $4 $5 $6 $7 $8 $9" = "-T -C -o RemoteCommand=none -o ServerAliveInterval=15 -o ServerAliveCountMax=3 --" ] || {
	echo "fake ssh: unexpected arguments: $*" >&2
	exit 98
}
shift 9
[ -e "$FLEET/${1##*@}$port" ] || { echo "ssh: Could not resolve hostname $1" >&2; exit 255; }
. "$FLEET/${1##*@}$port"
echo "$quiet" >>"$FAR/calls"
[ ! -e "$FAR/off" ] || { echo "ssh: connect to host $1 port 22: Connection refused" >&2; exit 255; }
echo $$ >>"$FAR/pids"
if [ -e "$FAR/ask" ]; then
	[ -z "$quiet" ] || { echo "me@workbox: Permission denied (publickey,password)." >&2; exit 255; }
	printf "me@workbox's password: " >/dev/tty
	read -r password </dev/tty
	[ "$password" = secret ] || { echo "Permission denied (password)." >&2; exit 255; }
fi
# What the machine that runs the tests has installed must stay out of reach.
command=$(printf %s "$2" | sed -e "s# /usr/local/# $FAR/usr/local/#g" -e "s# /opt/# $FAR/opt/#g" -e "s# /home/# $FAR/home/#g")
[ ! -e "$FAR/before" ] || cat "$FAR/before"
(
	while kill -0 $$ 2>/dev/null; do
		[ ! -e "$FAR/later" ] || { cat "$FAR/later" >&2; mv "$FAR/later" "$FAR/said"; }
		sleep 0.1
	done
) </dev/null >/dev/null &
cd "$FAR/home/me"
exec env -i HOME="$FAR/home/me" SHELL=/bin/sh ENV="$FAR/profile.sh" PATH="$(cat "$FAR/path"):/usr/bin:/bin" \
	XDG_CONFIG_HOME="$FAR/config" XDG_STATE_HOME="$FAR/state" FLOE_RUNTIME_DIR="$FAR_RUN" SSH_CONNECTION="here there" \
	/bin/sh -c "exec $command" # without exec, dash stays in between, and only it is frozen or killed
`

// fakeFinder says what $FLEET/network has, and what is added to it, as long as
// it runs. The real one would find the machines of whoever runs the tests.
const fakeFinder = `
echo $$ >>"$FLEET/searches"
touch "$FLEET/network"
exec tail -n +1 -f "$FLEET/network"
`

// newFarMachine is workbox. It has floe installed on its PATH, unless floe is "".
func newFarMachine(t *testing.T, floe string) *farMachine {
	t.Helper()
	near := t.TempDir()
	writeProgram(t, filepath.Join(near, "ssh"), fakeSSH)
	writeProgram(t, filepath.Join(near, finder), fakeFinder)
	return farMachineIn(t, near, "workbox", floe)
}

// another is a machine that the same ssh reaches.
func (m *farMachine) another(name, floe string) *farMachine {
	m.t.Helper()
	return farMachineIn(m.t, m.fleet, name, floe)
}

func farMachineIn(t *testing.T, near, name, floe string) *farMachine {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e tests are slow")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &farMachine{t: t, root: root, run: runtimeDir(t), fleet: near}
	for _, dir := range []string{"home/me", "config", "state", "bin"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.write("profile.sh", shellProfile())
	m.write("path", filepath.Join(root, "bin"))
	if floe != "" {
		// In a directory of the tests' own, so the sweeper finds its server.
		m.write("path", filepath.Dir(m.install(floe)))
	}
	if err := os.WriteFile(filepath.Join(near, name), []byte("FAR='"+root+"'\nFAR_RUN='"+m.run+"'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.near = []string{"PATH=" + near + ":" + os.Getenv("PATH"), "FLEET=" + near, "HOME=" + filepath.Join(near, "home")}

	state := filepath.Join(root, "state")
	addServerState(m.run, state)
	m.term = &term{t: t, env: []string{
		"HOME=" + filepath.Join(root, "home", "me"), "PATH=/usr/bin:/bin", "SHELL=/bin/sh",
		"XDG_CONFIG_HOME=" + filepath.Join(root, "config"), "XDG_STATE_HOME=" + state, "FLOE_RUNTIME_DIR=" + m.run,
	}}
	t.Cleanup(func() {
		m.noSSHLeft()
		stopServer(t, m.env, m.run)
	})
	return m
}

// install has a floe for the PATH there, which it returns.
func (m *farMachine) install(floe string) string {
	m.t.Helper()
	dir := filepath.Join(filepath.Dir(binary), filepath.Base(floe)+"-there")
	path := filepath.Join(dir, "floe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Link(floe, path); err != nil && !errors.Is(err, os.ErrExist) {
		m.t.Fatal(err)
	}
	return path
}

func (m *farMachine) write(name, text string) {
	m.t.Helper()
	// All at once, as the fake ssh takes a file as soon as it is there, also an empty one.
	whole := filepath.Join(m.t.TempDir(), name)
	if err := os.WriteFile(whole, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Rename(whole, filepath.Join(m.root, name)); err != nil {
		m.t.Fatal(err)
	}
}

// open runs floe --remote workbox, with a server and settings here that have
// nothing to do with those there.
func (m *farMachine) open(o options, args ...string) *term {
	m.t.Helper()
	o.env = append(o.env, m.near...)
	o.args = append([]string{"--remote", "workbox"}, args...)
	o.w, o.h = cmp.Or(o.w, 100), cmp.Or(o.h, 30)
	return launchWith(m.t, o)
}

// ssh is the process of the last ssh that ran.
func (m *farMachine) ssh() int {
	m.t.Helper()
	pids := m.pids()
	if len(pids) == 0 {
		m.t.Fatal("ssh never ran")
	}
	return pids[len(pids)-1]
}

func (m *farMachine) pids() (pids []int) {
	raw, _ := os.ReadFile(filepath.Join(m.root, "pids"))
	for _, s := range strings.Fields(string(raw)) {
		pid, err := strconv.Atoi(s)
		if err != nil {
			m.t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	return pids
}

func (m *farMachine) signal(sig syscall.Signal) {
	m.t.Helper()
	if err := syscall.Kill(m.ssh(), sig); err != nil {
		m.t.Fatal(err)
	}
}

func (m *farMachine) noSSHLeft() {
	m.t.Helper()
	for _, pid := range m.pids() {
		if !waitEnded(pid, 5*time.Second) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			m.t.Errorf("ssh, process %d, was left running", pid)
		}
	}
}

func noServerHere(t *testing.T, tm *term) {
	t.Helper()
	if _, running := serverRunning(t, tm.runtime()); running {
		t.Error("a server was started on this machine")
	}
}

func TestRemoteShowsWindowsThatRunThere(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.open(options{})
	tm.waitPrompts(1)
	if last := tm.lines()[29]; !strings.HasPrefix(last, "  workbox  1   1 sh ") {
		t.Errorf("status bar = %q", last)
	}
	tm.typeLine("echo in-$XDG_STATE_HOME; pwd")
	tm.waitFor("in-" + m.root[:40]) // the rest can wrap
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.typeLine("cd / && echo there-$((40+2))")
	tm.waitFor("there-42")
	t.Logf("screen:\n%s", tm.screen())
	noServerHere(t, tm)

	// The programs' clipboard is this terminal's.
	tm.typeLine(`printf '\033]52;c;%s\007' "$(printf yanked | base64)"`)
	tm.waitCopied("yanked")

	tm.prefix("d")
	tm.waitExit()
	tm.waitFor("[detached from session 1 on workbox]")
	m.noSSHLeft()

	again := m.open(options{}, "attach", "1")
	again.waitFor("there-42")
	again.waitFor(" 1 sh ")
	again.waitFor(" 2 sh ")
	noServerHere(t, again)
}

func TestRemoteMakesSessionsInTheHomeDirectoryThere(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.open(options{}, "new", "-s", "work")
	tm.waitFor(" workbox  work   1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(`[ "$PWD" = "$HOME" ] && echo at-$((1+1))-home`)
	tm.waitFor("at-2-home")

	// A name that is taken is said plainly, without the UI.
	taken := m.open(options{}, "new", "-s", "work")
	taken.waitExit()
	taken.waitFor("already")
}

func TestRemoteIgnoresWhatStartupFilesPrint(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("before", "Welcome to workbox!\nfloe-bridge is not a marker\n"+strings.Repeat("noise ", 2000)+"no newline")
	tm := m.open(options{})
	tm.waitPrompts(1)
	if s := tm.screen(); strings.Contains(s, "noise") || strings.Contains(s, "Welcome") {
		t.Errorf("the noise is on screen:\n%s", s)
	}
}

func TestRemoteFindsFloeOffThePath(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	bin := filepath.Join(m.root, "home/me/.local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(m.install(binary), filepath.Join(bin, "floe")); err != nil {
		t.Fatal(err)
	}
	tm := m.open(options{})
	tm.waitPrompts(1)
}

func TestRemoteWithoutFloeSaysSo(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	tm := launchWith(t, options{w: 200, h: 30, env: append(m.near, "FLOE_TESTED="+binary), binary: "/bin/sh",
		args: []string{"-c", `"$FLOE_TESTED" --remote workbox </dev/null`}})
	tm.waitExit()
	tm.waitFor("floe is not installed on workbox")
	noServerHere(t, tm)
}

func TestRemoteThatCannotBeReachedSaysSo(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := launchWith(t, options{w: 200, h: 30, env: m.near, args: []string{"--remote", "nowhere"}})
	tm.waitExit()
	tm.waitFor("ssh: Could not resolve hostname nowhere")
	tm.waitFor("ssh could not connect to nowhere")

	tm = launchWith(t, options{w: 200, h: 30, env: m.near, args: []string{"--remote", "-oProxyCommand=touch /tmp/x"}})
	tm.waitExit()
	tm.waitFor("starts with a dash")
	if pids := m.pids(); len(pids) != 0 {
		t.Errorf("ssh ran: %v", pids)
	}
}

func TestSSHCanAskForAPassword(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("ask", "")
	tm := m.open(options{})
	tm.waitFor("me@workbox's password: ")
	tm.typeLine("secret")
	tm.waitPrompts(1)
	tm.typeLine("echo in-$((1+1))")
	tm.waitFor("in-2")

	wrong := m.open(options{})
	wrong.waitFor("password: ")
	wrong.typeLine("guess")
	wrong.waitExit()
	wrong.waitFor("Permission denied (password).")
	wrong.waitFor("ssh could not connect to workbox")

	left := m.open(options{})
	left.waitFor("password: ")
	left.send("\x03")
	left.waitExit()
	left.waitFor("gave up connecting to workbox")
}

func TestRemoteLeavesAServerOfAnotherReleaseAlone(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, buildRelease(t, "v1.0.0"))
	old := m.open(options{binary: buildRelease(t, "v1.0.0")})
	old.waitPrompts(1)
	before := serverPID(t, m.run)

	newer := m.open(options{w: 200, binary: buildRelease(t, "v1.1.0")})
	newer.waitExit()
	newer.waitFor("floe on workbox is v1.0.0, in ")
	newer.waitFor("this one is v1.1.0")
	newer.waitFor("floe did not put it there") // the rest wraps
	if s := newer.screen(); strings.Contains(s, "kill-server") || strings.Contains(s, "[y/N]") {
		t.Errorf("it offers to stop the server there:\n%s", s)
	}

	// Upgraded there, but its server still runs.
	m.write("path", filepath.Dir(m.install(buildRelease(t, "v1.1.0"))))
	newer = m.open(options{w: 200, binary: buildRelease(t, "v1.1.0")})
	newer.waitFor("Restart floe on workbox, to go from v1.0.0 to v1.1.0?")
	newer.waitFor("Go ahead? [y/N]")
	t.Logf("asking:\n%s", newer.screen())
	newer.typeLine("")
	newer.waitExit()
	newer.waitFor("floe on workbox was left as it is")

	if serverPID(t, m.run) != before {
		t.Error("the server there was replaced")
	}
	old.typeLine("echo still-$((1+1))")
	old.waitFor("still-2")
}

func TestLosingTheConnectionEndsOnlyTheClient(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.open(options{w: 120})
	tm.waitPrompts(1)
	tm.typeLine("echo kept-$((1+1))")
	tm.waitFor("kept-2")
	const says = "Connection to workbox closed by remote host.\r\n"
	m.write("later", says)
	waitForFile(t, filepath.Join(m.root, "said"), says)
	// It is not on the screen, which has not moved.
	tm.typeLine("echo more-$((2+2))")
	tm.waitFor("more-4")
	if s := tm.screen(); strings.Contains(s, "closed by") || !strings.HasPrefix(s, "╭─ sh ") {
		t.Errorf("ssh wrote over the screen:\n%s", s)
	}

	m.signal(syscall.SIGKILL)
	tm.waitExit()
	tm.waitFor("lost the connection to workbox (Connection to workbox closed by remote host.)")
	tm.waitFor(`"floe --remote workbox" brings you back`)

	again := m.open(options{})
	again.waitFor("kept-2")
}

func TestSSHEndsHoweverFloeDoes(t *testing.T) {
	t.Parallel()
	for name, sig := range map[string]syscall.Signal{"killed": syscall.SIGKILL, "terminated": syscall.SIGTERM, "hung up": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			m := newFarMachine(t, binary)
			tm := m.open(options{})
			tm.waitPrompts(1)
			if err := syscall.Kill(tm.cmd.Process.Pid, sig); err != nil {
				t.Fatal(err)
			}
			tm.waitExit()
			m.noSSHLeft()
			if _, running := serverRunning(t, m.run); !running {
				t.Error("the server there ended too")
			}
		})
	}
}

func TestRemoteIsRefusedInsideFloe(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := launchWith(t, options{w: 120, h: 30, env: m.near})
	tm.waitPrompts(1)
	tm.typeLine(binary + " --remote workbox")
	tm.waitFor("use another terminal for floe on workbox")
	if pids := m.pids(); len(pids) != 0 {
		t.Errorf("ssh ran: %v", pids)
	}
}

func TestRemoteRefusesCommandsForScripts(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	for _, args := range [][]string{{"ls"}, {"kill-server"}, {"new", "-d"}} {
		cmd := exec.Command(binary, append([]string{"--remote", "workbox"}, args...)...)
		cmd.Env = append(append([]string{}, m.env...), m.near...)
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), "with --remote") {
			t.Errorf("%v: exit %d: %s", args, cmd.ProcessState.ExitCode(), out)
		}
	}
}

func TestLinksToFilesThereStayOffTheTerminalHere(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.open(options{w: 120})
	tm.waitPrompts(1)
	tm.printLink("file:///etc/hosts", "")
	x, y := tm.find("label-2 after")
	if url, _ := tm.linkAt(x, y); url != "" {
		t.Errorf("the terminal here was given %q", url)
	}
	tm.typeLine("clear")
	tm.waitUntil("a clear screen", func(s string) bool { return !strings.Contains(s, "label-2") })
	tm.printLink("https://example.com/", "")
	x, y = tm.find("label-2 after")
	if url, _ := tm.linkAt(x, y); url != "https://example.com/" {
		t.Errorf("a web link came as %q", url)
	}
}

// quickFloe pings every second, so it notices in a few that the other side is
// gone.
func quickFloe(t *testing.T) string {
	return buildFloe(t, "floe-quick", "-X github.com/thomassbooth/floe/internal/adapter/remote.pingEvery=1s")
}

func TestAMachineThatStopsAnsweringIsDisconnectedUntilItDoes(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, quickFloe(t))
	tm := m.open(options{w: 120, binary: quickFloe(t), sidebar: true})
	tm.waitPrompts(1)
	tm.typeLine("i=0; while [ $i -lt 60 ]; do i=$((i+1)); echo line-$i; done; while read l; do echo got-$l; done")
	tm.waitFor("line-60")
	m.report("working")
	tm.waitFor("on workbox")
	t.Logf("connected:\n%s", tm.screen())

	m.signal(syscall.SIGSTOP)
	tm.waitFor(" workbox disconnected ")
	t.Logf("disconnected:\n%s", tm.screen())

	// It stays usable: the last screen is there, and nothing waits.
	began := time.Now()
	for range 3 {
		tm.send("\x1b[<64;60;10M") // wheel up
	}
	tm.typeLine("burst")
	tm.prefix("s")
	tm.waitFor(" Sessions ")
	tm.send("\x1b")
	tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, " Sessions ") })
	tm.prefix("b") // the sidebar goes, though the server cannot lay it out
	tm.waitUntil("the sidebar to go", func(string) bool { return !strings.Contains(tm.screen(), "on workbox") })
	tm.waitFor("ctrl+b keys") // or the list of keys can still be up, which a slow floe shows after the prefix
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
	if s := tm.screen(); !strings.Contains(s, "line-60") || strings.Contains(s, "↑") {
		t.Errorf("the last screen is not there:\n%s", s)
	}

	// No one is watching there now, so an agent that finishes is unseen.
	m.unseen(tm)

	m.signal(syscall.SIGCONT)
	tm.waitUntil("the connection to be back", func(s string) bool { return !strings.Contains(s, "disconnected") })
	tm.typeLine("back")
	tm.waitFor("got-back")
	if s := tm.screen(); strings.Contains(s, "burst") {
		t.Errorf("what was typed meanwhile arrived:\n%s", s)
	}
	tm.send("\x1b[<64;60;10M")
	tm.waitFor("↑ 3")
}

// quick runs quickFloe there, as in window 1.
func (m *farMachine) quick(args ...string) string {
	m.t.Helper()
	cmd := exec.Command(quickFloe(m.t), args...)
	cmd.Env = append(append([]string{}, m.env...), "FLOE_PANE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		m.t.Fatalf("floe %v: %v: %s", args, err, out)
	}
	return string(out)
}

func (m *farMachine) report(state string) {
	m.t.Helper()
	m.quick("agent", "report", state, "--kind", "claude")
}

func (m *farMachine) unseen(tm *term) {
	m.t.Helper()
	tm.waitUntil("an agent there to finish unseen", func(string) bool {
		m.report("working")
		m.report("idle")
		return strings.Contains(m.quick("agent", "list"), "done")
	})
}

func TestADisconnectedMachineCanBeLeft(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, quickFloe(t))
	tm := m.open(options{w: 60, h: 20, binary: quickFloe(t)})
	tm.waitPrompts(1)
	t.Logf("60 columns:\n%s", tm.screen())
	tm.resize(40, 12)
	tm.waitUntil("the bar at 40 columns", func(string) bool { return strings.HasPrefix(tm.lines()[11], "  workbox  1 ") })
	t.Logf("40 columns:\n%s", tm.screen())
	tm.resize(60, 20)
	tm.waitUntil("the bar at 60 columns", func(string) bool { return strings.HasPrefix(tm.lines()[19], "  workbox  1 ") })
	m.signal(syscall.SIGSTOP)
	tm.waitFor(" workbox disconnected ")
	t.Logf("60 columns:\n%s", tm.screen())
	tm.resize(40, 12)
	tm.waitUntil("the bar at 40 columns", func(string) bool { return strings.HasPrefix(tm.lines()[11], "  workbox disconnected ") })
	t.Logf("40 columns:\n%s", tm.screen())
	began := time.Now()
	tm.prefix("d")
	tm.waitExit()
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("leaving took %v", took)
	}
	m.noSSHLeft()
}
