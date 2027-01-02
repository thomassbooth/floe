package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// replier has an agent in pane 1 that is answered by the ID of its requests.
type replier struct{ *asker }

func repliesTo(t *testing.T) *replier {
	h := start(t, newFakeHost())
	a := &replier{&asker{harness: h, viewer: twoWindows(h), script: h.connect(), agent: h.agentIn(1, "c")}}
	h.host.setBusy(1, true)
	a.agent.says(observed.PromptTaken{})
	return a
}

func which(text string) *domain.Question {
	return &domain.Question{Kind: domain.QuestionPermission, Items: []domain.QuestionItem{{
		Text: text, Options: []domain.QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}}}
}

// asked has who ask something, and returns the question that floe shows then.
func (r *replier) asked(who *paneAgent, request agent.RequestID, text string) *domain.Question {
	r.t.Helper()
	if res := who.send(domain.ObserveAgent{Question: which(text)}, observed.Asked{Request: request, Kind: agent.Permission, Text: text}); res.Err != nil {
		r.t.Fatal(res.Err)
	}
	return r.shows(text)
}

// shows waits until floe shows a question.
func (r *replier) shows(text string) *domain.Question {
	r.t.Helper()
	return agentOf(r.t, r.viewer, 1, func(ag domain.Agent) bool {
		return ag.State == domain.AgentBlocked && ag.Question.Any() && ag.Question.ForUser().Items[0].Text == text
	}).Question.ForUser()
}

// passed waits for the answer that a client is to pass on.
func (r *replier) passed(c *testClient) domain.PassAnswer {
	r.t.Helper()
	for {
		if p, ok := c.next().(domain.PassAnswer); ok {
			return p
		}
	}
}

func (r *replier) results(c *testClient, id string, how domain.AnswerOutcome, why string) domain.Result {
	r.t.Helper()
	return result(r.t, c.c.Request(domain.AnswerPassed{ID: id, How: how, Why: why}))
}

// is waits until the agent is in a state and nothing it asks can be answered.
func (r *replier) is(want domain.AgentState) {
	r.t.Helper()
	agentOf(r.t, r.viewer, 1, func(ag domain.Agent) bool { return ag.State == want && !ag.Question.Any() })
}

func TestARequestIsAnsweredByItsID(t *testing.T) {
	t.Parallel()
	a := repliesTo(t)
	q := a.asked(a.agent, "r1", "make?")
	reply := a.answer(q.ID, 2)
	p := a.passed(a.agent.c)
	if p.Conversation != "c" || p.Child != "" || p.Request != "r1" || p.Answers[0].Picks[0] != 2 {
		t.Fatalf("passed on %+v", p)
	}
	a.refused(a.answer(q.ID, 1), "already")
	// Only the one that was asked can say what came of it.
	if r := a.results(a.script, p.ID, domain.AnswerAccepted, ""); r.Err == nil {
		t.Fatal("another client's word was taken")
	}
	if r := a.results(a.agent.c, "x"+p.ID, domain.AnswerAccepted, ""); r.Err == nil {
		t.Fatal("the result of another answer was taken")
	}
	if r := a.results(a.agent.c, p.ID, domain.AnswerAccepted, ""); r.Err != nil {
		t.Fatal(r.Err)
	}
	if r := result(t, reply); r.Err != nil {
		t.Fatal(r.Err)
	}
	a.is(domain.AgentWorking)
	a.refused(a.answer(q.ID, 1), "no longer asks")
	// The agent's own word comes after that.
	if r := a.agent.send(domain.ObserveAgent{}, observed.Settled{Request: "r1"}); r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := a.host.typed(1); got != "" {
		t.Fatalf("typed %q", got)
	}
}

func TestWhatComesOfAnAnswerThatIsNotTaken(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		end   func(*replier, domain.PassAnswer)
		says  string
		still bool // the question can be answered again
	}{
		"refused": {func(a *replier, p domain.PassAnswer) {
			a.results(a.agent.c, p.ID, domain.AnswerRefused, "not today")
		}, "not today", true},
		"settled elsewhere": {func(a *replier, p domain.PassAnswer) {
			a.agent.says(observed.Settled{Request: "r1"})
			a.results(a.agent.c, p.ID, domain.AnswerLate, "")
		}, "no longer asks", false},
		"settled unheard": {func(a *replier, p domain.PassAnswer) {
			a.results(a.agent.c, p.ID, domain.AnswerLate, "")
		}, "no longer asks", false},
		"no word": {func(a *replier, _ domain.PassAnswer) { a.clock.advance(replyWithin) }, "does not say", true},
		"the plugin dies": {func(a *replier, _ domain.PassAnswer) {
			a.agent.c.c.Close()
		}, "connection to the agent was lost", false},
		"the window closes": {func(a *replier, _ domain.PassAnswer) { a.host.Kill(1) }, "window has closed", false},
		"the server ends":   {func(a *replier, _ domain.PassAnswer) { a.cancel() }, "stopped", false},
	} {
		t.Run(name, func(t *testing.T) {
			a := repliesTo(t)
			q := a.asked(a.agent, "r1", "make?")
			reply := a.answer(q.ID, 1)
			tc.end(a, a.passed(a.agent.c))
			a.refused(reply, tc.says)
			if tc.still {
				again := a.answer(q.ID, 1)
				p := a.passed(a.agent.c)
				a.results(a.agent.c, p.ID, domain.AnswerAccepted, "")
				if r := result(t, again); r.Err != nil {
					t.Fatal(r.Err)
				}
			}
		})
	}
}

func TestAnAnswerNeverReachesAnotherRequest(t *testing.T) {
	t.Parallel()
	a := repliesTo(t)
	first := a.asked(a.agent, "r1", "make?")
	// The same request in other words is another question.
	if r := a.agent.send(domain.ObserveAgent{Question: which("make all?")}, observed.Asked{Request: "r1", Kind: agent.Permission, Text: "make?"}); r.Err != nil {
		t.Fatal(r.Err)
	}
	second := a.shows("make all?")
	a.refused(a.answer(first.ID, 1), "no longer asks")
	// So is the same in the words of another request.
	a.agent.says(observed.Settled{Request: "r1"})
	a.is(domain.AgentWorking)
	third := a.asked(a.agent, "r2", "make all?")
	if third.ID == second.ID {
		t.Fatal("two requests have one ID")
	}
	a.refused(a.answer(second.ID, 1), "no longer asks")
	a.answer(third.ID, 1)
	if p := a.passed(a.agent.c); p.Request != "r2" {
		t.Fatalf("answered %+v", p)
	}
}

func TestTheQuestionIsThatOfTheTextInTheWindow(t *testing.T) {
	t.Parallel()
	a := repliesTo(t)
	q := a.asked(a.agent, "r1", "make?")
	if r := a.agent.send(domain.ObserveAgent{Question: which("rm?")}, observed.Asked{Request: "r2", Kind: agent.Permission, Text: "rm?"}); r.Err != nil {
		t.Fatal(r.Err)
	}
	a.answer(q.ID, 1)
	p := a.passed(a.agent.c)
	if p.Request != "r1" {
		t.Fatalf("answered %+v", p)
	}
	a.results(a.agent.c, p.ID, domain.AnswerAccepted, "")
	a.shows("rm?")
	// One that cannot be answered from outside leaves none.
	a.agent.says(observed.Settled{Request: "r2"}, observed.Asked{Request: "r3", Kind: agent.Permission, Text: "sudo?"})
	a.is(domain.AgentBlocked)
}

func TestASubagentIsAnsweredToo(t *testing.T) {
	t.Parallel()
	a := repliesTo(t)
	sub := a.agent.child("sub")
	sub.says(observed.Began{})
	q := a.asked(sub, "r1", "make?")
	reply := a.answer(q.ID, 1)
	p := a.passed(a.agent.c)
	if p.Child != "sub" || p.Conversation != "c" {
		t.Fatalf("passed on %+v", p)
	}
	a.results(a.agent.c, p.ID, domain.AnswerAccepted, "")
	if r := result(t, reply); r.Err != nil {
		t.Fatal(r.Err)
	}
}

func TestARequestWithoutItsPluginIsLeftToTheWindow(t *testing.T) {
	t.Parallel()
	a := repliesTo(t)
	q := a.asked(a.agent, "r1", "make?")
	a.agent.c.c.Close()
	a.is(domain.AgentBlocked)
	a.refused(a.answer(q.ID, 1), "no longer asks")
	// The plugin's next connection tells of it again.
	a.agent.c = a.connect()
	q = a.asked(a.agent, "r1", "make?")
	a.answer(q.ID, 1)
	if p := a.passed(a.agent.c); p.Request != "r1" {
		t.Fatalf("passed on %+v", p)
	}
}

func TestWhoeverTypesInTheWindowIsNotInterrupted(t *testing.T) {
	t.Parallel()
	a := repliesTo(t)
	q := a.asked(a.agent, "r1", "make?")
	a.script.apply(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: domain.KeyDown}}}})
	a.sync()
	a.refused(a.answer(q.ID, 1), "someone is typing")
	a.clock.advance(typingQuiet + time.Millisecond)
	a.answer(q.ID, 1)
	a.passed(a.agent.c)
}
