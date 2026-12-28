package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

func TestAPromptIsKeptForItsConversation(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	is := func(want string) {
		t.Helper()
		if got := f.l.Prompt("agent-1"); got != want {
			t.Errorf("it was asked %q, want %q", got, want)
		}
	}
	f.see(r, 1, "", observed.Began{})
	is("")
	f.see(r, 2, "", observed.Prompted{Text: "Fix it"})
	is("Fix it")
	if s := f.l.Status("agent-1"); s != agent.StatusIdle {
		t.Errorf("a prompt alone has it %v", s)
	}
	// A turn that nobody typed anything for is still about the last prompt.
	f.see(r, 3, "t1", observed.PromptTaken{})
	f.see(r, 4, "t1", observed.TurnEnded{How: agent.Completed})
	is("Fix it")
	f.see(r, 3.5, "", observed.Prompted{Text: "Heard late, but newer"})
	f.see(r, 2.5, "", observed.Prompted{Text: "Older"})
	f.see(r, 5, "", observed.Prompted{})
	is("Heard late, but newer")
	f.see(robot(1, "c2"), 6, "", observed.Began{})
	is("")
	f.see(robot(1, "c2"), 7, "", observed.Prompted{Text: "Map it"})
	is("Map it")
}

// A harness can say it before the run and never tell of runs at all: its
// screen has to go on telling what it does.
func TestAPromptIsNoSignThatAnAgentTellsOfItsTurns(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", observed.Prompted{Text: "Fix it"})
	if f.l.Prompt("agent-1") != "Fix it" || f.l.Status("agent-1") != agent.StatusIdle || f.l.Reports("agent-1").Events {
		t.Errorf("asked %q, it is %v and reports %+v", f.l.Prompt("agent-1"), f.l.Status("agent-1"), f.l.Reports("agent-1"))
	}
	f.see(r, 2, "", observed.PromptTaken{})
	if !f.l.Reports("agent-1").Events {
		t.Error("a turn is one")
	}
}
