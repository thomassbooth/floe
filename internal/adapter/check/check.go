// Package check runs the shell commands that tasks and jobs have to pass.
package check

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

const (
	// niceness is how far checks, and all that they start, give way to other programs.
	niceness = 15
	// killGrace is how long what a check started has to end by itself once told to.
	killGrace = 2 * time.Second
	// killPoll is how often to look whether it has.
	killPoll = 20 * time.Millisecond
	// exitGrace is how long after the last kill a check may take to exit. One that floe may
	// not signal, as with sudo, or that hangs in the system would be waited for for good.
	exitGrace = 2 * time.Second
	// drainGrace is for the last of the output, which a program that left the check's
	// session can hold open for good.
	drainGrace = 500 * time.Millisecond
	// maxRaw is far more than is kept, as much of it can be what draws progress.
	maxRaw = 256 << 10
	// keptEnds is how much of the start, and of the end, of what a check prints goes to its
	// file, so that one which prints without end cannot fill the disk.
	keptEnds = 1 << 20
)

// Options configures a Runner.
type Options struct {
	// Unset names variables that checks do not get, whatever environment they are given.
	Unset []string
	// Limit is how long a check may run.
	Limit time.Duration
	// Dir is the folder that gets a file for each run, with all that it printed, or "" to
	// keep none.
	Dir string
}

// Runner implements service.CheckRunner.
type Runner struct {
	opts  Options
	ended *queue.Unbounded[domain.CheckEnd]
	// kill is syscall.Kill, but in tests of what floe may not end.
	kill func(pid int, sig syscall.Signal) error

	mu      sync.Mutex
	stops   map[domain.CheckID]chan struct{}
	closed  bool
	running sync.WaitGroup
}

// NewRunner returns a runner; Close ends what it runs.
func NewRunner(opts Options) *Runner {
	return &Runner{opts: opts, kill: syscall.Kill, ended: queue.New[domain.CheckEnd](), stops: make(map[domain.CheckID]chan struct{})}
}

// Start implements service.CheckRunner.
func (r *Runner) Start(c domain.Check, env []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	stop := make(chan struct{})
	r.stops[c.ID] = stop
	r.running.Go(func() {
		began := time.Now()
		out := keep(r.opts.Dir, began)
		failure, ran, code := r.run(c, env, stop, out)
		run := domain.CheckRun{Ended: time.Now(), Took: time.Since(began), Exited: ran, Code: code, How: failure.How, Sandbox: c.Sandbox}
		run.Output, run.Printed, run.Cut = out.close()
		r.mu.Lock()
		delete(r.stops, c.ID)
		r.mu.Unlock()
		r.ended.Push(domain.CheckEnd{ID: c.ID, Failure: failure, Ran: ran, Run: run})
	})
}

// Stop implements service.CheckRunner.
func (r *Runner) Stop(id domain.CheckID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stop(id)
}

func (r *Runner) stop(id domain.CheckID) {
	if stop, ok := r.stops[id]; ok {
		delete(r.stops, id)
		close(stop)
	}
}

// Ended implements service.CheckRunner.
func (r *Runner) Ended() <-chan struct{} { return r.ended.Ready() }

// TakeEnded implements service.CheckRunner.
func (r *Runner) TakeEnded() []domain.CheckEnd { return r.ended.Drain() }

// Interrupt implements service.CheckRunner.
func (r *Runner) Interrupt() {
	r.mu.Lock()
	for id := range r.stops {
		r.stop(id)
	}
	r.mu.Unlock()
	r.running.Wait()
	r.ended.Drain()
	select {
	case <-r.ended.Ready():
	default:
	}
}

// Close ends all checks and waits until they have.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	for id := range r.stops {
		r.stop(id)
	}
	r.mu.Unlock()
	r.running.Wait()
}

// run reports with ran whether the check came to its end by itself, with the exit code. All
// that it prints goes to all.
func (r *Runner) run(c domain.Check, env []string, stop <-chan struct{}, all io.Writer) (failure domain.CheckFailure, ran bool, code int) {
	cannot := func(err error) (domain.CheckFailure, bool, int) {
		return domain.CheckFailure{How: fmt.Sprintf("as floe could not run it: %v", err)}, false, 0
	}
	// One that was to be in a sandbox is never run by a shell of floe's own.
	args := []string{"/bin/sh", "-c", c.Command}
	if c.Sandbox {
		if args = c.Args; len(args) == 0 {
			return domain.CheckFailure{How: "as floe could not run it in a sandbox: " + cmp.Or(c.Refused, "nobody said how to start it there")}, false, 0
		}
	}
	out, in, err := os.Pipe()
	if err != nil {
		return cannot(err)
	}
	defer out.Close()
	// The shell takes the place of nice in the same process, so that the check never runs at
	// normal priority, and how it ends is still told of the shell.
	cmd := exec.Command("nice", append([]string{"-n", strconv.Itoa(niceness)}, args...)...)
	cmd.Dir = c.Dir
	cmd.Env = r.environ(env, c.Dir)
	cmd.Stdout, cmd.Stderr = in, in
	// A session of its own has no terminal, and what the check starts can be found by
	// it, also in process groups of their own.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	in.Close()
	if err != nil {
		return cannot(err)
	}

	// It has its ID at least until it is waited for.
	leader, _ := process.Of(cmd.Process.Pid)
	var end tail
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(io.MultiWriter(&end, all), out)
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	limit := time.NewTimer(r.opts.Limit)
	defer limit.Stop()

	how := ""
	select {
	case err = <-exited:
		how, ran, code = failed(err)
		// What it left running is part of it, and is not to go on unseen.
		r.end(cmd, leader)
	case <-stop:
		how = "as floe ended it"
		if !r.end(cmd, leader) || !exits(exited) {
			how = "as floe could not end it"
		}
	case <-limit.C:
		how = fmt.Sprintf("as it still ran after %s, so floe ended it", spoken(r.opts.Limit))
		if !r.end(cmd, leader) || !exits(exited) {
			how = fmt.Sprintf("as it still ran after %s, and floe could not end it", spoken(r.opts.Limit))
		}
	}
	select {
	case <-drained:
	case <-time.After(drainGrace):
		// This ends the copying, so that nothing writes to end while it is read.
		out.Close()
		<-drained
	}
	if how == "" {
		return domain.CheckFailure{}, ran, code
	}
	return domain.CheckFailure{How: how, Output: heard.Outside(end.String())}, ran, code
}

// exits reports whether a check that was ended exits in time.
func exits(exited <-chan error) bool {
	select {
	case <-exited:
		return true
	case <-time.After(exitGrace):
		return false
	}
}

// environ is env, or the server's own if there is none, without what says that a
// program is in a window of floe.
func (r *Runner) environ(env []string, dir string) []string {
	if len(env) == 0 {
		env = os.Environ()
	}
	out := slices.DeleteFunc(slices.Clone(env), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(r.opts.Unset, name)
	})
	if dir != "" {
		out = append(out, "PWD="+dir)
	}
	return out
}

// failed says how a check that has exited failed, if it did, and whether it said so itself,
// with its exit code.
func failed(err error) (how string, ran bool, code int) {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return "", true, 0
	case !errors.As(err, &exit):
		return fmt.Sprintf("as floe lost track of it: %v", err), false, 0
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return fmt.Sprintf("as a signal ended it: %s", status.Signal()), false, 0
	}
	return fmt.Sprintf("with exit code %d", exit.ExitCode()), true, exit.ExitCode()
}

func spoken(d time.Duration) string {
	if d < time.Minute {
		return d.String()
	}
	return fmt.Sprintf("%d minutes", int(d.Minutes()))
}

// end ends a check with all that belongs to it, and reports whether that worked. It
// takes a few seconds at most.
func (r *Runner) end(cmd *exec.Cmd, leader observed.Process) bool {
	f := family{leader: leader, cmd: cmd, kill: r.kill}
	if !f.signal(syscall.SIGTERM) {
		return true
	}
	for deadline := time.Now().Add(killGrace); time.Now().Before(deadline); time.Sleep(killPoll) {
		if !f.signal(0) {
			return true
		}
	}
	// More than once, as one can start another in between.
	for deadline := time.Now().Add(killGrace); time.Now().Before(deadline); time.Sleep(killPoll) {
		if !f.signal(syscall.SIGKILL) {
			return true
		}
	}
	return !f.signal(0)
}

// family is a check's shell and what belongs to it. It remembers whom it has seen, as
// one with a session of its own cannot be found any more once its parent has ended.
type family struct {
	leader observed.Process
	cmd    *exec.Cmd
	kill   func(int, syscall.Signal) error
	seen   []observed.Process
}

// signal reports whether there was anyone left. With 0 it only looks.
func (f *family) signal(sig syscall.Signal) bool {
	seen, err := process.Family(f.leader, f.seen)
	if err != nil {
		// The group is most of it, and still has its ID while the shell runs.
		return f.cmd.Process.Signal(syscall.Signal(0)) == nil && f.kill(-f.leader.PID, sig) == nil
	}
	f.seen = seen
	for _, p := range seen {
		// Its ID can have gone to another since, which is none of floe's business.
		if now, ok := process.Of(p.PID); sig != 0 && ok && now == p {
			_ = f.kill(p.PID, sig)
		}
	}
	return len(seen) > 0
}

// tail keeps the end of what is written to it.
type tail struct {
	buf []byte
	cut bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	// Only now and then, so that little is copied.
	if len(t.buf) > 2*maxRaw {
		t.buf, t.cut = append(t.buf[:0], t.buf[len(t.buf)-maxRaw:]...), true
	}
	return len(p), nil
}

// String leaves out a first line that is not whole.
func (t *tail) String() string {
	s := string(t.buf)
	if t.cut {
		if _, rest, ok := strings.Cut(s, "\n"); ok {
			s = rest
		}
	}
	return s
}
