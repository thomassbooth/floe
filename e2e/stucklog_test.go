package e2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// stuckLog stands in for a server log on a disk that has stopped: a named
// pipe that is full, so a write to it waits until someone reads.
type stuckLog struct {
	t    *testing.T
	path string
	pipe int
}

func newStuckLog(t *testing.T, state string) *stuckLog {
	t.Helper()
	dir := filepath.Join(state, "floe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server.log")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	// Open for both, it neither waits for the other end nor ever ends.
	pipe, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(pipe) })
	for _, size := range []int{4096, 1} {
		for err = nil; !errors.Is(err, syscall.EAGAIN); {
			if _, err = syscall.Write(pipe, []byte(strings.Repeat("\n", size))); err != nil && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
				t.Fatal(err)
			}
		}
	}
	return &stuckLog{t: t, path: path, pipe: pipe}
}

// readUntil lets the log move again and returns what was written to it, up to
// and including a line that has want in it.
func (l *stuckLog) readUntil(want string) string {
	l.t.Helper()
	var got strings.Builder
	buf := make([]byte, 64*1024)
	deadline := time.Now().Add(10 * time.Second)
	for {
		n, err := syscall.Read(l.pipe, buf)
		if n > 0 {
			got.Write(buf[:n])
		}
		s := strings.TrimLeft(got.String(), "\n")
		if strings.Contains(s, want) && strings.HasSuffix(s, "\n") {
			return s
		}
		if time.Now().After(deadline) {
			l.t.Fatalf("%q never reached the log (%v):\n%s", want, err, s)
		}
		if n <= 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// unreadableSessions make the actor itself log, as it restores them.
func unreadableSessions(t *testing.T, state string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(state, "floe", "sessions.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAStuckLogHoldsUpNeitherWindowsNorStopping(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	newStuckLog(t, state)
	unreadableSessions(t, state)

	tm := launchWith(t, options{w: 120, h: 30, state: state})
	tm.waitPrompts(1)
	tm.typeLine("echo alive-$((1+1))")
	tm.waitFor("alive-2")
	tm.prefix("|")
	tm.waitPrompts(2)

	tm.killServer()
	tm.waitExit()
}

func TestTheLogCatchesUpOnceItIsNoLongerStuck(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	stuck := newStuckLog(t, state)
	unreadableSessions(t, state)

	tm := launchWith(t, options{w: 120, h: 30, state: state})
	tm.waitPrompts(1)
	got := stuck.readUntil("listening on")
	if !strings.Contains(got, "sessions not restored") {
		got += stuck.readUntil("sessions not restored")
	}
	tm.killServer()
	got += stuck.readUntil("stopped")
	for line := range strings.Lines(got) {
		if !regexp.MustCompile(`^floe server \d+: \d{4}/\d\d/\d\d \d\d:\d\d:\d\d .+\n$`).MatchString(line) {
			t.Errorf("not a whole line: %q", line)
		}
	}
}

func TestAServerThatCannotStartEndsThoughItsLogIsStuck(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("e2e tests are slow")
	}
	state := t.TempDir()
	path := newStuckLog(t, state).path
	log, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	cmd := failingServer(t, state)
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if cmd.ProcessState.ExitCode() != 1 {
			t.Fatalf("ended with %v, want exit status 1", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-ended
		t.Fatal("the server never ended")
	}
}

func TestTheLogSaysOnceWhyTheServerCouldNotStart(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("e2e tests are slow")
	}
	out, err := failingServer(t, t.TempDir()).CombinedOutput()
	if err == nil {
		t.Fatal("the server started")
	}
	if n := strings.Count(string(out), "set FLOE_RUNTIME_DIR to a shorter directory"); n != 1 {
		t.Fatalf("said %d times why:\n%s", n, out)
	}
}

// failingServer is one whose socket's path is too long.
func failingServer(t *testing.T, state string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(binary, "server")
	cmd.Env = append(os.Environ(),
		"XDG_STATE_HOME="+state,
		"XDG_CONFIG_HOME="+t.TempDir(),
		"FLOE_RUNTIME_DIR="+filepath.Join(t.TempDir(), strings.Repeat("d", 120)),
	)
	return cmd
}
