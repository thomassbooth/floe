package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

var errNotTaken = errors.New("the new floe cannot take over")

// handOver runs pass within the service, and returns what is handed over.
func (h *harness) handOver(pass func(endWork func()) error) (domain.Handover, error) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got domain.Handover
	err := h.svc.HandOver(ctx, func(over domain.Handover, endWork func()) error {
		got = over
		return pass(endWork)
	})
	return got, err
}

func TestTheNextServerGoesOnWithTheSamePanes(t *testing.T) {
	t.Parallel()
	conversation := domain.Conversation{Kind: "claude", ID: "c1"}
	window := func(id domain.WindowID, c domain.Conversation) domain.SavedWindow {
		return domain.SavedWindow{ID: id, Frame: domain.Rect{X: int(id) * 5, Y: 2, W: 30, H: 10}, Conversation: c}
	}
	area := domain.Rect{W: 80, H: 24}
	h := startWith(t, newFakeHost(), Options{Store: &fakeStore{loaded: []domain.SavedSession{
		{Name: "used last", Area: area, Windows: []domain.SavedWindow{window(1, domain.Conversation{}), window(2, conversation)}},
		{Name: "other", Area: area, Windows: []domain.SavedWindow{window(1, domain.Conversation{})}},
	}}})
	c := h.connect()
	c.apply(domain.AttachSession{Name: "used last"})
	before := c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	// A pane that has closed since: its number is not to be given again.
	c.apply(domain.NewWindow{})
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 3 })
	h.host.Kill(4)
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	over, _ := h.handOver(func(func()) error { return errNotTaken })
	if over.LastPane != 4 || len(over.Panes) != 3 {
		t.Fatalf("handed over %+v", over)
	}

	if err := CanTakeOver(over); err != nil {
		t.Fatal(err)
	}
	next := startWith(t, newFakeHost(), Options{From: &over, Store: &fakeStore{loadErr: errors.New("it is not to be read")}})
	d := next.connect()
	d.apply(domain.SetArea{Size: area.Size()})
	d.apply(domain.AttachSession{})
	after := d.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	if after.Name != "used last" {
		t.Errorf("it shows %q", after.Name)
	}
	for i, w := range after.Windows {
		if was := before.Windows[i]; w.ID != was.ID || w.Pane != was.Pane || w.Frame != was.Frame {
			t.Errorf("window %+v was %+v", w, was)
		}
		if next.host.size(w.Pane) != w.Content.Size() {
			t.Errorf("pane %d is %+v in a window of %+v", w.Pane, next.host.size(w.Pane), w.Content)
		}
	}
	next.host.mu.Lock()
	if len(next.host.programs)+len(next.host.resumed) != 0 {
		t.Errorf("it started %v and brought back %v", next.host.programs, next.host.resumed)
	}
	next.host.mu.Unlock()
	d.apply(domain.NewWindow{})
	snap := d.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 3 })
	if !slices.ContainsFunc(snap.Windows, func(w domain.WindowView) bool { return w.Pane == 5 }) {
		t.Errorf("the new window has none of the numbers that were free: %+v", snap.Windows)
	}
}

// What ends between the two servers has nobody to tell of it.
func TestTheNextServerClosesWindowsWhoseProgramsAreGone(t *testing.T) {
	t.Parallel()
	saved := domain.SavedSession{Name: "work", Area: domain.Rect{W: 80, H: 24}, Windows: []domain.SavedWindow{
		{ID: 1, Pane: 1, Frame: domain.Rect{W: 30, H: 10}}, {ID: 2, Pane: 2, Frame: domain.Rect{W: 30, H: 10}},
	}}
	stray := domain.HeldPane{ID: 3, State: []byte("5x5")}
	h := startWith(t, newFakeHost(), Options{From: &domain.Handover{
		Sessions: []domain.SavedSession{saved}, LastPane: 3, Panes: []domain.HeldPane{{ID: 2, State: []byte("28x8")}, stray},
	}})
	c := h.connect()
	c.apply(domain.AttachSession{})
	if s := c.layoutUntil(func(domain.Snapshot) bool { return true }); len(s.Windows) != 1 || s.Windows[0].Pane != 2 {
		t.Errorf("it shows %+v", s.Windows)
	}
	if h.host.running(3) {
		t.Error("a program that has no window runs on")
	}

	// With the last window gone there is nothing left to serve.
	h = startWith(t, newFakeHost(), Options{From: &domain.Handover{Sessions: []domain.SavedSession{saved}, LastPane: 2}})
	if err := h.stopped(); err != nil {
		t.Error(err)
	}
}

func TestAServerThatIsNotReplacedGoesOn(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	h := startWith(t, newFakeHost(), Options{Store: store})
	c := h.open()
	h.host.mu.Lock()
	h.host.stuck = errors.New("a program is still starting")
	h.host.mu.Unlock()
	if _, err := h.handOver(func(func()) error { t.Error("it got nothing to pass"); return nil }); err == nil {
		t.Error("it was handed over")
	}
	h.host.mu.Lock()
	h.host.stuck = nil
	h.host.mu.Unlock()
	if _, err := h.handOver(func(func()) error {
		if _, saves := store.last(); saves != 2 {
			t.Errorf("it was saved %d times in two tries", saves)
		}
		return errNotTaken
	}); !errors.Is(err, errNotTaken) {
		t.Errorf("got %v", err)
	}
	h.host.mu.Lock()
	held := h.host.held
	h.host.mu.Unlock()
	if held {
		t.Error("the panes were not taken back")
	}
	c.apply(domain.NewWindow{})
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 2 })
	eventually(t, func() bool { saved, _ := store.last(); return len(saved[0].Windows) == 2 })
}

func TestAnInterruptedCheckRunsAgain(t *testing.T) {
	t.Parallel()
	h, c, checks, pane := checkedJob(t, nil)
	c.must(domain.EndTask{From: pane, State: domain.TaskDone, Report: "GET /export"})
	first, _ := checks.nth(t, 1)
	if _, err := h.handOver(func(endWork func()) error { endWork(); return errNotTaken }); !errors.Is(err, errNotTaken) {
		t.Fatal(err)
	}
	if again, _ := checks.nth(t, 2); again.Command != first.Command || checks.interrupted != 1 {
		t.Errorf("%+v runs after %+v", again, first)
	}
}

func TestAServerThatHasEndedIsNotHandedOver(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	h.open()
	h.cancel()
	_ = h.stopped()
	if _, err := h.handOver(func(func()) error { return nil }); !errors.Is(err, errStopped) {
		t.Errorf("got %v", err)
	}
}
