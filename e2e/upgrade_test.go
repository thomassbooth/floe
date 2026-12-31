package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// builds holds the floes built by buildFloe, for every test to share.
var builds struct {
	sync.Mutex
	paths map[string]string
}

// buildRelease builds floe as a release of its own.
func buildRelease(t *testing.T, version string) string {
	t.Helper()
	return buildFloe(t, "floe-"+version, "-X main.version="+version)
}

// buildStranger builds a release that cannot read what another one hands over.
func buildStranger(t *testing.T, version string) string {
	t.Helper()
	return buildFloe(t, "floe-stranger-"+version, "-X main.version="+version, "-tags", "stranger")
}

// buildFloe builds floe with flags for the linker, and others, as name.
func buildFloe(t *testing.T, name, ldflags string, flags ...string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e tests are slow")
	}
	builds.Lock()
	defer builds.Unlock()
	if path, ok := builds.paths[name]; ok {
		return path
	}
	path := filepath.Join(filepath.Dir(binary), name)
	args := slices.Concat([]string{"build", "-ldflags", ldflags, "-o", path}, flags, []string{"../cmd/floe"})
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v: %s", name, err, out)
	}
	// So that no test waits for macOS to scan it.
	if out, err := exec.Command(path, "version").CombinedOutput(); err != nil {
		t.Fatalf("run %s: %v: %s", name, err, out)
	}
	if builds.paths == nil {
		builds.paths = make(map[string]string)
	}
	builds.paths[name] = path
	return path
}

// upgraded is an old release's server that nobody shows, and what starts the
// new release on it.
type upgraded struct {
	t       *testing.T
	old     *term
	options options
}

// beforeUpgrade runs use in the old release and detaches.
func beforeUpgrade(t *testing.T, use func(*term)) upgraded {
	t.Helper()
	o := options{w: 100, h: 30, state: t.TempDir(), runtime: runtimeDir(t), binary: buildRelease(t, "v1.0.0")}
	old := launchWith(t, o)
	old.waitPrompts(1)
	use(old)
	old.prefix("d")
	old.waitExit()
	o.binary = buildRelease(t, "v1.1.0")
	return upgraded{t: t, old: old, options: o}
}

func (u upgraded) pid() int { return serverPID(u.t, u.options.runtime) }

func (u upgraded) log() string {
	u.t.Helper()
	raw, err := os.ReadFile(filepath.Join(u.options.state, "floe", "server.log"))
	if err != nil {
		u.t.Fatal(err)
	}
	return string(raw)
}

// ticks reads the window that counts, and fails unless it did so from 1 on without a gap.
// It returns how far that is.
func (u upgraded) ticks(binary, target string) int {
	u.t.Helper()
	cmd := exec.Command(binary, "read", "-t", target, "--scrollback")
	cmd.Env = u.old.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		u.t.Fatalf("read the counter: %v: %s", err, out)
	}
	n := 0
	for line := range strings.Lines(string(out)) {
		var got int
		if _, err := fmt.Sscanf(line, "tick-%d", &got); err != nil {
			continue
		}
		if n++; got != n {
			u.t.Fatalf("line %d of the counter says %q", n, line)
		}
	}
	return n
}

func TestAnUpgradeKeepsWhatRuns(t *testing.T) {
	t.Parallel()
	full := filepath.Join(t.TempDir(), "full")
	writeProgram(t, full, `stty raw -echo
printf '\033[?1049h\033[2J\033[3;5Hdrawn once'
key=$(dd bs=1 count=1 2>/dev/null)
printf '\033[5;5Hgot %s' "$key"
sleep 1000`)
	u := beforeUpgrade(t, func(tm *term) {
		tm.typeLine("kept=value-$((40+2))")
		tm.prefix("|")
		tm.waitPrompts(2)
		tm.typeLine("clear; i=0; while :; do i=$((i+1)); echo tick-$i; sleep 0.02; done")
		tm.waitFor("tick-20")
		tm.prefix("|")
		tm.waitPrompts(2) // the third counts
		tm.typeLine(full)
		tm.waitFor("drawn once")
	})
	pid, before := u.pid(), u.ticks(buildRelease(t, "v1.0.0"), "1:2")

	tm := launchWith(t, u.options)
	tm.waitFor("drawn once")
	if u.pid() != pid || !strings.Contains(u.log(), "taking over from floe v1.0.0") {
		t.Fatalf("the server was not handed over:\n%s", u.log())
	}
	tm.send("x")
	tm.waitFor("got x")
	tm.waitUntil("the counter going on", func(string) bool { return u.ticks(u.options.binary, "1:2") > before+20 })

	tm.click(20, 15)
	tm.typeLine(`echo "$kept"; "$FLOE_BIN" version`)
	tm.waitFor("value-42")
	tm.waitFor("floe v1.1.0")
	// The new server hears when a program ends, and starts others.
	tm.typeLine("exit")
	tm.waitUntil("the window closing", func(s string) bool { return !strings.Contains(s, "value-42") })
	tm.prefix("|")
	tm.waitPrompts(1)
}

// The agent asks by a floe that it runs for as long as itself, which is of the old release.
func TestAgentsAndTheirJobGoOnOverAnUpgrade(t *testing.T) {
	t.Parallel()
	var id, agents, tasks string
	u := beforeUpgrade(t, func(tm *term) {
		tm.leadsAsker(unechoedAgent(t), "input")
		id = tm.toldQuestion()
		// It rests after each line of what it is told, so only the last one counts.
		tm.waitUntil("the leader to rest without an answer", func(string) bool {
			return strings.Contains(tm.read("1:1"), "got: Answer what is settled") &&
				strings.Contains(tm.agentStatus("1:1"), "idle") && strings.Contains(tm.mustFloe("task", "list"), "needs you")
		})
		agents, tasks = tm.mustFloe("agent", "list", "--json"), tm.mustFloe("task", "list", "--json")
	})
	pid := u.pid()

	tm := launchWith(t, u.options)
	tm.waitFor("1 needs you")
	if u.pid() != pid {
		t.Fatalf("the server was not handed over:\n%s", u.log())
	}
	if now := tm.mustFloe("agent", "list", "--json"); now != agents {
		t.Errorf("the agents are\n%s\nand were\n%s", now, agents)
	}
	if now := tm.mustFloe("task", "list", "--json"); now != tasks {
		t.Errorf("the tasks are\n%s\nand were\n%s", now, tasks)
	}
	if r := tm.answers(func() ran { return tm.floeIn(1, "agent", "answer", "1:2", "--id", id, "2") }); r.code != 0 {
		t.Fatalf("answer: %+v\n%s", r, u.log())
	}
	if out := tm.mustFloe("task", "wait", "api", "--timeout", patienceFlag); out != "went with 2\n" {
		t.Errorf("reported %q", out)
	}
	tm.waitUntil("the agent to rest", func(string) bool { return strings.Contains(tm.agentStatus("1:2"), "done") })
	tm.waitUntil("the leader to hear of it", func(string) bool { return strings.Contains(tm.read("1:1"), "went with 2") })
	if n := strings.Count(tm.read("1:2"), "told: "); n != 1 {
		t.Errorf("the agent was given its task %d times", n)
	}
	if out := tm.read("1:1"); strings.Contains(out, "restarted") {
		t.Errorf("the leader was told of a restart:\n%s", out)
	}
}

// The question is for when the new release cannot take over what runs.
func TestANewReleaseAsksBeforeItStopsPrograms(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ command, shows string }{
		"in front":          {"sleep 1000", "1:1  sleep"},
		"in the background": {"sleep 1000 & echo started", "1:1  sleep in the background"},
	} {
		t.Run(name, func(t *testing.T) {
			u := beforeUpgrade(t, func(tm *term) {
				tm.typeLine(tt.command)
				if strings.Contains(tt.command, "&") {
					tm.waitFor("\n│started")
				} else {
					tm.waitFor(" 1 sleep ")
				}
			})
			u.options.binary = buildStranger(t, "v1.1.0")
			before := u.pid()

			tm := launchWith(t, u.options)
			tm.waitFor("Restart it now? [y/N]")
			if s := tm.screen(); !strings.Contains(s, tt.shows) || !strings.Contains(s, "is floe v1.0.0, but this is floe v1.1.0") {
				t.Errorf("it does not say what stops:\n%s", s)
			}
			if log := u.log(); !strings.Contains(log, "not handed over") || !strings.Contains(log, "unknown version") {
				t.Errorf("the log does not say why:\n%s", log)
			}
			tm.typeLine("")
			tm.waitFor("left as it is")
			tm.waitExit()
			if u.pid() != before {
				t.Fatal("the server was replaced without a yes")
			}

			tm = launchWith(t, u.options)
			tm.waitFor("Restart it now? [y/N]")
			tm.typeLine("y")
			tm.waitFor(" 1 sh ")
			if u.pid() == before {
				t.Error("the old server still runs")
			}
		})
	}
}

// It does so with its programs and in the terminals that show them.
func TestTheOldServerGoesOnIfTheNewReleaseCannotTakeOver(t *testing.T) {
	t.Parallel()
	o := options{w: 100, h: 30, state: t.TempDir(), runtime: runtimeDir(t), binary: buildRelease(t, "v1.0.0")}
	old := launchWith(t, o)
	old.waitPrompts(1)
	old.typeLine("kept=value-$((40+2))")
	o.binary = buildStranger(t, "v1.1.0")
	tm := launchWith(t, o)
	tm.waitFor("1  open in a terminal")
	tm.typeLine("n")
	tm.waitExit()
	old.typeLine(`echo "still $kept"`)
	old.waitFor("still value-42")
}

func TestOnlySomeoneWithANewerReleaseReplacesTheServer(t *testing.T) {
	t.Parallel()
	u := beforeUpgrade(t, func(*term) {})
	before := u.pid()
	refused := func(binary string, args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Env = u.old.env
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "floe kill-server") {
			t.Errorf("%v: got %v: %s", args, err, out)
		}
		if u.pid() != before {
			t.Fatalf("%v replaced the server", args)
		}
	}
	refused(buildRelease(t, "v1.1.0"), "ls")
	refused(buildRelease(t, "v1.1.0"), "new", "-d")
	refused(buildRelease(t, "v0.9.0"))
	refused(binary)
}

// Files that floe could not read, and so refuses to save over, are still there after an
// upgrade.
func TestAnUpgradeKeepsFilesThatCouldNotBeRead(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	o := options{w: 200, h: 30, state: t.TempDir(), runtime: runtimeDir(t), binary: buildRelease(t, "v1.0.0")}
	dir := filepath.Join(o.state, "floe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const precious = "precious"
	files := []string{filepath.Join(dir, "sessions.json"), filepath.Join(dir, "jobs.json")}
	for _, path := range files {
		if err := os.WriteFile(path, []byte(precious), 0); err != nil {
			t.Fatal(err)
		}
	}
	old := launchWith(t, o)
	old.waitPrompts(1)
	old.typeLine(fakeAgent(t))
	old.waitFor("fake agent ready")
	give := exec.Command(o.binary, "task", "give", "1:1", "Add the endpoint", "--name", "api")
	give.Env = old.env
	if out, err := give.CombinedOutput(); err != nil {
		t.Fatalf("give a task: %v: %s", err, out)
	}
	old.waitFor("got: ")
	u := upgraded{t: t, old: old, options: o}
	pid := u.pid()
	old.prefix("d")
	old.waitExit()

	u.options.binary = buildRelease(t, "v1.1.0")
	tm := launchWith(t, u.options)
	tm.waitFor("got: ")
	tm.prefix("|")
	tm.waitPrompts(1)
	tm.waitUntil("the new server trying to save", func(string) bool {
		_, since, taken := strings.Cut(u.log(), "taking over from floe v1.0.0")
		return taken && strings.Contains(since, "sessions not saved") && strings.Contains(since, "jobs not saved") || !preserved(files, precious)
	})
	if u.pid() != pid {
		t.Fatal("the server was not handed over")
	}
	if !preserved(files, precious) {
		t.Error("what could not be read was saved over")
	}
}

// preserved reports whether files that may not be read still hold only text.
func preserved(files []string, text string) bool {
	return !slices.ContainsFunc(files, func(path string) bool {
		info, err := os.Stat(path)
		return err != nil || info.Mode().Perm() != 0 || info.Size() != int64(len(text))
	})
}
