package service

import (
	"errors"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAScriptOpensWindowsOnAnotherPageAndLeavesTheScreenAlone(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	create := func(c domain.CreateWindow) domain.WindowInfo {
		t.Helper()
		r := result(t, script.c.Request(domain.Scripted{Command: c}))
		if r.Err != nil {
			t.Fatal(r.Err)
		}
		return r.Windows[0]
	}
	first := create(domain.CreateWindow{Page: domain.ToPage{New: true}, Background: true})
	second := create(domain.CreateWindow{Page: domain.ToPage{Of: first.Window}, Background: true})
	hidden := create(domain.CreateWindow{Page: domain.ToPage{Of: first.Window}, Minimized: true})

	snap := viewer.layoutUntil(windows(5))
	if snap.Page != 1 || snap.Focused != 2 {
		t.Fatalf("page %d with %d focused, want page 1 with 2", snap.Page, snap.Focused)
	}
	for _, w := range []domain.WindowInfo{first, second, hidden} {
		if v := view(t, snap, w.Window); w.Page != 2 || v.Page != 2 || snap.Shows(v) {
			t.Fatalf("window %d is on page %d, shown %v", w.Window, v.Page, snap.Shows(v))
		}
	}
	// A program has the size of its window from the start, also where no one looks.
	h.host.mu.Lock()
	size, dir := h.host.sizes[first.Pane], h.host.spawnDirs[second.Pane]
	h.host.mu.Unlock()
	if want := view(t, snap, first.Window).Content.Size(); size != want || size != snap.Area.Inset(domain.FrameInset).Size() {
		t.Fatalf("the program has %+v, its window %+v", size, want)
	}
	if want := "/dir/of/3"; dir != want {
		t.Fatalf("it started in %q, want that of the window whose page it is on, %q", dir, want)
	}

	r := result(t, script.c.Request(domain.Scripted{Command: domain.CreateWindow{Split: true, Page: domain.ToPage{New: true}}}))
	if !errors.Is(r.Err, errSplitOnPage) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestPagesAreChangedByCommands(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	send := func(pane domain.PaneID, cmd domain.Command) {
		t.Helper()
		if r := result(t, script.c.Request(domain.Scripted{Pane: pane, Command: cmd})); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	on := func(page domain.PageID, focused domain.WindowID) {
		t.Helper()
		viewer.layoutUntil(func(s domain.Snapshot) bool { return s.Page == page && s.Focused == focused })
	}
	// The window of the script moves, not the focused one.
	send(1, domain.MoveToPage{Page: domain.ToPage{New: true}})
	on(1, 2)
	viewer.apply(domain.CyclePage{Delta: 1})
	on(2, 1)
	send(0, domain.CyclePage{Delta: -1})
	on(1, 2)
	viewer.apply(domain.ShowWindow{Session: 1, Window: 1})
	on(2, 1)
	// Its page is gone once its program ends.
	h.host.Kill(1)
	on(1, 2)
}
