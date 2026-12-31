package e2e

import (
	"fmt"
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
