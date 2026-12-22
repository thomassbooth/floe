package service

import (
	"errors"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// starting is an agent in window 1 that is idle but does not read keys yet.
func starting(t *testing.T) (*harness, *testClient) {
	t.Helper()
	h := start(t, newFakeHost())
	twoWindows(h)
	h.host.setBusy(1, true)
	h.host.setDeaf(1, true)
	script := h.connect()
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentIdle, Seq: 1}))
	return h, script
}

func (h *harness) pasted(pane domain.PaneID) ([]string, int) {
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	return slices.Clone(h.host.pastes[pane]), len(h.host.keys[pane])
}

func TestPromptsAreHeldUntilTheAgentReadsKeys(t *testing.T) {
	h, script := starting(t)
	first := script.c.Request(domain.PromptAgent{Pane: 1, Text: "one"})
	second := script.c.Request(domain.PromptAgent{Pane: 1, Text: "two"})
	result(t, script.c.Request(domain.ListWindows{}))
	if pastes, keys := h.pasted(1); len(pastes) != 0 || keys != 0 {
		t.Fatalf("typed %q and %d keys too early", pastes, keys)
	}

	h.host.setDeaf(1, false)
	for _, reply := range []<-chan domain.Result{first, second} {
		if r := result(t, reply); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if pastes, keys := h.pasted(1); !slices.Equal(pastes, []string{"one", "two"}) || keys != 2 {
		t.Fatalf("typed %q and %d keys", pastes, keys)
	}
}

func TestAHeldPromptIsRefusedOnceItCannotBeTyped(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*harness, *testClient)
		want   error
	}{
		"never ready": {func(h *harness, _ *testClient) { h.clock.advance(promptReady) }, errNotReady},
		"blocked": {func(h *harness, script *testClient) {
			result(h.t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentBlocked, Seq: 2}))
			h.host.setDeaf(1, false)
		}, domain.ErrAgentBlocked},
		"back at the shell": {func(h *harness, _ *testClient) {
			h.host.setBusy(1, false)
			h.host.setDeaf(1, false)
		}, errNoAgentRunning},
		"window closed":  {func(h *harness, _ *testClient) { h.host.Kill(1) }, errWindowGone},
		"server stopped": {func(h *harness, _ *testClient) { h.cancel() }, errStopped},
	} {
		t.Run(name, func(t *testing.T) {
			h, script := starting(t)
			reply := script.c.Request(domain.PromptAgent{Pane: 1, Text: "fix it"})
			result(t, script.c.Request(domain.ListWindows{}))
			tc.change(h, script)
			if r := result(t, reply); !errors.Is(r.Err, tc.want) {
				t.Fatalf("got %v, want %v", r.Err, tc.want)
			}
			if pastes, keys := h.pasted(1); len(pastes) != 0 || keys != 0 {
				t.Fatalf("typed %q and %d keys", pastes, keys)
			}
		})
	}
}
