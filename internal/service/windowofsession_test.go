package service

import (
	"errors"
	"reflect"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// movedToWork has a client that was looking at session 1 when it was shown
// "work" instead. Both call their only window 1; the panes are 1 and 2.
func movedToWork(t *testing.T) (*harness, *testClient, domain.Snapshot) {
	t.Helper()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	work := c.layoutUntil(named("work"))
	if work.Session == 1 || work.Windows[0].ID != 1 || work.Windows[0].Pane != 2 {
		t.Fatalf("work = %+v", work)
	}
	return h, c, work
}

func TestAWindowCommandForAnotherSessionIsRefused(t *testing.T) {
	t.Parallel()
	h, c, work := movedToWork(t)
	script := h.connect()

	// Each was sent for window 1 of session 1, and arrives after the move.
	for _, cmd := range []domain.Command{
		domain.SplitWindow{Session: 1, ID: 1, Dir: domain.Right},
		domain.FocusDirection{Session: 1, ID: 1, Dir: domain.Right},
		domain.FocusWindow{Session: 1, ID: 1},
		domain.ResizeWindow{Session: 1, ID: 1, Dir: domain.Left, Amount: 2},
		domain.MoveWindow{Session: 1, ID: 1, Dir: domain.Right, Amount: 2},
		domain.PlaceWindow{Session: 1, ID: 1, Frame: domain.Rect{X: 5, Y: 5, W: 20, H: 10}},
		domain.ResizeWindowEdge{Session: 1, ID: 1, Edge: domain.Right, Position: 30},
		domain.ToggleMaximize{Session: 1, ID: 1},
		domain.MinimizeWindow{Session: 1, ID: 1},
		domain.TogglePin{Session: 1, ID: 1},
		domain.RenameWindow{Session: 1, ID: 1, Name: "mine"},
		domain.SnapWindow{Session: 1, ID: 1, Zone: domain.ZoneLeft},
		domain.CloseWindow{Session: 1, ID: 1},
		domain.SendKey{Session: 1, Window: 1, Key: domain.Key{Code: 'y', Text: "y"}},
		domain.SendMouse{Session: 1, Window: 1, Event: domain.MouseEvent{Action: domain.MousePress}},
		// A window of the session is no better than the focused one.
		domain.CloseWindow{Session: 1},
	} {
		if r := result(t, c.c.Request(cmd)); !errors.Is(r.Err, domain.ErrOtherSession) {
			t.Errorf("%T was not refused: %v", cmd, r.Err)
		}
		// Nor does a script's word for the session make it that session's.
		if r := result(t, script.c.Request(domain.Scripted{Session: work.Session, Command: cmd})); r.Err == nil {
			t.Errorf("%T from a script was not refused", cmd)
		}
	}

	// A command of its own shows that nothing else changed either session.
	c.apply(domain.RenameWindow{Session: work.Session, ID: 1, Name: "ours"})
	got := c.layoutUntil(func(s domain.Snapshot) bool { return s.Windows[0].Name == "ours" })
	want := work.Windows[0]
	want.Name = "ours"
	if len(got.Windows) != 1 || !reflect.DeepEqual(got.Windows[0], want) {
		t.Errorf("work changed:\n got %+v\nwant %+v", got.Windows, want)
	}
	c.apply(domain.SwitchSession{ID: 1})
	if first := c.layoutUntil(named("1")); len(first.Windows) != 1 || first.Windows[0].Name != "" {
		t.Errorf("session 1 changed: %+v", first.Windows)
	}
	for pane := domain.PaneID(1); pane <= 2; pane++ {
		if !h.host.running(pane) {
			t.Errorf("the program of pane %d was ended", pane)
		}
	}
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	if len(h.host.keys) != 0 || len(h.host.mice) != 0 {
		t.Errorf("typed %v and sent the mouse %v", h.host.keys, h.host.mice)
	}
}

func TestAScriptReachesOnlyTheWindowItNames(t *testing.T) {
	t.Parallel()
	h, c, work := movedToWork(t)
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))
	c.apply(domain.SwitchSession{ID: 1})
	c.layoutUntil(named("1"))
	c.apply(domain.SplitWindow{Dir: domain.Right})
	first := c.layoutUntil(windows(2))

	// Window 2 of work is pane 3, and the client shows session 1, which has
	// a window 2 as well.
	script := h.connect()
	if r := result(t, script.c.Request(domain.Scripted{Pane: 3, Command: domain.RenameWindow{Name: "logs"}})); r.Err != nil {
		t.Fatal(r.Err)
	}
	c.apply(domain.SwitchSession{ID: work.Session})
	got := c.layoutUntil(named("work"))
	if view(t, got, 2).Name != "logs" || view(t, got, 1).Name != "" {
		t.Errorf("work = %+v", got.Windows)
	}
	c.apply(domain.SwitchSession{ID: 1})
	if got := c.layoutUntil(named("1")); view(t, got, 1).Name != "" || view(t, got, 2).Name != "" || len(got.Windows) != len(first.Windows) {
		t.Errorf("session 1 = %+v", got.Windows)
	}
}
