package terminal

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// waitAtPrompt waits until AtPrompt says want for a pane.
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
	h := newTestHost(t)
	tool := writeScript(t, "tool", `read line`)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{Args: []string{tool}})
	if at, known := h.AtPrompt(1); at || !known {
		t.Fatalf("a program pane: AtPrompt = %v, %v", at, known)
	}
}
