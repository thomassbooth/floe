package e2e

import (
	"os/exec"
	"path/filepath"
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

// buildFloe builds floe with flags for the linker, as name.
func buildFloe(t *testing.T, name, ldflags string) string {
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
	if out, err := exec.Command("go", "build", "-ldflags", ldflags, "-o", path, "../cmd/floe").CombinedOutput(); err != nil {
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

func TestANewReleaseReplacesAnIdleServer(t *testing.T) {
	t.Parallel()
	u := beforeUpgrade(t, func(tm *term) {
		tm.prefix("|")
		tm.waitPrompts(2)
	})
	before := u.pid()
	tm := launchWith(t, u.options)
	tm.waitFor(" 1 sh ")
	tm.waitFor(" 2 sh ")
	if u.pid() == before {
		t.Error("the old server still runs")
	}
}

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
			before := u.pid()

			tm := launchWith(t, u.options)
			tm.waitFor("Restart it now? [y/N]")
			if s := tm.screen(); !strings.Contains(s, tt.shows) || !strings.Contains(s, "is floe v1.0.0, but this is floe v1.1.0") {
				t.Errorf("it does not say what stops:\n%s", s)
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

func TestANewReleaseAsksWhileAnotherTerminalShowsASession(t *testing.T) {
	t.Parallel()
	o := options{w: 100, h: 30, runtime: runtimeDir(t), binary: buildRelease(t, "v1.0.0")}
	old := launchWith(t, o)
	old.waitPrompts(1)
	o.binary = buildRelease(t, "v1.1.0")
	tm := launchWith(t, o)
	tm.waitFor("1  open in a terminal")
	tm.typeLine("n")
	tm.waitExit()
	old.typeLine("echo still-$((1+1))")
	old.waitFor("still-2")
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
