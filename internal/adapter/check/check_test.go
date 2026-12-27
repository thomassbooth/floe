package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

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
	for _, tc := range []struct{ command, how, output string }{
		{"true", "", ""},
		{"echo out; echo err >&2; exit 3", "with exit code 3", "out\nerr\n"},
		{"cd /; kill -9 $$", "as a signal ended it: killed", ""},
		{"pwd; echo $GREETING-$FLOE_PANE; exit 1", "with exit code 1", dir + "\nhi-\n"},
		// Nothing to read, and no terminal to ask on.
		{"read x || echo none; (: </dev/tty) 2>/dev/null || echo no terminal; exit 1", "with exit code 1", "none\nno terminal\n"},
		{"echo early; sleep 600 & exit 1", "with exit code 1", "early\n"},
	} {
		r := runner(t, time.Minute)
		r.Start(domain.Check{ID: 7, Command: tc.command, Dir: dir}, []string{"PATH=" + os.Getenv("PATH"), "GREETING=hi", "FLOE_PANE=3"})
		if end := r.wait(t); end.ID != 7 || end.Failure.How != tc.how || end.Failure.Output != tc.output {
			t.Errorf("%s: got %+v", tc.command, end)
		}
	}
	r := runner(t, time.Minute)
	r.Start(domain.Check{ID: 1, Command: "true", Dir: filepath.Join(dir, "gone")}, nil)
	if end := r.wait(t); !strings.HasPrefix(end.Failure.How, "as floe could not run it: ") {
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
	if end := r.wait(t); end.Failure.How != "as it still ran after 2s, so floe ended it" || end.Failure.Output != "begun\n" {
		t.Errorf("got %+v", end)
	}
	wantGone(t, pids)
}
