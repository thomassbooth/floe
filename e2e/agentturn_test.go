package e2e

import (
	"testing"
	"time"
)

// promptWaits prompts the agent in window 1 with something it does nothing
// about by itself, and returns once that is typed. The channel gets how the wait
// for it ended.
func (tm *term) promptWaits(text string) <-chan ran {
	tm.t.Helper()
	done := make(chan ran, 1)
	go func() { done <- tm.floe("", "agent", "prompt", "1:1", text, "--wait", "--timeout", patienceFlag) }()
	tm.waitFor(text)
	return done
}

func (tm *term) stillWaits(done <-chan ran, d time.Duration, when string) {
	tm.t.Helper()
	select {
	case r := <-done:
		tm.t.Fatalf("%s: the wait ended with %+v", when, r)
	case <-time.After(d):
	}
}

func (tm *term) waitEnds(done <-chan ran, code int, when string) {
	tm.t.Helper()
	if r := <-done; r.code != code {
		tm.t.Fatalf("%s: %+v, want exit %d", when, r, code)
	}
}

// Claude Code holds a prompt typed while it writes its last words until that
// turn is over.
func TestAPromptIsWaitedForPastTheTurnItWasTypedIn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		before, after string
		code          int
	}{
		"one that completes": {`"Stop"`, `"Stop"`, 0},
		"one that fails":     {`"StopFailure","error":"overloaded"`, `"Stop"`, 0},
		"and then fails":     {`"Stop"`, `"StopFailure","error":"overloaded"`, 5},
	} {
		t.Run(name, func(t *testing.T) {
			tm := startClaude(t)
			tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
			tm.does(1, "draw work")
			done := tm.promptWaits("now add a test")
			tm.hook(1, `{"prompt_id":"p1","hook_event_name":`+tc.before+`}`)
			tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p2"}`)
			tm.stillWaits(done, time.Second, "while its own turn goes on")
			tm.hook(1, `{"prompt_id":"p2","hook_event_name":`+tc.after+`}`)
			tm.waitEnds(done, tc.code, "once its own turn is over")
		})
	}
}

// As in the recording prompt-during-a-turn.jsonl of Claude Code 2.1.355.
func TestAPromptThatARunningTurnTakesInIsWaitedFor(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	tm.does(1, "draw work")
	done := tm.promptWaits("now add a test")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	tm.stillWaits(done, time.Second, "while the turn goes on")
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p1"}`)
	tm.does(1, "draw rest")
	tm.waitEnds(done, 0, "once the turn is over")
}

// A wait ends once the whole team rests, as what a subagent finds is part of the
// work, and wakes the agent.
func TestAPromptIsWaitedForUntilItsSubagentsAreDone(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	done := tm.promptWaits("survey the tests")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.does(1, "draw work")
	tm.hook(1, surveyLaunched)
	tm.hook(1, surveyRunning)
	tm.stillWaits(done, time.Second, "while a subagent works")
	tm.hook(1, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit"}`)
	tm.stillWaits(done, 2500*time.Millisecond, "while the agent takes in what it found")
	tm.hook(1, `{"hook_event_name":"Stop","background_tasks":[]}`)
	tm.does(1, "draw rest")
	tm.waitEnds(done, 0, "once all is done")
}

func TestAgentEventsTellsWhatAgentsDoIfAsked(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	plain, all := tm.agentEvents(), tm.agentEvents("--steps")
	plain()
	if ev := all(); ev["status"] != "idle" || ev["event"] != nil {
		t.Fatalf("the agent as it is comes first: %v", ev)
	}
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","prompt_id":"p1","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Survey the tests","subagent_type":"Explore"}}`)
	tm.hook(1, `{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"Explore"}`)
	tm.hook(1, `{"hook_event_name":"StopFailure","prompt_id":"p1","error":"overloaded"}`)

	step := func() map[string]any {
		for {
			if ev := all(); ev["event"] != nil {
				return ev
			}
		}
	}
	var lead, turn any
	for _, want := range []string{
		"turn_started", "tool_started", "child_started", "turn_started",
		"turn_ended", "child_ended", "tool_ended", "turn_ended",
	} {
		ev := step()
		t.Log(ev)
		if ev["event"] != want || ev["target"] != "1:1" {
			t.Fatalf("got %v, want %s", ev, want)
		}
		agent := ev["agent"].(map[string]any)
		switch {
		case lead == nil:
			lead, turn = agent["id"], ev["turn"]
		case want == "child_started" && (agent["parent"] != lead || agent["subagent"] != "a1" || ev["description"] != "Survey the tests"):
			t.Errorf("the subagent: %v", ev)
		case ev["why"] == "overloaded" && (agent["id"] != lead || ev["turn"] != turn || ev["how"] != "failed"):
			t.Errorf("the end of the turn: %v", ev)
		}
	}

	for ev := plain(); ev["status"] != "failed"; ev = plain() {
		if ev["event"] != nil {
			t.Fatalf("a step that was not asked for: %v", ev)
		}
	}
}
