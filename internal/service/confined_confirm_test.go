package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/gate"
)

// holds fails if one small request from a sandbox keeps the actor, and so the keys of the user,
// for longer than anybody would fail to notice.
func holds(h *harness, by *inmate) {
	h.t.Helper()
	h.look(func(*Service) {})
	replies, cancel := by.replies(gate.Observe{Agent: "claude", Events: []gate.Event{{What: gate.ToolBegan, Call: "small", Tool: "x", Conversation: "c" + fmt.Sprint(by.pane)}}})
	defer cancel()
	start := time.Now()
	<-replies
	h.look(func(*Service) {})
	if took := time.Since(start); took > 100*time.Millisecond {
		h.t.Errorf("one small request holds up everything for %s", took)
	}
}

// Each prompt is looked for in each text that the agent says it was asked, line by line.
func TestPromptsOfManyLinesInASandboxDoNotHoldUpOthers(t *testing.T) {
	t.Parallel()
	h, _, guest, first, _, _ := sandboxed(t)
	idles(first)
	first.observes(gate.Event{What: gate.Prompted, Text: "hm"})
	for n := range maxConfinedPrompts {
		guest.allowed(gate.PromptAgent{Window: int(first.pane), Text: strings.Repeat("y\n", 900) + fmt.Sprint("z", n)})
	}
	for n := range 250 {
		first.allowed(gate.Observe{Agent: "claude", Events: []gate.Event{{What: gate.Prompted, Conversation: "c" + fmt.Sprint(first.pane), Text: strings.Repeat("y\n", 1900) + fmt.Sprint(n)}}})
	}
	holds(h, first)
}

// What goes on at once is limited for each window, and a sandbox can have 32 of them.
func TestManyWindowsOfASandboxDoNotHoldUpOthers(t *testing.T) {
	t.Parallel()
	h, _, guest, first, second, _ := sandboxed(t)
	all := []*inmate{first, second}
	for len(all) < maxConfinedWindows {
		all = append(all, guest.opens(gate.OpenWindow{NewPage: true}))
	}
	for _, i := range all {
		i.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.PromptTaken})
		for n := range 5 {
			var began []gate.Event
			for k := range 50 {
				began = append(began, gate.Event{What: gate.Began, Conversation: "c" + fmt.Sprint(i.pane), Child: fmt.Sprint("k", n*50+k), Kind: "critic"})
			}
			i.allowed(gate.Observe{Agent: "claude", Events: began})
		}
	}
	holds(h, first)
}
