package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

type fakeStore struct {
	mu      sync.Mutex
	loaded  []domain.SavedSession
	loadErr error
	saves   [][]domain.SavedSession
	// backups counts calls to Backup, which fails with backupErr.
	backups   int
	backupErr error
	saveErr   error
}

func (s *fakeStore) Load() ([]domain.SavedSession, error) { return s.loaded, s.loadErr }

func (s *fakeStore) Backup() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.backups++
	return "/kept/here", s.backupErr
}

func (s *fakeStore) Save(sessions []domain.SavedSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves = append(s.saves, sessions)
	return s.saveErr
}

func (s *fakeStore) failSaves(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveErr = err
}

func (s *fakeStore) last() ([]domain.SavedSession, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.saves) == 0 {
		return nil, 0
	}
	return s.saves[len(s.saves)-1], len(s.saves)
}

func startWithStore(t *testing.T, host *fakeHost, store *fakeStore) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &harness{t: t, host: host, clock: &clock{now: time.Now()}, cancel: cancel, errc: make(chan error, 1)}
	h.svc = New(host, Options{Title: "sh", Store: store})
	go func() { h.errc <- h.svc.Run(ctx) }()
	return h
}

func TestServiceRestoresSavedSessions(t *testing.T) {
	t.Parallel()
	store := &fakeStore{loaded: []domain.SavedSession{{
		Name: "work",
		Area: domain.Rect{W: 80, H: 24},
		Windows: []domain.SavedWindow{
			{ID: 1, Frame: domain.Rect{W: 40, H: 24}, Dir: "/home/me"},
			{ID: 3, Frame: domain.Rect{X: 40, W: 40, H: 24}, Dir: "/src", Focused: true},
		},
	}}}
	h := startWithStore(t, newFakeHost(), store)

	c := h.connect()
	c.apply(domain.AttachSession{})
	snap := c.layoutUntil(windows(2))
	if snap.Name != "work" || snap.Focused != 3 {
		t.Fatalf("restored %+v", snap)
	}
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	dirs := map[string]bool{}
	for _, d := range h.host.spawnDirs {
		dirs[d] = true
	}
	if !dirs["/home/me"] || !dirs["/src"] {
		t.Fatalf("shells should start in the saved directories, got %v", h.host.spawnDirs)
	}
	for id, size := range h.host.sizes {
		if size != (domain.Size{W: 38, H: 22}) {
			t.Fatalf("pane %d started at %+v", id, size)
		}
	}
}

func TestServiceSavesChangesAndOnShutdown(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	h := startWithStore(t, newFakeHost(), store)
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))

	eventually3s(t, func() bool {
		saved, _ := store.last()
		return len(saved) == 1 && len(saved[0].Windows) == 2
	})

	h.cancel()
	h.stopped()
	saved, _ := store.last()
	if len(saved) != 1 || saved[0].Windows[0].Dir == "" {
		t.Fatalf("the last save should know each window's directory: %+v", saved)
	}
}

func TestServiceKeepsTheLastDirectoryKnownOfEachWindow(t *testing.T) {
	t.Parallel()
	host := newFakeHost()
	store := &fakeStore{}
	h := startWithStore(t, host, store)
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))
	saves := func(n int) {
		t.Helper()
		eventually3s(t, func() bool {
			saved, _ := store.last()
			return len(saved) == 1 && len(saved[0].Windows) == n
		})
	}
	saves(2)
	c.apply(domain.CloseWindow{})
	c.layoutUntil(windows(1))
	saves(1)

	host.mu.Lock()
	host.dirless = true
	host.mu.Unlock()
	h.cancel()
	h.stopped()
	if saved, _ := store.last(); len(saved) != 1 || saved[0].Windows[0].Dir != "/dir/of/1" {
		t.Errorf("saved %+v, want window 1 still in /dir/of/1", saved)
	}
	if got := h.svc.persist.dirs; len(got) != 1 {
		t.Errorf("the directories %v are kept, though only one window is left", got)
	}
}

func TestServiceKeepsTheSavedDirectoryOfAWindowItKnowsNoOtherOf(t *testing.T) {
	t.Parallel()
	host := newFakeHost()
	host.dirless = true
	store := &fakeStore{loaded: []domain.SavedSession{{
		Name:    "work",
		Area:    domain.Rect{W: 80, H: 24},
		Windows: []domain.SavedWindow{{ID: 1, Frame: domain.Rect{W: 80, H: 24}, Dir: "/src"}},
	}}}
	h := startWithStore(t, host, store)
	h.open()
	h.cancel()
	h.stopped()
	if saved, _ := store.last(); len(saved) != 1 || saved[0].Windows[0].Dir != "/src" {
		t.Errorf("saved %+v, want window 1 still in /src", saved)
	}
}

func TestServiceSavesNothingAfterTheLastSessionIsKilled(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	h := startWithStore(t, newFakeHost(), store)
	c := h.open()
	c.apply(domain.KillSession{})
	c.detached()
	h.stopped()
	if saved, n := store.last(); n == 0 || len(saved) != 0 {
		t.Fatalf("expected an empty save, got %d saves, last %+v", n, saved)
	}
}

func TestServiceReportsRestoreErrorsToClients(t *testing.T) {
	t.Parallel()
	store := &fakeStore{loadErr: errors.New("corrupt")}
	h := startWithStore(t, newFakeHost(), store)
	// Scripts connect without attaching and show no notices, so the error
	// waits for someone who does.
	script := h.connect()
	if r := result(t, script.c.Request(domain.ListSessions{})); r.Err != nil {
		t.Fatal(r.Err)
	}
	script.c.Close()
	c := h.connect()
	c.apply(domain.AttachSession{})
	if failed := c.failure(); !errors.Is(failed.Err, store.loadErr) {
		t.Fatalf("got %v", failed.Err)
	}
}

func TestServiceKeepsACopyWhenASessionIsRejected(t *testing.T) {
	t.Parallel()
	window := []domain.SavedWindow{{ID: 1, Frame: domain.Rect{W: 80, H: 24}}}
	saved := []domain.SavedSession{
		{Name: "good", Area: domain.Rect{W: 80, H: 24}, Windows: window},
		{Name: "bad", Area: domain.Rect{W: 80, H: 24}, Windows: []domain.SavedWindow{{ID: -1}}},
	}
	for name, tc := range map[string]struct {
		backupErr error
		want      string
	}{
		"kept":     {want: "/kept/here"},
		"not kept": {backupErr: errors.New("disk full"), want: "disk full"},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{loaded: saved, backupErr: tc.backupErr}
			h := startWithStore(t, newFakeHost(), store)
			c := h.connect()
			c.apply(domain.AttachSession{Name: "good"})
			if err := c.failure().Err; !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), `"bad"`) {
				t.Fatalf("got %v", err)
			}
			store.mu.Lock()
			defer store.mu.Unlock()
			if store.backups != 1 {
				t.Fatalf("expected one backup, got %d", store.backups)
			}
		})
	}
}

func eventually3s(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestServiceTellsWhoeverAttachesThatSavingFails(t *testing.T) {
	t.Parallel()
	store := &fakeStore{saveErr: errors.New("disk full")}
	h := startWithStore(t, newFakeHost(), store)
	first := h.open()
	if failed := first.failure(); !errors.Is(failed.Err, store.saveErr) {
		t.Fatalf("got %v", failed.Err)
	}
	second := h.connect()
	second.apply(domain.AttachSession{})
	if failed := second.failure(); !errors.Is(failed.Err, store.saveErr) {
		t.Fatalf("got %v", failed.Err)
	}

	// Once saving works again, there is nothing to tell.
	store.failSaves(nil)
	first.apply(domain.SplitWindow{Dir: domain.Right})
	eventually3s(t, func() bool { return h.svc.persist.saveErr() == nil })
	third := h.connect()
	third.apply(domain.AttachSession{})
	third.layoutUntil(windows(2))
	if r := result(t, third.c.Request(domain.RenameWindow{Name: "done"})); r.Err != nil {
		t.Fatal(r.Err)
	}
	third.layoutUntil(func(s domain.Snapshot) bool { return s.Windows[0].Name == "done" || s.Windows[1].Name == "done" })
}
