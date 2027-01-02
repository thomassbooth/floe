package check

import (
	"fmt"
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
		if end := r.wait(t); end.ID != 7 || end.Failure.How != tc.how || end.Failure.Output.ForUser() != tc.output || end.Ran != tc.ran {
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
	if len(out.ForUser()) > 2*maxRaw || !strings.HasPrefix(out.ForUser(), "a line\n") || !strings.HasSuffix(out.ForUser(), "a line\nthe end\n") {
		t.Errorf("%d bytes are kept: %.40q", len(out.ForUser()), out)
	}
}

// hung starts a check that ignores being asked to end, with a child in its own process
// group, and returns both processes.
func hung(t *testing.T, r *Runner) []int {
	t.Helper()
	file, script := filepath.Join(t.TempDir(), "pids"), filepath.Join(t.TempDir(), "script")
	// Unlike bash, dash gives no child a group of its own without a terminal.
	const hang = `trap '' TERM; echo begun; set -m; sleep 600 & echo $$ $! > "$1.new"; mv "$1.new" "$1"; wait; sleep 600`
	if err := os.WriteFile(script, []byte(hang), 0o600); err != nil {
		t.Fatal(err)
	}
	r.Start(domain.Check{ID: 1, Command: "exec bash " + script + " " + file}, nil)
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
		"interrupted": func(r *Runner) {
			r.Interrupt()
			if ends := r.TakeEnded(); len(ends) != 0 {
				t.Errorf("it told of %+v", ends)
			}
			r.Start(domain.Check{ID: 1, Command: "true"}, nil) // the same again
			r.wait(t)
		},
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
	if end := r.wait(t); end.Failure.How != "as it still ran after 2s, so floe ended it" || end.Failure.Output.ForUser() != "begun\n" || end.Ran {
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
			// Moved into place, so that the file is never there without the process in it.
			r.Start(domain.Check{ID: 1, Command: "echo $$ > '" + file + ".new'; mv '" + file + ".new' '" + file + "'; while :; do echo more; sleep 0.01; done"}, nil)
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
			if !strings.HasSuffix(got.How, "floe could not end it") || !strings.HasPrefix(got.Output.ForUser(), "more\n") {
				t.Errorf("got %q and %.20q", got.How, got.Output)
			}
		})
	}
}

func TestAllThatACheckPrintsIsKeptInAFileOfItsOwn(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "checks")
	r := NewRunner(Options{Limit: time.Minute, Dir: dir})
	t.Cleanup(r.Close)
	r.Start(domain.Check{ID: 1, Command: "seq 1 30000; echo oops >&2; exit 3"}, nil)
	end := r.wait(t)
	run := end.Run
	if !run.Exited || run.Code != 3 || run.How != "with exit code 3" || run.Cut || run.Ended.IsZero() || run.Took <= 0 || filepath.Dir(run.Output) != dir {
		t.Fatalf("got %+v", run)
	}
	all, err := os.ReadFile(run.Output)
	if err != nil || int64(len(all)) != run.Printed || !strings.HasPrefix(string(all), "1\n2\n") || !strings.HasSuffix(string(all), "\n30000\noops\n") {
		t.Errorf("%d bytes kept of %d, %v: %.20q", len(all), run.Printed, err, all)
	}
	// What it printed can hold secrets.
	if info, err := os.Stat(run.Output); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v", info.Mode(), err)
	}

	// Each run has its own, also of a check with the same number, and one that passes.
	r.Start(domain.Check{ID: 1, Command: "echo fine"}, nil)
	again := r.wait(t).Run
	if text, _ := os.ReadFile(again.Output); again.Output == run.Output || !again.Passed() || string(text) != "fine\n" {
		t.Errorf("the next run: %+v with %q", again, text)
	}

	// Without a folder a check runs all the same.
	none := runner(t, time.Minute)
	none.Start(domain.Check{ID: 1, Command: "echo fine"}, nil)
	if run := none.wait(t).Run; run.Output != "" || run.Printed != 5 || !run.Passed() {
		t.Errorf("without a folder: %+v", run)
	}
}

func TestOfACheckThatPrintsWithoutEndTheStartAndTheEndAreKept(t *testing.T) {
	t.Parallel()
	r := NewRunner(Options{Limit: time.Minute, Dir: t.TempDir()})
	t.Cleanup(r.Close)
	// Six bytes a line, so 6 MiB.
	r.Start(domain.Check{ID: 1, Command: "echo the start; yes 12345 | head -n 1048576; echo the end"}, nil)
	run := r.wait(t).Run
	all, err := os.ReadFile(run.Output)
	if err != nil {
		t.Fatal(err)
	}
	const printed = 10 + 6<<20 + 8
	note := fmt.Sprintf("\n[floe: the %d bytes that it printed here are not kept]\n", printed-2*keptEnds)
	if !run.Cut || run.Printed != printed || len(all) != 2*keptEnds+len(note) {
		t.Fatalf("%d bytes kept of %+v", len(all), run)
	}
	if text := string(all); !strings.HasPrefix(text, "the start\n12345\n") || !strings.HasSuffix(text, "\n12345\nthe end\n") || text[keptEnds:keptEnds+len(note)] != note {
		t.Errorf("it begins %.30q, ends %.30q and has in between %q", all, all[len(all)-30:], all[keptEnds-10:keptEnds+len(note)+10])
	}
}

func TestWhatCannotBeKeptDoesNotFailACheck(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "taken")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRunner(Options{Limit: time.Minute, Dir: file})
	t.Cleanup(r.Close)
	r.Start(domain.Check{ID: 1, Command: "echo fine"}, nil)
	if end := r.wait(t); end.Failure.Failed() || end.Run.Output != "" || !end.Run.Passed() {
		t.Errorf("got %+v", end)
	}
}

func TestACheckAndWhatItStartsGiveWay(t *testing.T) {
	t.Parallel()
	own, err := exec.Command("ps", "-o", "nice=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Fatal(err)
	}
	base, err := strconv.Atoi(strings.TrimSpace(string(own)))
	if err != nil {
		t.Fatal(err)
	}
	r := runner(t, time.Minute)
	r.Start(domain.Check{ID: 1, Command: "ps -o nice= -p $$; sh -c 'ps -o nice= -p $$; true'; exit 1", Dir: t.TempDir()}, nil)
	got := strings.Fields(r.wait(t).Failure.Output.ForUser())
	// Linux goes up to 19 and macOS to 20, which a suite that is niced itself can come to.
	least := strconv.Itoa(min(base+niceness, 19))
	if len(got) != 2 || got[0] != got[1] || got[0] != least && got[0] != "20" {
		t.Errorf("they are niced by %q, want %s", got, least)
	}
}

// A check that was to be in a sandbox is run as the command of the sandbox that it is
// given, and never by a shell of floe's own: without that command, it does not run at all.
func TestACheckForASandboxIsNeverRunByFloesOwnShell(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	for name, c := range map[string]domain.Check{
		"with no way in":     {ID: 1, Command: "touch " + ran, Dir: dir, Sandbox: true},
		"refused with a why": {ID: 1, Command: "touch " + ran, Dir: dir, Sandbox: true, Refused: "fsb is not installed"},
	} {
		r := runner(t, time.Minute)
		r.Start(c, nil)
		end := r.wait(t)
		if !strings.HasPrefix(end.Failure.How, "as floe could not run it in a sandbox: ") || end.Ran || !end.Run.Sandbox {
			t.Errorf("%s: %+v", name, end)
		}
		if c.Refused != "" && !strings.Contains(end.Failure.How, c.Refused) {
			t.Errorf("%s: it does not say why: %q", name, end.Failure.How)
		}
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("%s: the command ran outside", name)
		}
	}
	// With one, that is what runs, and the receipt says where.
	r := runner(t, time.Minute)
	r.Start(domain.Check{ID: 2, Command: "touch " + ran, Dir: dir, Sandbox: true, Args: []string{"/bin/sh", "-c", "echo boxed; exit 4"}}, nil)
	end := r.wait(t)
	if end.Failure.How != "with exit code 4" || end.Failure.Output.ForUser() != "boxed\n" || !end.Run.Sandbox || !strings.Contains(end.Run.Verdict(), "in a sandbox") {
		t.Errorf("got %+v, which reads %q", end, end.Run.Verdict())
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the command ran outside as well")
	}
}
