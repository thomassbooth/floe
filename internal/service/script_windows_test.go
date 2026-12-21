package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestCreateWindowRunsAProgramAndSaysWhichWindow(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	prog := domain.Program{Args: []string{"/usr/bin/claude", "--resume"}, Env: []string{"PATH=/x"}}
	r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.CreateWindow{Dir: "/src", Program: prog, Name: "reviewer"}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Windows) != 1 || r.Windows[0].Target() != "1:3" || r.Windows[0].Label != "reviewer" {
		t.Fatalf("result = %+v", r.Windows)
	}
	snap := viewer.layoutUntil(windows(3))
	if snap.Focused != 3 {
		t.Fatalf("without Background the new window takes focus, got %d", snap.Focused)
	}
	h.host.mu.Lock()
	got, dir := h.host.programs[3], h.host.spawnDirs[3]
	h.host.mu.Unlock()
	if got.Args[0] != "/usr/bin/claude" || got.Env[0] != "PATH=/x" || dir != "/src" {
		t.Fatalf("spawned %+v in %q", got, dir)
	}

	r = result(t, script.c.Request(domain.Scripted{Command: domain.CreateWindow{Program: domain.Program{Args: []string{"claude"}}}}))
	if !errors.Is(r.Err, errNoProgram) {
		t.Fatalf("a relative program should be refused, got %v", r.Err)
	}
	r = result(t, script.c.Request(domain.Scripted{Session: 9, Command: domain.CreateWindow{}}))
	if !errors.Is(r.Err, domain.ErrUnknownSession) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestCreateWindowInTheBackgroundLeavesFocusAlone(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()

	// A split of window 1, while window 2 has focus.
	r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.CreateWindow{Split: true, Side: domain.Down, Background: true}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap := viewer.layoutUntil(windows(3))
	if snap.Focused != 2 {
		t.Fatalf("focus moved to %d, want it left on 2", snap.Focused)
	}
	if f1, f3 := view(t, snap, 1).Frame, view(t, snap, 3).Frame; f3.X != f1.X || f3.Y != f1.Bottom() {
		t.Fatalf("window 3 %+v should sit below window 1 %+v", f3, f1)
	}
	h.host.mu.Lock()
	dir := h.host.spawnDirs[3]
	h.host.mu.Unlock()
	if dir != "/dir/of/1" {
		t.Fatalf("a split with no directory starts in the split window's, got %q", dir)
	}

	// A floating window goes behind the focused one.
	r = result(t, script.c.Request(domain.Scripted{Command: domain.CreateWindow{Background: true}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap = viewer.layoutUntil(windows(4))
	var order []domain.WindowID
	for _, w := range snap.Windows {
		order = append(order, w.ID)
	}
	if snap.Focused != 2 || order[len(order)-1] != 2 || order[len(order)-2] != 4 {
		t.Fatalf("focus %d, order %v; want 2 focused on top with 4 just behind", snap.Focused, order)
	}
}

func TestSendKeysTypesIntoTheWindowInOrder(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	keys := []domain.Key{{Code: 'l', Text: "l"}, {Code: 's', Text: "s"}, {Code: domain.KeyEnter}}
	if r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: keys}})); r.Err != nil {
		t.Fatal(r.Err)
	}
	h.host.mu.Lock()
	got, other := h.host.keys[1], h.host.keys[2]
	h.host.mu.Unlock()
	if !slices.Equal(got, keys) || len(other) != 0 {
		t.Fatalf("window 1 got %v and window 2 %v; want %v in window 1 only", got, other, keys)
	}
}

func TestRunCommandTypesOnlyAtAPrompt(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	run := domain.Scripted{Pane: 1, Command: domain.RunCommand{Line: "make test"}}
	if r := result(t, script.c.Request(run)); r.Err != nil {
		t.Fatal(r.Err)
	}
	h.host.mu.Lock()
	pastes, keys := h.host.pastes[1], h.host.keys[1]
	h.host.busy[1] = true
	h.host.mu.Unlock()
	if !slices.Equal(pastes, []string{"make test"}) || !slices.Equal(keys, []domain.Key{{Code: domain.KeyEnter}}) {
		t.Fatalf("pasted %q and pressed %v", pastes, keys)
	}

	if r := result(t, script.c.Request(run)); !errors.Is(r.Err, errNotAtPrompt) {
		t.Fatalf("a busy shell should refuse, got %v", r.Err)
	}
	h.host.mu.Lock()
	pastes = h.host.pastes[1]
	h.host.mu.Unlock()
	if len(pastes) != 1 {
		t.Fatalf("nothing should be typed into a busy shell: %q", pastes)
	}
}

func TestWatchPaneSignalsAClientThatIsNotAttached(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	if r := result(t, script.c.Request(domain.WatchPane{Pane: 1})); r.Err != nil {
		t.Fatal(r.Err)
	}
	h.host.output(1)
	select {
	case <-script.c.Changed():
	case <-time.After(2 * time.Second):
		t.Fatal("no signal for the watched pane")
	}
	if r := result(t, script.c.Request(domain.WatchPane{Pane: 99})); !errors.Is(r.Err, errWindowGone) {
		t.Fatalf("watching no pane should fail, got %v", r.Err)
	}
}

func TestDetachedSessionStartsWithoutAnyoneAttached(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := h.open()
	script := h.connect()
	r := result(t, script.c.Request(domain.CreateSession{Name: "build", Dir: "/src", Detached: true}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Sessions) != 1 || r.Sessions[0].Name != "build" || r.Sessions[0].Clients != 0 {
		t.Fatalf("result = %+v", r.Sessions)
	}
	// Its first window runs at once, in the directory asked for, and the
	// viewer stays where it was.
	eventually(t, func() bool {
		h.host.mu.Lock()
		defer h.host.mu.Unlock()
		return h.host.spawnDirs[2] == "/src" && h.host.sizes[2].W > 0
	})
	listed := result(t, script.c.Request(domain.ListSessions{}))
	if len(listed.Sessions) != 2 || listed.Sessions[0].Clients != 1 || listed.Sessions[1].Windows != 1 {
		t.Fatalf("sessions = %+v", listed.Sessions)
	}
	// A script can open windows in it straight away.
	r = result(t, script.c.Request(domain.Scripted{Session: listed.Sessions[1].ID, Command: domain.CreateWindow{}}))
	if r.Err != nil || r.Windows[0].Target() != "build:2" {
		t.Fatalf("got %+v, %v", r.Windows, r.Err)
	}
	if snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return true }); snap.Name != "1" {
		t.Fatalf("the viewer moved to %q", snap.Name)
	}
}
