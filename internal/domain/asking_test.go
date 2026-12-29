package domain

import (
	"slices"
	"strings"
	"testing"
	"time"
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
	told := js.Tidings(nil, []Asked{{Task: task, Question: q}}, nil, time.Time{})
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
	if told := js.Tidings(js.News(lead.Pane), nil, nil, time.Time{}); !strings.Contains(told, settle) {
		t.Errorf("not said:\n%s", told)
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

func TestWhichTaskAnAnswerCountsFor(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		does  func(js *jobsAt)
		about TaskID
		want  TaskID
	}{
		"what it asks is about one":     {func(*jobsAt) {}, 7, 7},
		"it has none":                   {func(*jobsAt) {}, 0, 0},
		"it works on one":               {func(js *jobsAt) { js.Begin(1, js.tick()) }, 0, 1},
		"its last one is stuck":         {func(js *jobsAt) { js.Begin(1, js.tick()); js.end(server.Pane, TaskStuck, "which?") }, 0, 1},
		"its last one is done":          {func(js *jobsAt) { js.Begin(1, js.tick()); js.end(server.Pane, TaskDone, "ok") }, 0, 0},
		"what it asks is about another": {func(js *jobsAt) { js.Begin(1, js.tick()) }, 2, 2},
	} {
		t.Run(name, func(t *testing.T) {
			js := planned(t)
			tc.does(js)
			if got := js.AskedFor(server.Pane, tc.about); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestWhichQuestionsEndALeadersWait(t *testing.T) {
	t.Parallel()
	asked := func(id TaskID, job JobID) Asked { return Asked{Task: Task{ID: id, Job: job}} }
	one, two, other := asked(1, 1), asked(2, 1), asked(3, 2)
	for name, tc := range map[string]struct {
		untold, all []Asked
		task        TaskID
		job         JobID
		want        []TaskID
	}{
		"nothing is asked":                {nil, nil, 1, 0, nil},
		"one it knows of, of the task":    {nil, []Asked{one, two, other}, 1, 0, []TaskID{1}},
		"those it knows of, of the job":   {nil, []Asked{one, two, other}, 0, 1, []TaskID{1, 2}},
		"one it knows of, of others":      {nil, []Asked{two, other}, 1, 0, nil},
		"one it is to hear of, of others": {[]Asked{other}, []Asked{one, other}, 1, 0, []TaskID{3}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []TaskID
			for _, a := range EndsWait(tc.untold, tc.all, tc.task, tc.job) {
				got = append(got, a.Task.ID)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
