// Package check runs the shell commands that tasks and jobs have to pass.
package check

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

const (
	// killGrace is how long what a check started has to end by itself once told to.
	killGrace = 2 * time.Second
	// killPoll is how often to look whether it has.
	killPoll = 20 * time.Millisecond
	// drainGrace is for the last of the output, which a program that left the check's
	// session can hold open for good.
	drainGrace = 500 * time.Millisecond
	// maxRaw is far more than is kept, as much of it can be what draws progress.
	maxRaw = 256 << 10
)

// Options configures a Runner.
type Options struct {
	// Unset names variables that checks do not get, whatever environment they are given.
	Unset []string
	// Limit is how long a check may run.
	Limit time.Duration
}

// Runner implements service.CheckRunner.
type Runner struct {
	opts  Options
	ended *queue.Unbounded[domain.CheckEnd]

	mu      sync.Mutex
	stops   map[domain.CheckID]chan struct{}
	closed  bool
	running sync.WaitGroup
}

// NewRunner returns a runner; Close ends what it runs.
func NewRunner(opts Options) *Runner {
	return &Runner{opts: opts, ended: queue.New[domain.CheckEnd](), stops: make(map[domain.CheckID]chan struct{})}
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
		failure := r.run(c, env, stop)
		r.mu.Lock()
		delete(r.stops, c.ID)
		r.mu.Unlock()
		r.ended.Push(domain.CheckEnd{ID: c.ID, Failure: failure})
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

func (r *Runner) run(c domain.Check, env []string, stop <-chan struct{}) domain.CheckFailure {
	cannot := func(err error) domain.CheckFailure {
		return domain.CheckFailure{How: fmt.Sprintf("as floe could not run it: %v", err)}
	}
	out, in, err := os.Pipe()
	if err != nil {
		return cannot(err)
	}
	defer out.Close()
	cmd := exec.Command("/bin/sh", "-c", c.Command)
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

	var end tail
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(&end, out)
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	limit := time.NewTimer(r.opts.Limit)
	defer limit.Stop()

	how := ""
	select {
	case err = <-exited:
		how = failed(err)
		// What it left running is part of it, and is not to go on unseen.
		endSession(cmd.Process.Pid)
	case <-stop:
		how = "as floe ended it"
		endSession(cmd.Process.Pid)
		<-exited
	case <-limit.C:
		how = fmt.Sprintf("as it still ran after %s, so floe ended it", spoken(r.opts.Limit))
		endSession(cmd.Process.Pid)
		<-exited
	}
	select {
	case <-drained:
	case <-time.After(drainGrace):
		out.Close()
		<-drained
	}
	if how == "" {
		return domain.CheckFailure{}
	}
	return domain.CheckFailure{How: how, Output: end.String()}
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

func failed(err error) string {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return ""
	case !errors.As(err, &exit):
		return fmt.Sprintf("as floe lost track of it: %v", err)
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return fmt.Sprintf("as a signal ended it: %s", status.Signal())
	}
	return fmt.Sprintf("with exit code %d", exit.ExitCode())
}

func spoken(d time.Duration) string {
	if d < time.Minute {
		return d.String()
	}
	return fmt.Sprintf("%d minutes", int(d.Minutes()))
}

// endSession ends every process in a session, which has the ID of the one that led it.
func endSession(id int) {
	if !signalSession(id, syscall.SIGTERM) {
		return
	}
	for deadline := time.Now().Add(killGrace); time.Now().Before(deadline); time.Sleep(killPoll) {
		if !signalSession(id, 0) {
			return
		}
	}
	// More than once, as one can start another in between.
	for deadline := time.Now().Add(killGrace); signalSession(id, syscall.SIGKILL) && time.Now().Before(deadline); {
		time.Sleep(killPoll)
	}
}

// signalSession reports whether the session had any process left.
func signalSession(id int, sig syscall.Signal) bool {
	sessions, err := process.BySession()
	if err != nil {
		// The group is most of it, or all.
		return syscall.Kill(-id, sig) == nil
	}
	for _, pid := range sessions[id] {
		_ = syscall.Kill(pid, sig)
	}
	return len(sessions[id]) > 0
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
