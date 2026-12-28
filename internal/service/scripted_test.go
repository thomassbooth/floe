package service

import (
	"errors"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func view(t *testing.T, snap domain.Snapshot, id domain.WindowID) domain.WindowView {
	t.Helper()
	for _, w := range snap.Windows {
		if w.ID == id {
			return w
		}
	}
	t.Fatalf("no window %d in %+v", id, snap.Windows)
	return domain.WindowView{}
}

// twoWindows opens a viewer with two windows side by side, window 2
// focused. Window n shows pane n.
func twoWindows(h *harness) *testClient {
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))
	return c
}

func TestScriptActsOnTheWindowItRunsIn(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()

	r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.RenameWindow{Name: "logs"}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Name == "logs" })
	if view(t, snap, 2).Name != "" || snap.Focused != 2 {
		t.Fatalf("only window 1 should change, and focus stay on 2: %+v", snap.Windows)
	}

	r = result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.SplitWindow{Dir: domain.Down}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap = viewer.layoutUntil(windows(3))
	if f1, f3 := view(t, snap, 1).Frame, view(t, snap, 3).Frame; f3.X != f1.X || f3.Y != f1.Bottom()-1 {
		t.Fatalf("window 3 %+v should sit below window 1 %+v", f3, f1)
	}
}

func TestScriptFromOutsideFloeActsOnTheFocusedWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()

	r := result(t, script.c.Request(domain.Scripted{Command: domain.RenameWindow{Name: "here"}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 2).Name == "here" })
}

func TestScriptCanEndItsSession(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()

	result(t, script.c.Request(domain.Scripted{Pane: 2, Command: domain.KillSession{}}))
	viewer.detached()
}

func TestScriptWhoseWindowClosedIsTold(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	viewer.apply(domain.CloseWindow{ID: 1})
	viewer.layoutUntil(windows(1))
	script := h.connect()

	r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.RenameWindow{Name: "x"}}))
	if !errors.Is(r.Err, errWindowGone) {
		t.Fatalf("expected the window to be gone, got %v", r.Err)
	}
}

func TestScriptWithNoSessionIsTold(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	script := h.connect()

	r := result(t, script.c.Request(domain.Scripted{Command: domain.Tidy{}}))
	if !errors.Is(r.Err, errNoSession) {
		t.Fatalf("expected no session, got %v", r.Err)
	}
}

func TestScriptCannotAttachOrResize(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()

	for _, cmd := range []domain.Command{
		domain.SetArea{Size: domain.Size{W: 20, H: 5}},
		domain.AttachSession{},
		domain.CreateSession{Name: "new"},
		domain.SwitchSession{ID: 1},
		domain.Paste{Text: "x"},
		domain.Scripted{Pane: 1, Command: domain.Tidy{}},
	} {
		r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: cmd}))
		if r.Err == nil {
			t.Errorf("%T from a script should be refused", cmd)
		}
	}

	// The script never joined the session, so a window command of its own
	// still finds it unattached, and the viewer keeps its screen size.
	if r := result(t, script.c.Request(domain.Tidy{})); !errors.Is(r.Err, errNotAttached) {
		t.Fatalf("the script should not be attached, got %v", r.Err)
	}
	viewer.apply(domain.RenameWindow{Name: "check"})
	if snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 2).Name == "check" }); snap.Area != (domain.Rect{W: 80, H: 24}) {
		t.Fatalf("area = %+v, want the viewer's 80x24", snap.Area)
	}
}

func sessionOf(t *testing.T, script *testClient, name string) domain.SessionInfo {
	t.Helper()
	for _, s := range result(t, script.c.Request(domain.ListSessions{})).Sessions {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no session %q", name)
	return domain.SessionInfo{}
}

func TestScriptShowsAWindowInTheTerminalUsedLast(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	script := h.connect()
	show := func(name string) {
		t.Helper()
		id := sessionOf(t, script, name).ID
		if r := result(t, script.c.Request(domain.Scripted{Session: id, Command: domain.FocusWindow{Switch: true}})); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	want := func(name string, clients int) {
		t.Helper()
		if got := sessionOf(t, script, name).Clients; got != clients {
			t.Fatalf("session %s has %d terminals, want %d", name, got, clients)
		}
	}

	if r := result(t, script.c.Request(domain.CreateSession{Name: "hidden", Detached: true})); r.Err != nil {
		t.Fatal(r.Err)
	}
	// With no terminal there is nothing to switch, which is not an error.
	show("hidden")
	want("hidden", 0)

	for _, name := range []string{"older", "newer"} {
		c := h.connect()
		c.apply(domain.SetArea{Size: domain.Size{W: 80, H: 24}})
		if r := result(t, c.c.Request(domain.CreateSession{Name: name})); r.Err != nil {
			t.Fatal(r.Err)
		}
	}

	// A session already on screen moves no one.
	show("older")
	want("older", 1)
	want("newer", 1)

	show("hidden")
	want("hidden", 1)
	want("older", 1)
	want("newer", 0)
}
