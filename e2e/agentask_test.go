package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoClaudes has Claude Code in window 1 and in window 2, which is focused.
func twoClaudes(t *testing.T) *term {
	t.Helper()
	tm := startClaude(t)
	tm.leaveWindow()
	tm.waitPrompts(1)
	tm.typeLine(playerProgram(t, "claude"))
	tm.waitStatusOf("1:2", "idle")
	return tm
}

// askOther has the agent in window 2 ask the one in window 1.
func (tm *term) askOther(question string) <-chan string {
	tm.t.Helper()
	done := make(chan string, 1)
	go func() {
		done <- tm.play("2", playerRequest{Args: []string{"agent", "ask", "1:1", question, "--timeout", patienceFlag}})
	}()
	tm.waitFor(question)
	return done
}

func TestAnAgentAsksAnotherAndGetsItsAnswer(t *testing.T) {
	t.Parallel()
	tm := twoClaudes(t)
	done := tm.askOther("how many tests fail?")
	// Without its spaces, as the window breaks the line where it will.
	for _, says := range []string{"claudeinfloewindow1:2", "notfromtheuser"} {
		if s := strings.Join(strings.Fields(tm.mustFloe("agent", "read", "1:1")), ""); !strings.Contains(s, says) {
			t.Errorf("it is not told %q:\n%s", says, s)
		}
	}
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	if r := tm.tryPlay("1", playerRequest{Args: []string{"agent", "ask", "1:2", "and you?"}}); !r.Failed || !strings.Contains(r.Err, "cannot ask one until it is done") {
		t.Errorf("an agent that is asked asks back: %+v", r)
	}
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p1","last_assistant_message":"Two:\n- a\n- b"}`)
	if got := <-done; got != "Two:\n- a\n- b\n" {
		t.Errorf("the answer: %q", got)
	}
}

func TestAnAnswerThatIsNotHandedOverIsReadFromTheScreen(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	r := tm.floe("", "agent", "ask", "1:1", "how many?", "--timeout", patienceFlag)
	if r.code != 0 || !strings.Contains(r.stdout, "got: how many?") || !strings.Contains(r.stderr, "did not hand over its answer") {
		t.Errorf("got %+v", r)
	}
}

func TestAQuestionIsRefusedLikeAPrompt(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.expectExit(1, "no agent is running", "agent", "ask", "1:1", "how many?")
	tm.expectExit(2, "the question is empty", "agent", "ask", "1:1", " ")
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.expectExit(4, "Allow it?", "agent", "ask", "1:1", "block", "--timeout", patienceFlag)
	tm.expectExit(4, "Allow it?", "agent", "ask", "1:1", "how many?")
}

// askFromOutside has a script outside floe ask the agent in window 1, until the question is in.
func (tm *term) askFromOutside(question string) <-chan ran {
	tm.t.Helper()
	done := make(chan ran, 1)
	go func() { done <- tm.floe("", "agent", "ask", "1:1", question, "--timeout", patienceFlag) }()
	tm.waitFor(question)
	return done
}

func TestEachWhoAsksGetsTheAnswerToTheirQuestion(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	port := tm.askFromOutside("which port?")
	user := tm.askFromOutside("which user?")
	for id, turn := range [][2]string{{"which port?", "port 8080"}, {"hello", "hi"}, {"which user?", "user floe"}} {
		tm.hook(1, fmt.Sprintf(`{"hook_event_name":"UserPromptSubmit","prompt_id":"p%d","prompt":%q}`, id, turn[0]))
		tm.hook(1, fmt.Sprintf(`{"hook_event_name":"Stop","prompt_id":"p%d","last_assistant_message":%q}`, id, turn[1]))
	}
	if r := <-port; r.code != 0 || r.stdout != "port 8080\n" {
		t.Errorf("which port: %+v", r)
	}
	if r := <-user; r.code != 0 || r.stdout != "user floe\n" {
		t.Errorf("which user: %+v", r)
	}
}

func TestAnAnswerIsNotWhatAnEarlierSubagentFound(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1"}`)
	tm.hook(1, surveyLaunched)
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p1"}`)
	asked := tm.askFromOutside("which port?")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p2"}`)
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p2","last_assistant_message":"port 8080"}`)
	tm.hook(1, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`)
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p3"}`)
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p3","last_assistant_message":"two tests fail"}`)
	if r := <-asked; r.code != 0 || r.stdout != "port 8080\n" {
		t.Errorf("got %+v", r)
	}
}

func TestAQuestionThatJoinsATurnDoesNotAnswerTheOneBefore(t *testing.T) {
	t.Parallel()
	tm := startClaude(t)
	port := tm.askFromOutside("which port?")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1","prompt":"which port?"}`)
	user := tm.askFromOutside("which user?")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt_id":"p1","prompt":"which user?"}`)
	tm.hook(1, `{"hook_event_name":"Stop","prompt_id":"p1","last_assistant_message":"user floe"}`)
	if r := <-port; r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "cannot tell which answer") {
		t.Errorf("which port: %+v", r)
	}
	if r := <-user; r.code != 0 || r.stdout != "user floe\n" {
		t.Errorf("which user: %+v", r)
	}
}

// Antigravity says the last question again in the turn that its subagent wakes it for.
func TestAskWaitsForTheSubagentOfAnAgentThatRepeatsTheQuestion(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "agy", "HOOKING "+plainPlayer, "ready")
	commands := tm.installedHooks("antigravity", ".gemini/config/hooks.json")
	transcript := filepath.Join(t.TempDir(), "transcript.jsonl")
	hook := func(conversation, event, rest string) {
		t.Helper()
		tm.play("1", playerRequest{Hook: commands[event], Input: fmt.Sprintf(`{"hookEventName":%q,"conversationId":%q,"rootConversationId":"c1","cwd":"/","transcriptPath":%q,%s}`, event, conversation, transcript, rest)})
	}
	begins := func(conversation, asked string) {
		t.Helper()
		hook(conversation, "PreInvocation", fmt.Sprintf(`"invocationNum":0,"lastUserInput":%q`, asked))
	}
	ends := func(conversation, said string) {
		t.Helper()
		if err := os.WriteFile(transcript, []byte(fmt.Sprintf(`{"source":"MODEL","type":"PLANNER_RESPONSE","content":%q}`+"\n", said)), 0o644); err != nil {
			t.Fatal(err)
		}
		hook(conversation, "Stop", `"terminationReason":"NO_TOOL_CALL"`)
	}
	begins("c1", "hello")
	ends("c1", "hi")

	asked := tm.askFromOutside("which port?")
	begins("c1", "which port?")
	begins("k1", "Find the port")
	ends("c1", "A subagent looks into it.")
	ends("k1", "It is 8080.")
	begins("c1", "which port?")
	ends("c1", "port 8080")
	if r := <-asked; r.code != 0 || r.stdout != "port 8080\n" {
		t.Errorf("got %+v", r)
	}
}
