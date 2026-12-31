package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/drive"
)

// from returns floe as started with another runtime directory, which on a Mac is what
// another $TMPDIR comes to, and the directory.
func (tm *term) from(runtime string) *term {
	return &term{t: tm.t, env: append(append([]string{}, tm.env...), "FLOE_RUNTIME_DIR="+runtime)}
}

func TestFloeFindsItsServerFromAnotherRuntimeDirectory(t *testing.T) {
	t.Parallel()
	state, runtime, other := t.TempDir(), runtimeDir(t), runtimeDir(t)
	a := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	a.waitPrompts(1)
	a.typeLine("echo made-$((6*7))")
	a.waitFor("made-42")

	b := launchWith(t, options{w: 100, h: 30, state: state, runtime: other})
	b.waitFor("made-42")
	b.mustFloe("new-window", "--name", "from-there")
	a.waitFor("from-there")

	// What another machine reaches over ssh, where both directories can be others.
	far := runtimeDir(t)
	bridge := exec.Command(binary, "bridge")
	bridge.Env = a.from(far).env
	t.Cleanup(func() { stopServer(t, bridge.Env, far) })
	if out, err := bridge.CombinedOutput(); err != nil {
		t.Fatalf("floe bridge: %v: %s", err, out)
	}

	for _, dir := range []string{other, far} {
		if pid, running := serverRunning(t, dir); running {
			t.Errorf("a second server, process %d, uses the same sessions", pid)
		}
	}
	b.killServer()
	a.waitExit()
	b.waitExit()
	if pid, running := serverRunning(t, runtime); running {
		t.Errorf("kill-server returned before process %d ended", pid)
	}
	saved := readFile(t, filepath.Join(state, "floe", "sessions.json"))
	if !strings.Contains(saved, "from-there") {
		t.Errorf("the window is not saved:\n%s", saved)
	}
}

func TestFloesStartedAtOnceInOtherRuntimeDirectoriesShareAServer(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 100, h: 30, args: []string{"version"}})
	tm.waitExit()
	const starts = 6
	var all sync.WaitGroup
	for i := range starts {
		runtime := runtimeDir(t)
		at := tm.from(runtime)
		t.Cleanup(func() { stopServer(t, at.env, runtime) })
		all.Go(func() {
			if r := at.floe("", "new", "-d", "-s", fmt.Sprintf("made-%d", i)); r.code != 0 {
				t.Errorf("floe new: %s", r.stderr)
			}
		})
	}
	all.Wait()
	out := tm.mustFloe("ls")
	for i := range starts {
		if name := fmt.Sprintf("made-%d", i); !strings.Contains(out, name) {
			t.Errorf("%s was made on another server:\n%s", name, out)
		}
	}
}

func TestFloeDoesNotGoToAnotherFloeWhereItsLastServerWas(t *testing.T) {
	t.Parallel()
	state, runtime, elsewhere := t.TempDir(), runtimeDir(t), runtimeDir(t)
	start := func(state, runtime, session string) *term {
		tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime, args: []string{"new", "-d", "-s", session}})
		tm.waitExit()
		tm.mustFloe("ls")
		return tm
	}
	start(state, runtime, "mine").killServer()
	other := start(t.TempDir(), runtime, "not-mine")

	again := start(state, elsewhere, "later")
	if out := again.mustFloe("ls"); strings.Contains(out, "not-mine") || !strings.Contains(out, "mine") {
		t.Errorf("floe is on the server of another state directory:\n%s", out)
	}
	if out := other.mustFloe("ls"); strings.Contains(out, "later") {
		t.Errorf("the session was made on the server of another state directory:\n%s", out)
	}
}

// macOS removes old files below $TMPDIR, also those of a server that runs.
func TestAServerWhoseSocketIsGoneCanStillBeStopped(t *testing.T) {
	t.Parallel()
	runtime := runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, runtime: runtime, args: []string{"new", "-d", "-s", "mine"}})
	tm.waitExit()
	pid := serverPID(t, runtime)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err := os.RemoveAll(filepath.Join(runtime, "floe")); err != nil {
		t.Fatal(err)
	}
	// As floe starts one when it finds none, without the ten seconds it then tries for.
	second := exec.Command(binary, "server")
	second.Env = tm.env
	if out, err := second.CombinedOutput(); err != nil {
		t.Fatalf("floe server: %v: %s", err, out)
	}

	tm.killServer()
	if !drive.WaitEnded(pid, 5*time.Second) {
		t.Errorf("kill-server did not stop the server, process %d", pid)
	}
	tm.mustFloe("new", "-d", "-s", "after")
}
