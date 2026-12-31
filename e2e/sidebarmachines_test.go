package e2e

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// reports has the agent in a pane of a server say how it is doing.
func (tm *term) reports(pane int, state, message string) {
	tm.t.Helper()
	cmd := exec.Command(binary, reportArgs(state, "claude", message)...)
	cmd.Env = append(slices.Clone(tm.env), "FLOE_PANE="+strconv.Itoa(pane))
	if out, err := cmd.CombinedOutput(); err != nil {
		tm.t.Fatalf("report %s: %v: %s", state, err, out)
	}
}

// standIn says that it is up only once it is in front. floe drops what is
// reported of an agent while the shell still is.
const standIn = `/bin/sh -c 'until case $(ps -o stat= -p $$) in *+*) ;; *) false ;; esac; do sleep 0.01; done; echo up-$((1+1)); exec cat'`

// hosts has a program that repeats what it reads play an agent in a window.
func (tm *term) hosts(target string, pane int, name, state, message string) {
	tm.t.Helper()
	tm.mustFloe("run", "-t", target, standIn)
	tm.mustFloe("wait-output", "-t", target, "--regex", "up-2", "--timeout", patienceFlag)
	// A look at the window from before that may still be on its way, and would undo
	// the report. The title comes with a later one.
	type window struct{ Target, Label string }
	for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		var windows []window
		if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--all", "--json")), &windows); err != nil {
			tm.t.Fatal(err)
		}
		if slices.Contains(windows, window{target, "cat"}) {
			break
		}
		if time.Now().After(deadline) {
			tm.t.Fatalf("floe never saw the program in %s: %v", target, windows)
		}
	}
	tm.mustFloe("rename-window", "-t", target, name)
	tm.reports(pane, state, message)
}

// workAndSecond has a blocked agent in work:1, a shell with focus in work:2 and
// an agent that works in second:1.
func (m *farMachine) workAndSecond() {
	m.t.Helper()
	m.mustFloe("new", "-d", "-s", "work")
	m.mustFloe("new-window", "-t", "work")
	m.mustFloe("new", "-d", "-s", "second")
	m.hosts("work:1", 1, "api", "blocked", "Allow rm?")
	m.hosts("second:1", 3, "refactor", "working", "")
}

// goesTo waits for the bar to begin with to, and has nothing but from there
// until then.
func (tm *term) goesTo(from, to string) {
	tm.t.Helper()
	tm.waitUntil("the bar to begin with "+to, func(s string) bool {
		last := tm.statusLine()
		if !strings.HasPrefix(last, to) && !strings.HasPrefix(last, from) {
			// The screen can be read halfway through a draw, which is over in a
			// moment. What floe itself shows in between stays for longer.
			time.Sleep(5 * time.Millisecond)
			last = tm.statusLine()
		}
		if !strings.HasPrefix(last, to) && !strings.HasPrefix(last, from) {
			tm.t.Fatalf("on the way from %q to %q, the bar was %q:\n%s", from, to, last, s)
		}
		return strings.HasPrefix(last, to)
	})
}

func (tm *term) clickSidebar(prefix string) {
	tm.t.Helper()
	tm.waitSidebar(prefix)
	tm.click(5, tm.sidebarRow(prefix))
}

func (tm *term) waitNoSidebar(prefix string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("the sidebar not to show %q", prefix), func(string) bool { return tm.sidebarRow(prefix) < 0 })
}

func TestAgentsOfEveryMachineShowInTheSidebar(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	b := m.another("buildbox", binary)
	m.workAndSecond()
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox", "buildbox")
	// Agents of a machine that was never opened bring it.
	tm.waitUntil("a session on workbox", func(string) bool { return tm.headingRow("work") >= 0 })
	tm.waitSidebar("  " + hereName() + " ")
	tm.waitSidebar("  buildbox           no agents")
	tm.hosts("1:1", 1, "local", "working", "")
	tm.waitSidebar(" ▌• local")
	tm.waitStatus("  1 needs you")
	t.Logf("three machines:\n%s", tm.screen())

	// Straight to an agent whose window has no focus there, typing at once.
	tm.clickSidebar("  ? api")
	tm.typeLine("to-api")
	tm.goesTo("  1 ", "  workbox  work ")
	tm.waitSidebar(" ▌? api")
	if y := tm.headingRow("1"); y != sidebarTop {
		t.Errorf("with another machine open, this one is on row %d", y)
	}
	tm.waitUntil("cat to repeat it", func(s string) bool { return strings.Count(s, "to-api") == 2 })
	t.Logf("on workbox:\n%s", tm.screen())

	// Its other session, and back to this machine, whose window has the same
	// number.
	tm.clickSidebar("  • refactor")
	tm.waitBar("  workbox  second ")
	tm.typeLine("to-refactor")
	tm.waitUntil("cat to repeat it", func(s string) bool { return strings.Count(s, "to-refactor") == 2 })
	tm.clickSidebar("  • local")
	tm.typeLine("to-local")
	tm.goesTo("  workbox  second ", "  1 ")
	tm.waitUntil("cat to repeat it", func(s string) bool { return strings.Count(s, "to-local") == 2 })
	if s := tm.screen(); strings.Contains(s, "to-api") || strings.Contains(s, "to-refactor") {
		t.Errorf("typed in the wrong place:\n%s", s)
	}
	// A session, to the window that has focus there.
	tm.click(3, tm.headingRow("work"))
	tm.goesTo("  1 ", "  workbox  work ")
	tm.waitSidebar(" ▌? api")
	tm.click(3, tm.headingRow("1"))
	tm.goesTo("  workbox  work ", "  1 ")
	if out := m.mustFloe("read", "-t", "second:1"); strings.Count(out, "to-") != 2 {
		t.Errorf("second:1 has\n%s", out)
	}

	// It is gone by the time of the click, or never answers.
	m.signal(syscall.SIGSTOP)
	m.mustFloe("kill-window", "-t", "second:1")
	tm.clickSidebar("  • refactor")
	tm.waitFor("workbox does not answer")
	if !strings.HasPrefix(tm.statusLine(), "  1 ") {
		t.Errorf("it left:\n%s", tm.screen())
	}
	m.signal(syscall.SIGCONT)
	tm.waitNoSidebar("  • refactor")

	tm.resize(100, 16)
	tm.waitUntil("the new size", func(string) bool { return strings.HasSuffix(tm.lines()[0], "╮") && len(tm.lines()) == 16 })
	tm.waitSidebar("  ? api")
	t.Logf("100x16:\n%s", tm.screen())
	b.mustFloe("new", "-d", "-s", "main")
	b.hosts("main:1", 1, "ci", "blocked", "")
	tm.waitSidebar("  ? ci")
	t.Logf("100x16, more than fit:\n%s", tm.screen())
}

func TestTheNextAgentAndTheListOfAgentsCoverEveryMachine(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.workAndSecond()
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox")
	tm.hosts("1:1", 1, "local", "working", "")
	tm.waitSidebar("  ? api")
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.reports(1, "blocked", "")
	tm.waitStatus("2 need you")

	tm.prefix("g")
	tm.goesTo("  1 ", "  workbox  work ")
	tm.waitSidebar(" ▌? api")
	tm.prefix("g")
	tm.goesTo("  workbox  work ", "  1 ")
	tm.waitSidebar(" ▌? local")
	tm.prefix("g")
	tm.goesTo("  1 ", "  workbox  work ")

	tm.prefix("w")
	tm.waitFor(" Agents  3")
	tm.waitFor("workbox · work:1")
	tm.waitFor(hereName() + " · 1:1")
	t.Logf("the list:\n%s", tm.screen())
	x, y := tm.find("second:1")
	tm.click(x, y)
	tm.waitBar("  workbox  second ")

	// Nobody waits.
	m.reports(1, "working", "")
	tm.reports(1, "working", "")
	tm.waitUntil("nobody to wait", func(string) bool { return !strings.Contains(tm.statusLine(), "need") })
	tm.prefix("g")
	tm.waitFor("no agent is waiting for you")

	for _, size := range [][2]int{{60, 20}, {40, 12}} {
		tm.resize(size[0], size[1])
		tm.waitUntil("the new size", func(string) bool {
			l := tm.lines()
			return strings.HasSuffix(l[0], "╮") && strings.HasPrefix(l[len(l)-1], "  workbox ")
		})
		tm.prefix("w")
		tm.waitFor(" Agents  3")
		t.Logf("%dx%d:\n%s", size[0], size[1], tm.screen())
		tm.send("\x1b")
		tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, " Agents  ") })
	}
}

func TestTheSidebarSaysHowEachMachineIsDoing(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.workAndSecond()
	b := m.another("buildbox", binary)
	b.write("ask", "")
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox", "buildbox")
	tm.hosts("1:1", 1, "local", "working", "")
	tm.waitSidebar("  ? api")
	tm.waitSidebar("  buildbox         needs login")

	m.write("off", "")
	m.signal(syscall.SIGKILL)
	tm.waitNoSidebar("  ? api")
	tm.waitSidebar("  workbox         cannot reach")
	if strings.Contains(tm.statusLine(), "need") {
		t.Errorf("it counts an agent that nobody can reach: %q", tm.statusLine())
	}
	t.Logf("one lost, one needs a login:\n%s", tm.screen())

	// A click on the heading leads to the login, and from there to the machine.
	tm.clickSidebar("  buildbox ")
	tm.waitFor("password: ")
	tm.typeLine("secret")
	tm.waitBar("  buildbox  1 ")

	m.remove("off")
	tm.waitSidebar("  ? api")
	tm.clickSidebar("  ? api")
	tm.goesTo("  buildbox  1 ", "  workbox  work ")
	// The end of the open machine hides its agents as well.
	m.write("off", "")
	m.signal(syscall.SIGKILL)
	tm.waitFor(" workbox disconnected ")
	tm.waitNoSidebar(" ▌? api")
	m.remove("off")
	tm.waitSidebar(" ▌? api")
}

func TestAClickOnAMachineGoesToIt(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.workAndSecond()
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox")
	tm.typeLine("echo left-$((1+1))")
	tm.waitFor("left-2")
	tm.waitSidebar("  ? api")
	tm.click(3, tm.headingRow("work"))
	tm.waitBar("  workbox ")
	t.Logf("there:\n%s", tm.screen())
	tm.typeLine("typed there")
	tm.waitFor("typed there")
	tm.clickSidebar("  " + hereName() + " ")
	tm.waitFor("left-2")
	// Each is as it was left.
	tm.click(3, tm.headingRow("work"))
	tm.waitFor("typed there")
	if s := tm.screen(); strings.Contains(s, " Machines ") {
		t.Errorf("the list is in the way:\n%s", s)
	}
}

func TestEveryMachineNotifiesOnce(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.workAndSecond()
	config := t.TempDir()
	m.machine(config, "add", "me@workbox", "--name", "twin") // shows, as the first
	tm := m.openHere(options{w: 120, sidebar: true, config: config}, "workbox")
	tm.waitUntil("both entries to start connecting", func(string) bool { return len(m.pids()) == 2 })
	// Until twin is there, workbox shows and notifies.
	waitTwin := func() {
		t.Helper()
		tm.waitUntil("twin", func(string) bool {
			row := tm.headingRow("work")
			return row >= 0 && strings.Contains(tm.lines()[row], " on twin ")
		})
	}
	waitTwin()
	tm.waitSidebar("  ? api")
	// Neither entry was opened, and what was there before is no news.
	m.reports(3, "blocked", "Allow push?")
	tm.waitNotification("claude in second:1 on twin needs you: Allow push?")
	tm.waitFor("second:1 on twin needs you")
	t.Logf("the alert:\n%s", tm.screen())

	// Nor after a reconnection.
	m.signal(syscall.SIGKILL)
	tm.waitUntil("two more connections", func(string) bool { return len(m.pids()) == 3 })
	waitTwin()
	tm.waitSidebar("  ? refactor")

	// Another terminal there is in front. This one shows workbox and leaves
	// again, which must not keep the notification from that one.
	tm.clickSidebar("  ? refactor")
	tm.waitUntil("workbox", func(string) bool { return strings.Contains(tm.statusLine(), " second ") })
	tm.clickSidebar("  " + hereName() + " ")
	tm.waitBar("  1 ")
	tm.send("\x1b[O") // the user turns to
	there := launchWith(t, options{w: 100, h: 30, env: m.env, runtime: m.run, args: []string{"attach", "work"}})
	there.waitFor(" 2 sh ")
	there.send("\x1b[I")
	there.typeLine("echo in-$((1+1))")
	there.waitFor("in-2")
	m.reports(3, "working", "")
	there.waitUntil("nobody else to wait", func(string) bool { return strings.Contains(there.statusLine(), "1 needs you") })
	m.reports(3, "blocked", "Allow merge?")
	there.waitNotification("claude in second:1 needs you: Allow merge?")

	// Back here, it is this one's to tell again.
	there.send("\x1b[O")
	tm.send("\x1b[I")
	there.typeLine("echo out-$((1+1))")
	there.waitFor("out-2")
	tm.says("here")
	m.reports(3, "working", "")
	tm.waitStatus("  1 needs you")
	m.reports(3, "blocked", "Allow tag?")
	tm.waitNotification("on twin needs you: Allow tag?")

	// The window on the screen needs no notification.
	tm.clickSidebar("  ? refactor")
	tm.waitUntil("workbox", func(string) bool { return strings.Contains(tm.statusLine(), " second ") })
	m.reports(3, "working", "")
	tm.waitSidebar(" ▌• refactor")
	m.reports(3, "blocked", "Allow it all?")
	tm.waitSidebar(" ▌? refactor")
	m.reports(1, "working", "")
	m.reports(1, "blocked", "Last?")
	tm.waitNotification("claude in work:1 on twin needs you: Last?")

	if got := tm.shownNotifications(); len(got) != 3 {
		t.Errorf("notified here: %q", got)
	}
	if got := there.shownNotifications(); len(got) != 1 {
		t.Errorf("notified there: %q", got)
	}
}
