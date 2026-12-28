package terminal

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func waitAtPrompt(t *testing.T, h *Host, id domain.PaneID, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		at, known := h.AtPrompt(id)
		if known && at == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("AtPrompt = %v, %v; want %v", at, known, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHostTellsWhenTheShellIsAtItsPrompt(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	// Before the shell starts, what is typed waits for it, so it counts.
	if at, known := h.AtPrompt(1); !at || !known {
		t.Fatalf("a starting shell: AtPrompt = %v, %v", at, known)
	}
	waitForText(t, h, 1, "$ ")
	waitAtPrompt(t, h, 1, true)

	h.Paste(1, "sleep 30\r")
	waitAtPrompt(t, h, 1, false)
	h.SendKey(1, domain.Key{Code: 'c', Mod: domain.ModCtrl})
	waitAtPrompt(t, h, 1, true)

	if _, known := h.AtPrompt(99); known {
		t.Fatal("a pane that does not exist is not known")
	}
}

func TestHostNeverTakesAProgramForAPrompt(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{Args: []string{"/bin/sh", "-c", "read line"}})
	if at, known := h.AtPrompt(1); at || !known {
		t.Fatalf("a program pane: AtPrompt = %v, %v", at, known)
	}
}

// What an agent's own report calls it says nothing of how its screen looks.
func TestHostGoesByTheProgramInFrontNotByWhatItIsCalled(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 80, H: 10}, "", 0, domain.Program{Args: writeScript(t, "claude", fakeClaude)})
	if h.ReadsPrompts(1, "claude") {
		t.Error("before it is seen, it goes by what it is called, and that has yet to read keys")
	}
	waitForText(t, h, 1, "2. No")
	deadline := time.Now().Add(5 * time.Second)
	for h.ReadsPrompts(1, "wrapper") {
		if time.Now().After(deadline) {
			t.Fatal("it is taken to read keys, which Claude Code has yet to say")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, called := range []string{"wrapper", "aider", ""} {
		if h.Prompt(1, called, "go on") {
			t.Errorf("called %q, it was typed into while it asks", called)
		}
	}
}
