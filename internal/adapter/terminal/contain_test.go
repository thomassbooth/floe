package terminal

import (
	"bytes"
	"errors"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// logged collects what is logged until the test ends.
func logged(t *testing.T) func() string {
	t.Helper()
	var mu sync.Mutex
	var buf bytes.Buffer
	was := log.Writer()
	log.SetOutput(writerFunc(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(b)
	}))
	t.Cleanup(func() { log.SetOutput(was) })
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return buf.String()
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// panicOn9999 has the pane's emulator panic at the escape sequence OSC 9999, where
// a bug in reading some program's output would: inside the write, with the
// pane locked.
func panicOn9999(t *testing.T, h *Host, id domain.PaneID) *pane {
	t.Helper()
	p, ok := h.pane(id)
	if !ok {
		t.Fatal("the pane has gone")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.emu.RegisterOscHandler(9999, func([]byte) bool { panic("bad escape sequence") })
	return p
}

// The server holds every session's programs, so a bug in reading the output
// of one must not take the others with it.
func TestAPanicInOnePanesOutputEndsOnlyThatPane(t *testing.T) {
	logs := logged(t)
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	h.Spawn(2, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	waitForText(t, h, 1, "$")
	waitForText(t, h, 2, "$")
	p := panicOn9999(t, h, 1)

	h.Paste(1, `printf '\033]9999;x\007'; sleep 30`+"\r")
	select {
	case got := <-h.Exited():
		if got.Pane != 1 || got.Err == nil {
			t.Fatalf("exit = %+v, want pane 1 ending with an error", got)
		}
		for _, want := range []string{"floe failed", "bad escape sequence"} {
			if !strings.Contains(got.Err.Error(), want) {
				t.Errorf("the error is %q, want it to say %q", got.Err, want)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pane did not end")
	}
	if _, _, ok := h.View(1, domain.Live); ok {
		t.Error("the failed pane should be forgotten")
	}

	h.Paste(2, "echo still-$((40+2))\r")
	waitForText(t, h, 2, "still-42")

	select {
	case <-p.done:
	default:
		t.Error("the failed pane was not shut down")
	}
	unlocked := make(chan struct{})
	go func() {
		p.state()
		close(unlocked)
	}()
	select {
	case <-unlocked:
	case <-time.After(5 * time.Second):
		t.Fatal("the failed pane is still locked")
	}
	if _, err := p.pty.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("writing to the failed pane's terminal: %v, want it closed", err)
	}
	if err := syscall.Kill(p.pid, 0); err == nil {
		t.Error("the failed pane's shell still runs")
	}
	select {
	case got := <-h.Exited():
		t.Errorf("a second exit was reported: %+v", got)
	default:
	}
	text := logs()
	if n := strings.Count(text, "bad escape sequence"); n != 1 {
		t.Errorf("the panic was logged %d times, want once:\n%s", n, text)
	}
	if !strings.Contains(text, "panicOn9999") {
		t.Errorf("the log has no stack trace:\n%s", text)
	}
}

// A pane that fails before its program has started never starts it.
func TestAPanicBeforeAPanesProgramStartsIsReported(t *testing.T) {
	logs := logged(t)
	p := newPane(domain.Size{W: 20, H: 5}, "sh", "", domain.Program{}, func(domain.NoticeKind, string) {}, func() {})
	go p.forwardInput()
	_, err := p.run(func() (*exec.Cmd, error) { panic("no command") }, func(int) {}, func() {})
	if err == nil || !strings.Contains(err.Error(), "floe failed") {
		t.Fatalf("run returned %v, want that floe failed", err)
	}
	select {
	case <-p.done:
	default:
		t.Error("the pane was not shut down")
	}
	if !strings.Contains(logs(), "no command") {
		t.Error("the panic was not logged")
	}
}

// brokenPane is a pane that any look at panics: it claims an agent, and has no
// screen.
func brokenPane() *pane {
	return &pane{name: "broken", pid: -1, args: []string{"claude"}}
}

func TestAPanicLookingAtOnePaneDoesNotStopTheWatcher(t *testing.T) {
	logs := logged(t)
	h := newTestHost(t)
	h.Spawn(2, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	waitForText(t, h, 2, "$")
	good, ok := h.pane(2)
	if !ok {
		t.Fatal("the pane has gone")
	}

	panes := map[domain.PaneID]*pane{1: brokenPane(), 2: good, 3: brokenPane()}
	var told []domain.PaneNotice
	w := newWatcher(new(sync.RWMutex), func() map[domain.PaneID]*pane { return panes }, func(n []domain.PaneNotice) { told = append(told, n...) })
	// The shell may not be in front yet the first time.
	deadline := time.Now().Add(5 * time.Second)
	for len(told) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the watcher told nothing of the pane that works")
		}
		w.refresh()
		time.Sleep(10 * time.Millisecond)
	}
	w.refresh()
	for _, n := range told {
		if n.Pane != 2 {
			t.Errorf("a notice of a pane that could not be looked at: %+v", n)
		}
	}
	// Twice a second for as long as the pane lives would bury the rest.
	if n := strings.Count(logs(), "panic looking at"); n != 2 {
		t.Errorf("%d panics were logged, want one for each broken pane:\n%s", n, logs())
	}
}

func TestAPanicFindingADirectoryLeavesTheLastOneFound(t *testing.T) {
	logs := logged(t)
	woken := make(chan struct{}, 1)
	l := newPaneLook(&pane{name: "sh"}, func() { woken <- struct{}{} })
	l.procDir = "/last"
	l.findDir = func(int) (string, bool) { panic("no such process table") }
	l.lookUpDir(1)
	select {
	case dir := <-l.finding:
		if dir != "/last" {
			t.Errorf("found %q, want the last answer", dir)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lookup never answered, so no other would start")
	}
	if !strings.Contains(logs(), "no such process table") {
		t.Error("the panic was not logged")
	}
}
