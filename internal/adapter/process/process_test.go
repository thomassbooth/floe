package process

import (
	"bufio"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/observed"
)

func this(t *testing.T, pid int) observed.Process {
	t.Helper()
	s, err := look(pid)
	if err != nil {
		t.Fatalf("look at %d: %v", pid, err)
	}
	return observed.Process{PID: pid, Started: s.started}
}

func TestAncestorsAreNearestFirst(t *testing.T) {
	// The echo keeps the outer shell from handing its process to the inner one.
	cmd := exec.Command("sh", "-c", `sh -c 'echo $$; read x; echo'; echo`)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		_ = cmd.Wait()
	}()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	inner, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	want := []observed.Process{this(t, cmd.Process.Pid), this(t, os.Getpid())}
	if got := Ancestors(inner); len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Errorf("got %v, want it to begin with %v", got, want)
	}
}

func TestArgsAreThoseItWasStartedWith(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	cmd.Env = []string{"NOT=an-argument"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	// Linux has them a moment after the program has started.
	got := Args(pid)
	for deadline := time.Now().Add(5 * time.Second); got == nil && time.Now().Before(deadline); got = Args(pid) {
		time.Sleep(time.Millisecond)
	}
	if !slices.Equal(got, []string{"sleep", "60"}) {
		t.Errorf("got %q", got)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if got := Args(pid); got != nil {
		t.Errorf("once it is gone, got %q", got)
	}
}

func TestAWatchedProcessIsToldOfOnceItEnds(t *testing.T) {
	w := NewWatcher()
	defer w.Close()
	quick, slow := exec.Command("sleep", "60"), exec.Command("sleep", "60")
	for _, c := range []*exec.Cmd{quick, slow} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = c.Process.Kill()
			_ = c.Wait()
		}()
	}
	ends, stays := this(t, quick.Process.Pid), this(t, slow.Process.Pid)
	reused := observed.Process{PID: stays.PID, Started: stays.Started - 1}
	w.Watch(stays)
	w.Watch(ends)
	w.Watch(reused)
	expect := func(want observed.Process) {
		t.Helper()
		select {
		case <-w.Ended():
		case <-time.After(5 * time.Second):
			t.Fatalf("not told that %v ended", want)
		}
		if got := w.TakeEnded(); !slices.Equal(got, []observed.Process{want}) {
			t.Fatalf("told that %v ended, want %v", got, want)
		}
	}
	expect(reused)
	// Not waited for, so it stays behind as a zombie.
	if err := quick.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	expect(ends)
	if err := quick.Wait(); err == nil {
		t.Fatal("it was killed")
	}
	// Once it is gone altogether, and with nothing else left to watch.
	_ = slow.Process.Kill()
	_ = slow.Wait()
	expect(stays)
	time.Sleep(10 * time.Millisecond)
	w.Watch(ends)
	expect(ends)
}

func TestParseStat(t *testing.T) {
	const rest = " 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18"
	stat := func(name, s string, parent int) string {
		return "42 (" + name + ") " + s + " " + strconv.Itoa(parent) + " 42 42 34816 42 4194304 120 0 0 0 1 2 0 0 20 0 9 0 987654 1000" + rest
	}
	for in, want := range map[string]state{
		stat("claude", "S", 7):      {parent: 7, started: 987654},
		stat("a) R 1 (b c", "R", 8): {parent: 8, started: 987654},
		stat("sh", "Z", 9):          {parent: 9, started: 987654, zombie: true},
	} {
		if got, err := parseStat(in); err != nil || got != want {
			t.Errorf("%s: got %+v, %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "42 (sh) S 1", strings.Replace(stat("sh", "S", 1), "987654", "x", 1), strings.Replace(stat("sh", "S", 1), "S 1 ", "S x ", 1)} {
		if got, err := parseStat(in); err == nil {
			t.Errorf("%q: got %+v, want an error", in, got)
		}
	}
}

func TestAFamilyIsKnownByMoreThanItsIDs(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	child := this(t, cmd.Process.Pid)
	if got, err := Family(child, nil); err != nil || !slices.Equal(got, []observed.Process{child}) {
		t.Errorf("got %v, %v", got, err)
	}
	// The same ID, but of one that was started at another time.
	other := observed.Process{PID: child.PID, Started: child.Started - 1}
	if got, err := Family(other, []observed.Process{other}); err != nil || len(got) != 0 {
		t.Errorf("of another process with that ID, got %v, %v", got, err)
	}
}
