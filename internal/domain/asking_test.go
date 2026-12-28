package domain

import (
	"strings"
	"testing"
)

func TestAnAgentThatAsksItsLeaderIsAtWorkForTheUser(t *testing.T) {
	a := Agent{Kind: "k", State: AgentBlocked, AsksLeader: true, Message: "Which?", Question: &Question{ID: "q"},
		Subagents: []Subagent{{ID: "s", State: AgentBlocked, Message: "Which?"}}}
	if a.Attention() || a.AsksUser() || a.Status() != "asks leader" {
		t.Errorf("attention %v, asks the user %v, status %q", a.Attention(), a.AsksUser(), a.Status())
	}
	got := a.ForUser()
	if got.State != AgentWorking || got.Message != "" || got.Subagents[0].State != AgentWorking {
		t.Errorf("shows as %+v", got)
	}
	if a.Subagents[0].State != AgentBlocked {
		t.Error("the agent itself was changed")
	}
	a.AsksLeader = false
	if !a.Attention() || a.Status() != "blocked" || a.ForUser().State != AgentBlocked {
		t.Errorf("the user's own: attention %v, status %q", a.Attention(), a.Status())
	}
}

func TestAQuestionIsToldWithHowToAnswerIt(t *testing.T) {
	js := planned(t)
	js.Begin(1, js.tick())
	task, _ := js.Task(1)
	q := &Question{ID: "ab", Items: []QuestionItem{
		{Text: "Which format?", Options: []QuestionOption{{Label: "CSV", Description: "for\nsheets"}, {Label: "Other", InWindow: true}}, FreeText: true},
		{Text: "Which columns?", Options: []QuestionOption{{Label: "All"}, {Label: "Some"}}, Multi: true},
	}}
	told := js.Tidings(nil, []Asked{{Task: task, Question: q}}, nil)
	for _, want := range []string{
		"[floe] The task \"api\"", "> Question 1: Which format?", "> 1. CSV: for sheets\n", "> 2. Other (only the user can pick it",
		"> Question 2: Which columns?", "--id ab ANSWER1 ANSWER2\n", `ANSWER1 is the number of an option or "text:SOME WORDS"`, "ANSWER2 is the number of an option or several, such as 1,2",
		"do not guess", "floe tells you of a question once",
	} {
		if !strings.Contains(told, want) {
			t.Errorf("no %q in:\n%s", want, told)
		}
	}
}

func TestOnlyOneWithAnAgentAsLeaderIsToldWhereQuestionsGo(t *testing.T) {
	js := planned(t)
	if brief := js.Brief(js.next(server.Pane, "api")); !strings.Contains(brief, questionsGo) {
		t.Errorf("not told:\n%s", brief)
	}
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: css}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	mine, _ := js.Find("mine", 0)
	if brief := js.Brief(mine); strings.Contains(brief, questionsGo) {
		t.Errorf("told of a leader there is not:\n%s", brief)
	}
}

func TestNewsOfADoneTaskSaysWhatToDoWithOpenQuestions(t *testing.T) {
	js := planned(t)
	js.Begin(1, js.tick())
	js.end(server.Pane, TaskDone, "ok, but which name?")
	const settle = "If a report leaves a question open"
	if told := js.Tidings(js.News(lead.Pane), nil, nil); !strings.Contains(told, settle) {
		t.Errorf("not said:\n%s", told)
	}
}

func TestALeaderIsRemindedInMidJobThatItCanAddTasks(t *testing.T) {
	js := planned(t)
	told := func() string { return js.Tidings(js.News(lead.Pane), nil, js.Finished(lead.Pane)) }
	const more = "add a task now"
	js.Begin(1, js.tick())
	js.end(server.Pane, TaskDone, "ok")
	if got := told(); strings.Count(got, more) != 1 {
		t.Errorf("not once in:\n%s", got)
	}
	js.Begin(2, js.tick())
	js.end(css.Pane, TaskDone, "ok")
	if got := told(); strings.Contains(got, more) {
		t.Errorf("once all is done:\n%s", got)
	}
}

func TestAnAgentCallsOnceForWhatItAsks(t *testing.T) {
	working := Agent{Kind: "k", State: AgentWorking}
	asks := Agent{Kind: "k", State: AgentBlocked}
	leader, hushed := asks, asks
	leader.AsksLeader, hushed.Hushed = true, true
	for _, c := range []struct {
		before, now Agent
		want        bool
	}{
		{working, asks, true}, {asks, asks, false}, {working, leader, false}, {leader, asks, true},
		{leader, hushed, false}, {hushed, leader, false}, {hushed, asks, true}, {asks, hushed, false},
	} {
		if got := c.now.Calls(c.before); got != c.want {
			t.Errorf("from %+v to %+v: %v", c.before, c.now, got)
		}
	}
}
