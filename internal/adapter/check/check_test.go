package check

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// childEnv has the test binary start a program in a session of its own, write its
// process to the file named there and wait for it.
const childEnv = "CHECK_TEST_CHILD"

func TestMain(m *testing.M) {
	file := os.Getenv(childEnv)
	if file == "" {
		os.Exit(m.Run())
	}
	cmd := exec.Command("sleep", "600")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		panic(err)
	}
	if err := os.WriteFile(file+".new", []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600); err != nil {
		panic(err)
	}
	if err := os.Rename(file+".new", file); err != nil {
		panic(err)
	}
	_ = cmd.Wait()
}

func runner(t *testing.T, limit time.Duration) *Runner {
	t.Helper()
	r := NewRunner(Options{Unset: []string{"FLOE_PANE"}, Limit: limit})
	t.Cleanup(r.Close)
	return r
}

func (r *Runner) wait(t *testing.T) domain.CheckEnd {
	t.Helper()
	select {
	case <-r.Ended():
		return r.TakeEnded()[0]
	case <-time.After(20 * time.Second):
		t.Fatal("the check did not end")
	}
	return domain.CheckEnd{}
}

func TestWhatComesOfACheck(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		command, how, output string
		// ran is whether it said itself how it went.
		ran bool
	}{
		{"true", "", "", true},
		{"echo out; echo err >&2; exit 3", "with exit code 3", "out\nerr\n", true},
		{"cd /; kill -9 $$", "as a signal ended it: killed", "", false},
		{"pwd; echo $GREETING-$FLOE_PANE; exit 1", "with exit code 1", dir + "\nhi-\n", true},
		// Nothing to read, and no terminal to ask on.
		{"read x || echo none; (: </dev/tty) 2>/dev/null || echo no terminal; exit 1", "with exit code 1", "none\nno terminal\n", true},
		{"echo early; sleep 600 & exit 1", "with exit code 1", "early\n", true},
	} {
		r := runner(t, time.Minute)
		r.Start(domain.Check{ID: 7, Command: tc.command, Dir: dir}, []string{"PATH=" + os.Getenv("PATH"), "GREETING=hi", "FLOE_PANE=3"})
		if end := r.wait(t); end.ID != 7 || end.Failure.How != tc.how || end.Failure.Output != tc.output || end.Ran != tc.ran {
			t.Errorf("%s: got %+v", tc.command, end)
		}
	}
	r := runner(t, time.Minute)
	r.Start(domain.Check{ID: 1, Command: "true", Dir: filepath.Join(dir, "gone")}, nil)
	if end := r.wait(t); !strings.HasPrefix(end.Failure.How, "as floe could not run it: ") || end.Ran {
		t.Errorf("without its folder: %+v", end)
	}
}

func TestOnlyTheEndOfLongOutputIsKept(t *testing.T) {
	t.Parallel()
	r := runner(t, time.Minute)
	r.Start(domain.Check{ID: 1, Command: "yes 'a line' | head -n 1000000; echo the end; exit 1"}, nil)
	out := r.wait(t).Failure.Output
	if len(out) > 2*maxRaw || !strings.HasPrefix(out, "a line\n") || !strings.HasSuffix(out, "a line\nthe end\n") {
		t.Errorf("%d bytes are kept: %.40q", len(out), out)
	}
}

// hung starts a check that ignores being asked to end, with a child in its own process
// group, and returns both processes.
func hung(t *testing.T, r *Runner) []int {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pids")
	r.Start(domain.Check{ID: 1, Command: `trap '' TERM; echo begun; set -m; sleep 600 & echo $$ $! > ` + file + `.new; mv ` + file + `.new ` + file + `; wait; sleep 600`}, nil)
	return pidsIn(t, file)
}

func pidsIn(t *testing.T, file string) []int {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if text, err := os.ReadFile(file); err == nil {
			var pids []int
			for _, f := range strings.Fields(string(text)) {
				pid, err := strconv.Atoi(f)
				if err != nil {
					t.Fatal(err)
				}
				pids = append(pids, pid)
			}
			return pids
		}
	}
	t.Fatal("the check did not begin")
	return nil
}

func wantGone(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		// Whoever inherits a child may take a moment to reap it.
		for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("process %d is still there", pid)
				break
			}
		}
	}
}

func TestACheckIsEndedWithAllThatItStarted(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*Runner){
		"stopped": func(r *Runner) { r.Stop(1); r.wait(t) },
		"closed":  func(r *Runner) { r.Close() },
	} {
		r := runner(t, time.Minute)
		pids := hung(t, r)
		if len(pids) != 2 {
			t.Fatalf("%s: got %v", name, pids)
		}
		end(r)
		wantGone(t, pids)
	}
}

func TestACheckThatTakesTooLongIsEnded(t *testing.T) {
	t.Parallel()
	r := runner(t, 2*time.Second)
	pids := hung(t, r)
	if end := r.wait(t); end.Failure.How != "as it still ran after 2s, so floe ended it" || end.Failure.Output != "begun\n" || end.Ran {
		t.Errorf("got %+v", end)
	}
	wantGone(t, pids)
}

func TestAChildWithASessionOfItsOwnIsEndedToo(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for name, limit := range map[string]time.Duration{"stopped": time.Minute, "too long": 2 * time.Second} {
		file := filepath.Join(t.TempDir(), "pid")
		r := runner(t, limit)
		r.Start(domain.Check{ID: 1, Command: childEnv + "='" + file + "' '" + exe + "'; true"}, nil)
		pids := pidsIn(t, file)
		t.Cleanup(func() { _ = syscall.Kill(pids[0], syscall.SIGKILL) })
		if name == "stopped" {
			r.Stop(1)
		}
		r.wait(t)
		if syscall.Kill(pids[0], 0) == nil {
			t.Errorf("%s: process %d is still there", name, pids[0])
		}
	}
}

// As with sudo: what runs as another user cannot be signalled.
func TestACheckThatFloeMayNotEndHoldsNothingUp(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*Runner){
		"too long": func(*Runner) {},
		"stopped":  func(r *Runner) { r.Stop(1) },
		"closed":   func(r *Runner) { r.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			limit := time.Minute
			if name == "too long" {
				limit = time.Second
			}
			r := NewRunner(Options{Limit: limit})
			r.kill = func(int, syscall.Signal) error { return syscall.EPERM }
			file := filepath.Join(t.TempDir(), "pid")
			r.Start(domain.Check{ID: 1, Command: "echo $$ > '" + file + "'; while :; do echo more; sleep 0.01; done"}, nil)
			pids := pidsIn(t, file)
			t.Cleanup(func() { _ = syscall.Kill(-pids[0], syscall.SIGKILL) })
			ended := make(chan struct{})
			go func() { end(r); <-r.Ended(); close(ended) }()
			select {
			case <-ended:
			case <-time.After(9 * time.Second): // floe kill-server waits for ten
				t.Fatal("it is still waited for")
			}
			got := r.TakeEnded()[0].Failure
			if !strings.HasSuffix(got.How, "floe could not end it") || !strings.HasPrefix(got.Output, "more\n") {
				t.Errorf("got %q and %.20q", got.How, got.Output)
			}
		})
	}
}
