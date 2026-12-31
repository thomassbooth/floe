package e2e

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
)

func hereName() string {
	if runtime.GOOS == "darwin" {
		return "this mac"
	}
	return "this machine"
}

// openHere runs floe on this machine, with the fake ssh of m and machines saved
// by floe machine add.
func (m *farMachine) openHere(o options, saved ...string) *term {
	m.t.Helper()
	if o.config == "" {
		o.config = m.t.TempDir()
	}
	for _, name := range saved {
		m.machine(o.config, "add", name)
	}
	o.env = append(o.env, m.near...)
	o.w, o.h = cmp.Or(o.w, 100), cmp.Or(o.h, 30)
	tm := launchWith(m.t, o)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	return tm
}

// machine runs floe machine here.
func (m *farMachine) machine(config string, args ...string) string {
	m.t.Helper()
	cmd := exec.Command(binary, append([]string{"machine"}, args...)...)
	cmd.Env = append(append([]string{}, m.near...), "HOME="+m.t.TempDir(), "XDG_CONFIG_HOME="+config, "XDG_STATE_HOME="+m.t.TempDir(), "FLOE_RUNTIME_DIR="+m.t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		m.t.Fatalf("floe machine %v: %v: %s", args, err, out)
	}
	return string(out)
}

func (m *farMachine) remove(name string) {
	m.t.Helper()
	if err := os.Remove(filepath.Join(m.root, name)); err != nil {
		m.t.Fatal(err)
	}
}

// row waits for the list of machines to say status beside name.
func (tm *term) row(name, status string) {
	tm.t.Helper()
	tm.waitUntil(name+" to be "+status, func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if i := strings.Index(l, " "+name+" "); i >= 0 && strings.Contains(l[i:], " "+status+" ") {
				return true
			}
		}
		return false
	})
}

func (tm *term) openList() {
	tm.t.Helper()
	tm.prefix("r")
	tm.waitFor(" Machines ")
}

// waitBar waits for the status bar to begin with text and no list to be open.
func (tm *term) waitBar(text string) {
	tm.t.Helper()
	tm.waitUntil("the bar to begin with "+text, func(s string) bool {
		lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		return strings.HasPrefix(lines[len(lines)-1], text) && !strings.Contains(s, " Machines ")
	})
}

// choose opens the machine called name from the list.
func (tm *term) choose(name string) {
	tm.t.Helper()
	tm.openList()
	x, y := tm.find(" " + name + " ")
	tm.click(x+1, y)
}

// says types a line that no command line shows, and waits for it.
func (tm *term) says(word string) {
	tm.t.Helper()
	tm.typeLine("echo " + word + "-$((1+1))")
	tm.waitFor(word + "-2")
}

func TestAMachineIsAddedAndOpenedFromTheList(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	config := t.TempDir()
	tm := m.openHere(options{w: 120, config: config})
	tm.says("here")
	tm.openList()
	t.Logf("nothing saved:\n%s", tm.screen())
	tm.waitFor(" " + hereName() + "  this machine ")
	tm.send("a")
	tm.waitFor("add machine")
	t.Logf("asking for the address:\n%s", tm.screen())
	tm.send("-V\r")
	tm.waitFor("starts with a dash")
	tm.send("\x15me@workbox")
	tm.send("\r")
	tm.waitFor(" machine name  workbox")
	t.Logf("asking for the name:\n%s", tm.screen())
	tm.send("\r")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	if s := tm.screen(); strings.Contains(s, "here-2") {
		t.Errorf("this machine's screen is on workbox:\n%s", s)
	}
	tm.typeLine("echo in-$XDG_STATE_HOME")
	tm.waitFor("in-" + m.root[:min(40, len(m.root))])
	t.Logf("open:\n%s", tm.screen())
	raw, _ := os.ReadFile(filepath.Join(config, "floe", "machines.json"))
	if !strings.Contains(string(raw), `"address": "me@workbox"`) {
		t.Errorf("machines.json holds %s", raw)
	}

	// The name on the bar opens the list.
	tm.click(3, 29)
	tm.row("workbox", "you are here")
	t.Logf("connected:\n%s", tm.screen())
	x, y := tm.find(" " + hereName() + " ")
	tm.click(x+1, y)
	tm.waitBar("  1   1  ")
	tm.waitFor("here-2")
	tm.says("again")

	// One name, one machine.
	tm.openList()
	tm.send("a")
	tm.waitFor("add machine")
	tm.send("workbox\r")
	tm.waitFor(" log in as  ")
	tm.send("\r")
	tm.waitFor(" machine name  workbox")
	tm.send("\r")
	tm.waitFor("there is a machine called workbox already")
	tm.send("2\r")
	tm.waitBar("  workbox2  1 ")
	tm.waitFor("workbox2 is the same machine as workbox")
	tm.prefix("d")
	tm.waitExit()
	tm.waitFor("on workbox2]")
}

func TestAMachineIsAddedByItsPortAndUser(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	// The same machine, by its other port.
	if err := os.Symlink(filepath.Join(m.fleet, "workbox"), filepath.Join(m.fleet, "10.0.0.7:2222")); err != nil {
		t.Fatal(err)
	}
	config := t.TempDir()
	tm := m.openHere(options{w: 120, config: config})
	tm.openList()
	tm.send("a")
	tm.waitFor("add machine")
	tm.send("10.0.0.7:2222\r")
	tm.waitFor(" log in as  ")
	t.Logf("asking for the user:\n%s", tm.screen())
	tm.send("\x15tbooth\r")
	tm.waitFor(" machine name  10.0.0.7")
	tm.send("\x15workbox\r")
	tm.waitBar("  workbox  1 ")
	raw, _ := os.ReadFile(filepath.Join(config, "floe", "machines.json"))
	if !strings.Contains(string(raw), `"address": "tbooth@10.0.0.7:2222"`) {
		t.Errorf("machines.json holds %s", raw)
	}
}

func TestAWrongAddressCanBeCorrected(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.openHere(options{w: 120})
	tm.openList()
	tm.send("a")
	tm.waitFor("add machine")
	tm.send("wrokbox\r")
	tm.waitFor(" log in as  ")
	tm.send("\r")
	tm.waitFor(" machine name  wrokbox")
	tm.send("\x15work\r")
	tm.row("work", "cannot reach")
	tm.waitFor("Could not resolve hostname ")
	t.Logf("cannot reach:\n%s", tm.screen())
	tm.send("e")
	tm.waitFor(" address  wrokbox")
	tm.send("\x15workbox\r")
	tm.row("work", "connected")
	tm.send("\r")
	tm.waitBar("  work  1 ")
	tm.waitPrompts(1)
}

func TestAMachineWithoutTheSameFloeSaysWhatToDo(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, "")
	m.another("oldbox", buildRelease(t, "v1.0.0"))
	tm := m.openHere(options{w: 120, binary: buildRelease(t, "v1.1.0")}, "workbox", "oldbox")
	tm.openList()
	tm.row("workbox", "no floe")
	tm.row("oldbox", "other floe")
	tm.send("j")
	tm.waitFor("floe is not installed there")
	tm.waitFor("enter installs it, after asking")
	t.Logf("no floe:\n%s", tm.screen())
	tm.send("\r")
	tm.waitFor("Install floe v1.1.0 on workbox?")
	tm.send("\x1b")
	tm.row("workbox", "no floe")
	tm.send("j")
	tm.waitFor("floe there is v1.0.0, here v1.1.0")
	tm.waitFor("enter says what to do")
	t.Logf("other floe:\n%s", tm.screen())
	tm.send("\r")
	tm.waitFor("floe did not put it there")
	t.Logf("what to do:\n%s", tm.screen())
	tm.send("\x1b")
	tm.row("oldbox", "other floe")

	m.write("path", filepath.Dir(m.install(buildRelease(t, "v1.1.0"))))
	tm.send("k\r")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
}

func TestSSHAsksOnlyWhenTheUserSelectsTheMachine(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("ask", "")
	tm := m.openHere(options{w: 120}, "workbox")
	tm.says("first")
	tm.openList()
	tm.row("workbox", "needs login")
	if s := tm.screen(); strings.Contains(s, "password: ") {
		t.Errorf("it asked by itself:\n%s", s)
	}
	tm.send("j")
	tm.waitFor("enter logs in")
	t.Logf("needs login:\n%s", tm.screen())
	ask := func() {
		t.Helper()
		tm.waitUntil("a password prompt alone on the screen", func(s string) bool {
			return strings.Contains(s, "password: ") && !strings.Contains(s, " Machines ")
		})
	}
	back := func() {
		t.Helper()
		tm.waitUntil("floe to be back", func(s string) bool {
			return strings.Contains(s, " Machines ") && strings.Contains(s, "first-2") && !strings.Contains(s, "password: ")
		})
	}

	tm.send("\r")
	ask()
	t.Logf("ssh asks:\n%s", tm.screen())
	tm.send("\x1a") // there is no shell to bring it back from ctrl+z
	time.Sleep(time.Second)
	tm.send("\x03")
	back()
	tm.waitFor("the login was not finished")
	t.Logf("given up:\n%s", tm.screen())

	tm.send("\r")
	ask()
	tm.typeLine("guess")
	back()
	tm.waitFor("Permission denied")

	tm.send("\r")
	ask()
	tm.typeLine("secret")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	tm.says("there")

	// The terminal is floe's again: keys one by one, the mouse and its reports.
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.click(10, 10)
	tm.says("left")
	if x, _ := tm.find("left-2"); x > 50 {
		t.Error("the click did not reach floe")
	}
	var alt bool
	tm.Look(func(emu *cvt.Emulator) { alt = emu.IsAltScreen() })
	if !alt {
		t.Error("floe is not on the alternate screen")
	}
	tm.choose(hereName())
	tm.waitFor("first-2")
	tm.prefix("d")
	tm.waitExit()
	tm.waitFor("[detached from session 1]")
}

// A login that took the user's time must not end with someone else's ctrl+c.
func TestGivingUpALoginLeavesOtherConnectionsAlone(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("ask", "")
	second, third := m.another("second", binary), m.another("third", binary)
	second.write("ask", "")
	tm := m.openHere(options{w: 120}, "workbox", "second", "third")
	tm.openList()
	tm.row("third", "connected")
	tm.send("j\r")
	tm.waitFor("password: ")
	tm.typeLine("secret")
	tm.waitBar("  workbox  1 ")
	before := len(m.pids())
	tm.openList()
	tm.send("j\r")
	// The first login is still on the screen above.
	tm.waitUntil("the second password prompt", func(s string) bool { return strings.Count(s, "password:") == 2 })
	tm.send("\x03")
	tm.waitFor("the login was not finished")
	tm.row("workbox", "you are here")
	tm.row("third", "connected")
	if len(m.pids()) != before || len(third.pids()) != 1 {
		t.Errorf("ssh ran again: %v, %v", m.pids(), third.pids())
	}
}

func TestEachMachineKeepsItsOwnPlace(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.another("buildbox", binary)
	tm := m.openHere(options{w: 120}, "workbox", "buildbox")
	names := []string{hereName(), "workbox", "buildbox"}
	bars := []string{"  1   1  ", "  workbox  1   1  ", "  buildbox  1   1  "}
	tm.says("at-0")
	for i := 1; i < 3; i++ {
		tm.openList()
		tm.row(names[i], "connected")
		tm.send("\x1b")
		tm.waitBar(bars[i-1])
		tm.choose(names[i])
		tm.waitBar(bars[i])
		tm.waitPrompts(1)
		tm.says("at-" + string(rune('0'+i)))
	}
	// Scrolled on one, the others are not.
	tm.typeLine("i=0; while [ $i -lt 60 ]; do i=$((i+1)); echo line-$i; done")
	tm.waitFor("line-60")
	tm.send("\x1b[<64;60;10M")
	tm.waitFor("↑ 3")
	for range 2 {
		for i := range 3 {
			tm.choose(names[i])
			tm.waitBar(bars[i])
			if i < 2 {
				tm.says("at-" + string(rune('0'+i)))
			}
			s := tm.screen()
			if strings.Contains(s, "↑ 3") != (i == 2) {
				t.Errorf("on %s:\n%s", names[i], s)
			}
			for j := range 3 {
				if j != i && strings.Contains(s, "at-"+string(rune('0'+j))+"-2") {
					t.Errorf("%s shows what was typed on %s:\n%s", names[i], names[j], s)
				}
			}
		}
	}
	// What was typed right after switching, without a look at the screen.
	tm.choose(names[1])
	tm.waitBar(bars[1])
	tm.says("quick")
	// Windows of the same number are made and closed on one alone.
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.choose(names[0])
	tm.waitBar(bars[0])
	if s := tm.screen(); strings.Contains(s, "2 sh") {
		t.Errorf("a window of workbox is here:\n%s", s)
	}
	// The size follows whichever is shown.
	tm.resize(90, 20)
	tm.waitUntil("the new size", func(string) bool { return strings.HasSuffix(tm.lines()[0], "╮") })
	tm.choose(names[2])
	tm.waitUntil("buildbox in the new size", func(string) bool {
		l := tm.lines()
		return strings.HasPrefix(l[19], bars[2]) && strings.HasSuffix(l[0], "╮") && strings.HasPrefix(l[18], "╰")
	})
}

func TestALostMachineComesBackToTheSameSession(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.mustFloe("new", "-d", "-s", "work")
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox")
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	tm.waitBar("  workbox  work ")
	tm.waitPrompts(1)
	tm.typeLine("while read l; do echo got-$l; done")
	tm.typeLine("one")
	tm.waitFor("got-one")

	m.write("off", "")
	m.signal(syscall.SIGKILL)
	tm.waitFor(" workbox disconnected ")
	tm.waitFor("got-one")
	tm.typeLine("dropped")
	t.Logf("lost:\n%s", tm.screen())
	tm.openList()
	tm.row("workbox", "cannot reach")
	t.Logf("in the list:\n%s", tm.screen())
	tm.send("\x1b")
	tm.waitBar("  workbox disconnected ")

	m.remove("off")
	tm.waitUntil("it to be back", func(s string) bool { return !strings.Contains(s, "disconnected") })
	tm.typeLine("two")
	tm.waitFor("got-two")
	if s := tm.screen(); strings.Contains(s, "dropped") {
		t.Errorf("what was typed meanwhile arrived:\n%s", s)
	}

	// Lost while another is on the screen, and selected at once.
	tm.choose(hereName())
	tm.waitBar("  1   1  ")
	before := len(m.pids())
	m.signal(syscall.SIGKILL)
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	// It seems to be there until floe notices, which takes a moment, and what is
	// typed into that connection is lost.
	tm.waitUntil("another ssh", func(string) bool { return len(m.pids()) > before })
	tm.waitBar("  workbox  work ")
	tm.typeLine("three")
	tm.waitFor("got-three")
	if s := tm.screen(); strings.Contains(s, "got-dropped") {
		t.Errorf("what was typed while it was gone arrived:\n%s", s)
	}

	// Its session is gone by the time it is back.
	m.mustFloe("new", "-d", "-s", "other")
	m.write("off", "")
	m.signal(syscall.SIGKILL)
	tm.waitFor(" workbox disconnected ")
	m.mustFloe("kill-session", "work")
	m.remove("off")
	tm.choose("workbox") // rather than wait
	tm.waitBar("  workbox  other ")
	tm.waitFor("session work is gone from workbox; this is other")
	t.Logf("another session:\n%s", tm.screen())
	tm.waitPrompts(1)
	tm.says("works")
}

func TestAMachineWhoseServerEndsLeavesTheUserHere(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.openHere(options{w: 120}, "workbox")
	tm.says("here")
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	tm.typeLine("exit")
	tm.waitBar("  1   1  ")
	tm.waitFor("floe on workbox ended")
	tm.waitFor("here-2")
	tm.says("still")

	// It can be opened anew.
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	tm.waitBar("  workbox  ")
	tm.waitPrompts(1)
	if s := tm.screen(); strings.Contains(s, " is gone ") {
		t.Errorf("it misses a session that was ended on purpose:\n%s", s)
	}
	// This machine's server is still what floe itself hangs on.
	tm.killServer()
	tm.waitExit()
}

func TestMachinesAreRenamedAndRemoved(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	config := t.TempDir()
	tm := m.openHere(options{w: 120, config: config}, "workbox")
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	tm.waitBar("  workbox  1 ")
	tm.openList()
	tm.send("r")
	tm.waitFor(" rename machine  workbox")
	tm.send("\x15den\r")
	tm.row("den", "you are here")
	tm.send("\x1b")
	tm.waitBar("  den  1 ")

	// A script's change shows too.
	m.machine(config, "rename", "den", "study")
	tm.waitBar("  study  1 ")
	if got := m.machine(config, "list"); !strings.Contains(got, "study  workbox") {
		t.Errorf("floe machine list: %s", got)
	}
	if len(m.pids()) != 1 {
		t.Errorf("a new name made a new connection: %v", m.pids())
	}

	tm.openList()
	tm.send("x")
	tm.waitFor("Remove study from this list?")
	t.Logf("removing:\n%s", tm.screen())
	tm.send("n")
	tm.waitUntil("it to stay", func(s string) bool { return !strings.Contains(s, "Remove study") })
	tm.row("study", "you are here")
	tm.send("x")
	tm.waitFor("Remove study from this list?")
	tm.send("y")
	tm.waitUntil("it to go", func(s string) bool { return strings.Contains(s, " Machines ") && !strings.Contains(s, " study ") })
	tm.send("\x1b")
	tm.waitBar("  1   1  ")
	m.noSSHLeft()
	if _, running := serverRunning(t, m.run); !running {
		t.Error("the server there ended")
	}
}

func TestSavedMachinesConnectWithoutHoldingUpTheStart(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	config := t.TempDir()
	first := m.openHere(options{w: 120, config: config}, "workbox", "me@nowhere")
	first.openList()
	first.row("workbox", "connected")
	first.row("nowhere", "cannot reach")
	first.send("\x1b")
	first.waitBar("  1   1  ")
	first.prefix("d")
	first.waitExit()
	m.noSSHLeft()

	tm := m.openHere(options{w: 120, config: config})
	if last := tm.lines()[29]; !strings.HasPrefix(last, "  1   1  ") {
		t.Errorf("bar = %q", last)
	}
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("\x1b")
	tm.waitBar("  1   1  ")
	if err := syscall.Kill(tm.Process().Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	tm.waitExit()
	m.noSSHLeft()
}

func TestAMachinesFileFloeCannotReadIsToldOfAndKept(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	config := t.TempDir()
	m.machine(config, "add", "workbox")
	path := filepath.Join(config, "floe", "machines.json")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const newer = `{"version": 9, "machines": []}`
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	tm := m.openHere(options{w: 120, config: config})
	tm.waitFor("machines.json is from a newer floe")
	tm.openList()
	tm.send("a")
	tm.waitFor("add machine")
	tm.send("workbox\r")
	tm.waitFor(" log in as  ")
	tm.send("\r")
	tm.waitFor(" machine name  workbox")
	tm.send("\r")
	tm.waitFor("not saving machines until this is fixed")
	if got, _ := os.ReadFile(path); string(got) != newer {
		t.Errorf("the file now holds %s", got)
	}
	tm.send("\x1b")
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	tm.row("workbox", "connected")
}

func TestWithoutSavedMachinesNothingIsConnected(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.openHere(options{})
	if last := tm.lines()[29]; !strings.HasPrefix(last, "  1   1  ") {
		t.Errorf("bar = %q", last)
	}
	tm.prefix("d")
	tm.waitExit()
	if pids := m.pids(); len(pids) != 0 {
		t.Errorf("ssh ran: %v", pids)
	}
}

func TestTheListOfMachinesFitsSmallTerminals(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("ask", "")
	m.another("buildbox", binary)
	tm := m.openHere(options{w: 120}, "workbox", "buildbox", "me@nowhere.example.com")
	for _, size := range [][2]int{{120, 30}, {60, 20}, {40, 14}, {40, 8}, {20, 10}} {
		tm.shrink("1", size[0], size[1])
		tm.prefix("r")
		tm.waitFor("this")
		tm.waitFor("workbox")
		if size[0] >= 40 && size[1] >= 14 {
			tm.row("workbox", "needs login")
			tm.row("buildbox", "connected")
			tm.row("nowhere", "cannot reach")
		}
		for range 3 {
			t.Logf("%dx%d:\n%s", size[0], size[1], tm.screen())
			tm.send("j")
			time.Sleep(100 * time.Millisecond)
		}
		tm.send("a")
		tm.waitUntil("the prompt", func(s string) bool { return !strings.Contains(s, "Machines") })
		t.Logf("%dx%d, adding:\n%s", size[0], size[1], tm.screen())
		tm.send("\x1b")
		tm.waitFor("Machines")
		tm.send("\x1b")
		tm.waitUntil("it to close", func(s string) bool { return !strings.Contains(s, "Machines") })
	}
}

func TestAMachineIsNotOpenedAfterLookingElsewhere(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("ask", "")
	tm := m.openHere(options{w: 120}, "workbox")
	tm.openList()
	tm.row("workbox", "needs login")
	m.remove("ask")
	m.write("off", "")
	tm.send("j\r")
	tm.row("workbox", "cannot reach")
	tm.send("\x1b")
	tm.waitBar("  1   1  ")
	m.remove("off")
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("\x1b")
	tm.waitBar("  1   1  ")
	tm.says("here")
}

func TestClosingTheTerminalWhileSSHAsksEndsFloe(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	m.write("ask", "")
	b := m.another("buildbox", binary)
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		tm := m.openHere(options{w: 120}, "workbox", "buildbox")
		tm.openList()
		tm.row("workbox", "needs login")
		tm.row("buildbox", "connected")
		tm.send("j\r")
		tm.waitFor("password: ")
		if err := syscall.Kill(tm.Process().Pid, sig); err != nil {
			t.Fatal(err)
		}
		tm.waitExit()
		m.noSSHLeft()
		b.noSSHLeft()
	}
}
