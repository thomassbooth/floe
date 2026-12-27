package e2e

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// observeHook is what the author of a harness's hook would write.
const observeHook = `"$FLOE_BIN" agent observe --kind teller --pid $PPID --conversation c1`

// observes has a hook of the agent in window 1 say what happened, a line each.
func (tm *term) observes(lines ...string) {
	tm.t.Helper()
	if out := tm.play("1", playerRequest{Hook: observeHook, Input: strings.Join(lines, "\n")}); out != "" {
		tm.t.Errorf("the hook printed %q, which the agent may read", out)
	}
}

// startTeller runs an agent that floe does not know in window 1, with another
// window in front.
func startTeller(t *testing.T) *term {
	tm := startPlayer(t, "teller", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	return tm
}

func TestAnUnknownAgentIsFollowedThroughItsTurns(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tm.observes(`{"event":"started"}`)
	tm.waitStatusOf("1:1", "teller  idle")
	tm.observes(`{"event":"turn_started","turn":"t1"}`, `{"event":"tool_started","turn":"t1","call":"x1","tool":"shell"}`)
	tm.waitStatusOf("1:1", "teller  working")
	tm.waitSidebar("  • ")

	tm.observes(`{"event":"asked","turn":"t1","request":"r1","kind":"permission","text":"Run make?","call":"x1"}`)
	tm.waitStatusOf("1:1", "teller  blocked")
	tm.waitNotification("floe: teller in 1:1 needs you")
	tm.waitAsks("Run make?")
	t.Logf("asking:\n%s", tm.screen())
	tm.observes(`{"event":"settled","request":"r1"}`)
	tm.waitStatusOf("1:1", "teller  working")

	tm.observes(`{"event":"tool_ended","turn":"t1","call":"x1"}`, `{"event":"turn_ended","turn":"t1","how":"completed"}`)
	tm.waitStatusOf("1:1", "teller  done")
	tm.waitNotification("floe: teller in 1:1 is done")

	// A whole turn at once, which fails.
	tm.observes(`{"event":"turn_started","turn":"t2"}`, `{"event":"turn_ended","turn":"t2","how":"failed","why":"`+overloaded+`"}`)
	tm.waitStatusOf("1:1", "teller  failed")
	tm.waitSidebar("  ✗ ")
	tm.waitFor("─ " + overloaded + " ─")
	tm.waitNotification("floe: teller in 1:1 failed: " + overloaded)

	// Its process goes on, so another conversation can follow.
	tm.observes(`{"event":"ended"}`)
	tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
	tm.observes(`{"event":"turn_started","conversation":"c2"}`)
	tm.waitStatusOf("1:1", "teller  working")
	// It exits without a word.
	tm.mustFloe("send-keys", "-t", "1:1", "exit", "enter")
	tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
}

func TestScriptsHearWhatKindOfFailureItWas(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	list := func() string {
		tm.waitStatusOf("1:1", "teller  failed")
		return tm.mustFloe("agent", "list", "--json")
	}
	tm.observes(`{"event":"turn_started"}`, `{"event":"turn_ended","how":"failed","why":"Used up","failure":"limited","resets":"2036-01-31T09:30:00Z"}`)
	if out := list(); !strings.Contains(out, `"failure": "limited"`) || !strings.Contains(out, `"resets": "2036-01-31T09:30:00Z"`) {
		t.Errorf("a limit: %s", out)
	}
	tm.observes(`{"event":"turn_started"}`)
	tm.waitStatusOf("1:1", "teller  working")
	tm.observes(`{"event":"turn_ended","how":"failed","why":"Odd"}`)
	if out := list(); strings.Contains(out, `"failure"`) || strings.Contains(out, `"resets"`) {
		t.Errorf("nobody knows what kind that is: %s", out)
	}
}

func TestAnUnknownAgentsSubagentsAreFollowed(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tm.observes(
		`{"event":"turn_started"}`,
		`{"event":"child_started","child":"k1","kind":"explore","about":"Survey the tests","background":true}`,
		`{"event":"child_started","child":"k2","parent":"k1","about":"Read the docs"}`,
		`{"event":"turn_ended","how":"completed"}`,
	)
	tm.waitSidebar("      Read the docs")
	tm.waitSidebar("      Survey the tests")
	tm.staysFor(2500*time.Millisecond, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "teller  working") })
	tm.observes(`{"event":"asked","child":"k2","request":"r1","kind":"input","text":"Which docs?"}`)
	tm.waitStatusOf("1:1", "teller  blocked")
	tm.waitSidebar("    ? Read the docs")
	t.Logf("a subagent's subagent asks:\n%s", tm.screen())
	tm.observes(`{"event":"settled","child":"k2","request":"r1"}`, `{"event":"child_ended","child":"k2","how":"failed","why":"no docs"}`)
	tm.waitSidebar("    ✗ Read the docs")
	tm.waitSidebar("      Survey the tests")
	tm.observes(`{"event":"children_left","running":[]}`)
	tm.waitSidebar("    ✓ Survey the tests")
	tm.waitStatusOf("1:1", "teller  done")
}

// The hooks of an agent may contradict each other, or start in the middle of a
// turn. The server has to go on, and show nothing at work that is not.
func TestAnUnknownAgentsNonsenseLeavesNothingStuck(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tm.observes(
		`{"event":"started"}`,
		`{"event":"child_started","child":"k1","about":"Survey the tests"}`,
		`{"event":"child_started","child":"k2","parent":"k1","about":"Read the docs"}`,
		`{"event":"child_ended","child":"k2","how":"completed"}`,
		`{"event":"child_ended","child":"k1","how":"completed"}`,
		`{"event":"child_started","child":"k1","parent":"k2","about":"Survey the tests"}`,
	)
	tm.waitSidebar("      Survey the tests")
	tm.observes(`{"event":"turn_ended","how":"interrupted"}`)
	tm.waitUntil("the subagent to have stopped", func(string) bool { return !strings.Contains(tm.agentStatus("1:1"), "working") })
}

func TestAnUnknownAgentsCallsAtOnceDoNotAnswerEachOther(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tm.observes(
		`{"event":"turn_started"}`,
		`{"event":"tool_started","tool":"shell"}`,
		`{"event":"tool_started","tool":"shell"}`,
		`{"event":"asked","kind":"permission","text":"Run make?","tool":"shell"}`,
		`{"event":"tool_ended","tool":"shell"}`,
	)
	tm.waitStatusOf("1:1", "teller  blocked")
	tm.staysFor(time.Second, "blocked", func() bool { return strings.Contains(tm.agentStatus("1:1"), "teller  blocked") })
	tm.observes(`{"event":"tool_ended","tool":"shell"}`)
	tm.waitStatusOf("1:1", "teller  working")
}

// A plugin keeps one floe running, and writes to it as things happen.
func TestAPluginStreamsWhatHappens(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tell := func(line string) {
		t.Helper()
		tm.play("1", playerRequest{Tell: line})
	}
	tell(`{"event":"started"}`)
	tm.waitStatusOf("1:1", "teller  idle")
	tell(`{"event":"turn_started"}`)
	tm.waitStatusOf("1:1", "teller  working")
	tell(`{"event":"no such thing"}`)
	tell(`{"event":"asked","kind":"input","text":"Which one?"}`)
	tm.waitStatusOf("1:1", "teller  blocked")
	tell(`{"event":"turn_ended","how":"interrupted"}`)
	tm.waitStatusOf("1:1", "teller  idle")
	tm.mustFloe("send-keys", "-t", "1:1", "exit", "enter")
	tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
}

// A server's plugin has the environment of whichever window started it, if any.
func TestAgentsOfOneServerShowInTheirOwnWindows(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tm.typeLine(playerProgram(t, "teller") + " " + plainPlayer)
	tm.waitUntil("a second teller", func(s string) bool { return strings.Count(s, "ready") == 2 })
	server := func(lines ...string) {
		t.Helper()
		tm.play(serverPlayer, playerRequest{
			Hook: `FLOE_PANE=1 "$FLOE_BIN" agent observe --kind teller --shared --pid $PPID`, Input: strings.Join(lines, "\n"),
		})
	}
	tm.startCodexServer("1")
	server(`{"event":"turn_started","conversation":"c1","pane":1}`, `{"event":"turn_started","conversation":"c2","pane":2}`,
		`{"event":"asked","conversation":"c2","pane":2,"text":"Sure?"}`)
	tm.waitStatusOf("1:1", "teller  working")
	tm.waitStatusOf("1:2", "teller  blocked")
	server(`{"event":"ended","conversation":"c1","pane":1}`)
	tm.waitUntil("the first to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
	tm.waitStatusOf("1:2", "teller  blocked")
}

func TestAMistakeInWhatIsObservedIsExplained(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	observe := func(input string, args ...string) ran {
		t.Helper()
		tm.env = append(tm.env, "FLOE_PANE=1")
		return tm.floe(input, append([]string{"agent", "observe", "--kind", "teller", "--conversation", "c1"}, args...)...)
	}
	const mixed = `{"event":"turn_started"}` + "\n" + `{"event":"turn_finished"}` + "\n" + `{"event":"asked","text":"Sure?"}`
	r := observe(mixed)
	if r.code != 2 || !strings.Contains(r.stderr, `line 2: unknown event "turn_finished" (want started, ended, prompted, turn_started`) || r.stdout != "" {
		t.Errorf("got %+v", r)
	}
	// The other lines count all the same.
	tm.waitStatusOf("1:1", "teller  blocked")

	if r := observe(`{"event":"settled"}`+"\n{", "--quiet"); r != (ran{}) {
		t.Errorf("--quiet: %+v", r)
	}
	tm.waitStatusOf("1:1", "teller  working")
	if r := observe("", "--quiet", "--no-such-flag"); r != (ran{}) {
		t.Errorf("--quiet with a mistake in the command: %+v", r)
	}

	r = tm.floe(`{"event":"started"}`, "agent", "observe", "--kind", "claude", "--pid", fmt.Sprint(os.Getpid()))
	if r.code != 2 || !strings.Contains(r.stderr, "floe agent install claude") {
		t.Errorf("for an agent with hooks of floe's: %+v", r)
	}
}

// Claude Code's own hooks and a plugin that calls it something else.
func TestAnotherNameForAnAgentWithHooksChangesNothing(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.does(1, "work")
	tm.waitStatusOf("1:1", "claude  working")
	tm.observes(`{"event":"turn_started"}`, `{"event":"asked","text":"Sure?"}`, `{"event":"ended"}`)
	tm.staysFor(time.Second, "working", func() bool { return strings.Contains(tm.agentStatus("1:1"), "claude  working") })
	tm.hook(1, `{"hook_event_name":"Stop","background_tasks":[]}`)
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "claude  idle")
}

// What an agent says of itself reaches scripts as that of any other.
func TestAPromptOfAnUnknownAgentIsFollowed(t *testing.T) {
	t.Parallel()
	tm := startTeller(t)
	tm.observes(`{"event":"turn_started","turn":"t1"}`)
	tm.waitStatusOf("1:1", "teller  working")
	events := tm.agentEvents("--steps")
	events()
	done := tm.promptWaits("now add a test")
	tm.observes(`{"event":"turn_ended","turn":"t1","how":"completed"}`, `{"event":"turn_started","turn":"t2"}`)
	tm.stillWaits(done, time.Second, "while its own turn goes on")
	tm.observes(`{"event":"turn_ended","turn":"t2","how":"failed","why":"` + overloaded + `"}`)
	tm.waitEnds(done, 5, "once its own turn failed")
	for _, want := range []string{"turn_ended completed", "turn_started <nil>", "turn_ended failed"} {
		ev := events()
		for ev["event"] == nil {
			ev = events()
		}
		if got := fmt.Sprint(ev["event"], " ", ev["how"]); got != want || ev["agent"].(map[string]any)["kind"] != "teller" {
			t.Fatalf("got %v, want %s", ev, want)
		}
	}
}

// Whoever wraps an agent can report on it under a name of its own.
func TestAnAgentUnderAnotherNameIsStillReadFromItsScreen(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "claude", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	tm.reportFrom(1, "idle", "wrapper", "")
	tm.waitStatusOf("1:1", "wrapper  idle")
	tm.does(1, "draw ask")
	tm.waitStatusOf("1:1", "wrapper  blocked")
	if r := tm.floe("", "agent", "prompt", "1:1", "go on"); r.code != 4 {
		t.Errorf("prompt: %+v; want exit 4 as it is waiting for an answer", r)
	}
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "wrapper  idle")
}
