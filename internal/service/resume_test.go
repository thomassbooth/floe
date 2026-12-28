package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// savedConversation waits until the only window is saved with want.
func savedConversation(t *testing.T, store *fakeStore, want domain.Conversation) {
	t.Helper()
	eventually3s(t, func() bool {
		saved, _ := store.last()
		return len(saved) == 1 && len(saved[0].Windows) == 1 && saved[0].Windows[0].Conversation == want
	})
}

func TestTheConversationOfAWindowsAgentIsSaved(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	h := startWithStore(t, newFakeHost(), store)
	h.open()
	a := h.agentIn(1, "c1")

	// There is nothing to go back to before the first prompt.
	a.says(observed.Began{})
	savedConversation(t, store, domain.Conversation{})
	a.says(observed.PromptTaken{})
	savedConversation(t, store, domain.Conversation{Kind: "claude", ID: "c1"})
	a.says(observed.TurnEnded{How: agent.Completed}, observed.Ended{Reason: agent.Finished})
	savedConversation(t, store, domain.Conversation{})
}

func TestARestoredWindowGoesBackToItsConversation(t *testing.T) {
	t.Parallel()
	c1 := domain.Conversation{Kind: "claude", ID: "c1"}
	window := func(id domain.WindowID, c domain.Conversation) domain.SavedWindow {
		return domain.SavedWindow{ID: id, Frame: domain.Rect{W: 40, H: 24}, Dir: "/src", Conversation: c}
	}
	saved := func(ws ...domain.SavedWindow) *fakeStore {
		return &fakeStore{loaded: []domain.SavedSession{{Name: "work", Area: domain.Rect{W: 80, H: 24}, Windows: ws}}}
	}

	t.Run("once", func(t *testing.T) {
		h := startWithStore(t, newFakeHost(), saved(window(1, c1), window(2, c1), window(3, domain.Conversation{})))
		c := h.connect()
		c.apply(domain.AttachSession{})
		c.layoutUntil(windows(3))
		h.host.mu.Lock()
		defer h.host.mu.Unlock()
		if len(h.host.resumed) != 1 {
			t.Errorf("resumed %v, want one window with c1", h.host.resumed)
		}
	})

	// Another restart can come before the agent has said anything, or before
	// its next prompt.
	t.Run("and again after the next restart", func(t *testing.T) {
		store := saved(window(1, c1))
		h := startWithStore(t, newFakeHost(), store)
		c := h.connect()
		c.apply(domain.AttachSession{})
		pane := c.layoutUntil(windows(1)).Windows[0].Pane
		savedConversation(t, store, c1)
		h.agentIn(pane, "c1").says(observed.Began{})
		_, before := store.last()
		c.apply(domain.RenameWindow{Name: "x"})
		eventually3s(t, func() bool { _, n := store.last(); return n > before })
		savedConversation(t, store, c1)
	})
}

func TestAnAgentThatNeverCameBackIsForgotten(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	c1 := domain.Conversation{Kind: "claude", ID: "c1"}
	p := &persistenceService{
		now:          func() time.Time { return now },
		conversation: func(domain.PaneID) (domain.Conversation, bool) { return domain.Conversation{}, false },
		resumed:      map[domain.PaneID]resumed{1: {Conversation: c1, at: now}},
	}
	if got := p.resumable(1); got != c1 {
		t.Errorf("at once: %+v", got)
	}
	now = now.Add(resumeGrace)
	if got := p.resumable(1); got != (domain.Conversation{}) {
		t.Errorf("later: %+v", got)
	}
}
