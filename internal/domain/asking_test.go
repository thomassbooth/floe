package domain

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func TestAnAgentThatAsksItsLeaderIsAtWorkForTheUser(t *testing.T) {
	a := Agent{Kind: "k", State: AgentBlocked, AsksLeader: true, Message: heard.Outside("Which?"), Question: heard.Outside(&Question{ID: "q"}),
		Subagents: []Subagent{{ID: "s", State: AgentBlocked, Message: heard.Outside("Which?")}}}
	if a.Attention() || a.AsksUser() || a.Status() != "asks leader" {
		t.Errorf("attention %v, asks the user %v, status %q", a.Attention(), a.AsksUser(), a.Status())
	}
	got := a.ForUser()
	if got.State != AgentWorking || got.Message.ForUser() != "" || got.Subagents[0].State != AgentWorking {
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
	told := js.Tidings(nil, []Asked{{Task: task, Question: heard.Outside(q)}}, nil, time.Time{})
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
	if brief := js.Brief(js.next(server.Pane, "api")); !strings.Contains(brief, questionsGo("'#1'")) {
		t.Errorf("not told:\n%s", brief)
	}
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: css}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	mine, _ := js.Find("mine", 0)
	if brief := js.Brief(mine); strings.Contains(brief, "Do not ask the user") {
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

func TestWhichTaskAnAgentsQuestionsAreAbout(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		says TaskState
		// ending is set in the turn that said so, and next once it was handed another task.
		ending, next bool
		want         TaskID
	}{
		"it works on one":                   {TaskWorking, false, false, 1},
		"it is done":                        {TaskDone, false, false, 0},
		"it has just said that it is done":  {TaskDone, true, false, 1},
		"it is stuck":                       {TaskStuck, false, false, 0},
		"it has just said that it is stuck": {TaskStuck, true, false, 1},
		"it has gone on to the next":        {TaskDone, true, true, 3},
	} {
		t.Run(name, func(t *testing.T) {
			js := planned(t)
			js.Begin(1, js.tick())
			if tc.says != TaskWorking {
				js.end(server.Pane, tc.says, "ok")
			}
			if tc.next {
				js.Begin(js.give("docs", server, "").ID, js.tick())
			}
			ended := map[PaneID]TaskID{}
			if tc.ending {
				ended[server.Pane] = 1
			}
			got := js.AskAbout(ended)
			if got[server.Pane].ID != tc.want || len(got) > 1 {
				t.Errorf("got %+v, want %d", got, tc.want)
			}
		})
	}
	js := planned(t)
	if got := js.AskAbout(map[PaneID]TaskID{server.Pane: 100}); len(got) != 0 {
		t.Errorf("of a task that was dropped: %+v", got)
	}
}

func TestWhoseRestCallsNobody(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		state   TaskState
		leads   bool
		dropped bool
		want    bool
	}{
		"done":                         {TaskDone, true, false, true},
		"checked":                      {TaskChecking, true, false, true},
		"reviewed":                     {TaskReviewing, true, false, true},
		"stuck":                        {TaskStuck, true, false, false},
		"at work":                      {TaskWorking, true, false, false},
		"done, and its leader is gone": {TaskDone, false, false, false},
		"done, and dropped since":      {TaskDone, true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			js := planned(t)
			js.at(1).State = tc.state
			id := TaskID(1)
			if tc.dropped {
				id = 100
			}
			if got := js.Hushes(id, func(pane PaneID) bool { return tc.leads && pane == lead.Pane }); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWhoseAQuestionIs(t *testing.T) {
	t.Parallel()
	at := func(d time.Duration) time.Time { return taskT0.Add(d) }
	of := func(who AskedOf) Standing { return Standing{Of: who} }
	// The user is called for what has just come to be theirs.
	users := Standing{Of: AskedOfUser, Called: true}
	patience := at(questionPatience)
	rests, works := LeaderView{State: AgentIdle}, LeaderView{State: AgentWorking}
	const start = 10 * time.Second
	told := func(times int) ToldView { return ToldView{Times: times, StartBy: at(start)} }
	began := ToldView{Times: 1, Began: true, StartBy: at(start)}
	for name, tc := range map[string]struct {
		view  AskView
		after time.Duration
		want  AskRuling
	}{
		"it may be a permission": {
			AskView{Unsure: true, Leader: rests}, 0, AskRuling{},
		},
		"what is not shown keeps what became of it": {
			AskView{Unsure: true, Leader: rests, Was: Standing{Of: AskedOfUser, Late: true, Called: true, Hushed: true}}, 0,
			AskRuling{Standing: Standing{Late: true, Called: true, Hushed: true}},
		},
		"there is no leader": {
			AskView{Leader: LeaderView{Closed: true}}, 0, AskRuling{Standing: users},
		},
		"it is new": {
			AskView{Leader: rests}, 0, AskRuling{Standing: of(AskedOfLeader), Tell: true, LookAt: patience},
		},
		"it is new and the leader works": {
			AskView{Leader: works}, 0, AskRuling{Standing: of(AskedOfLeader), Tell: true, LookAt: patience},
		},
		"the leader does not come to it for long": {
			AskView{Leader: works, Was: of(AskedOfLeader)}, questionPatience, AskRuling{Standing: of(AskedOfLeaderShown), Tell: true},
		},

		"it is not read yet": {
			AskView{Leader: rests, UnreadSince: at(0)}, time.Second, AskRuling{Standing: of(AskedOfLeader), Tell: true, LookAt: at(QuestionGrace)},
		},
		"it takes too long to read": {
			AskView{Leader: rests, UnreadSince: at(0), Was: of(AskedOfLeader)}, QuestionGrace,
			AskRuling{Standing: Standing{Of: AskedOfUser, Late: true, Called: true}},
		},
		"it was read too late": {
			AskView{Leader: rests, Was: Standing{Of: AskedOfUser, Late: true, Called: true}}, time.Minute,
			AskRuling{Standing: Standing{Of: AskedOfUser, Late: true, Called: true}},
		},

		"the leader was just told": {
			AskView{Leader: rests, Told: told(1), Was: of(AskedOfLeader)}, time.Second, AskRuling{Standing: of(AskedOfLeader), LookAt: at(start)},
		},
		"the leader never began": {
			AskView{Leader: rests, Told: told(1), Was: of(AskedOfLeader)}, start, AskRuling{Standing: of(AskedOfLeader), Tell: true, LookAt: patience},
		},
		"the leader never began the second time either": {
			AskView{Leader: rests, Told: told(questionTells), Was: of(AskedOfLeader)}, start, AskRuling{Standing: users},
		},
		"the leader works on it": {
			AskView{Leader: works, Told: began, Was: of(AskedOfLeader)}, time.Minute, AskRuling{Standing: of(AskedOfLeader), LookAt: patience},
		},
		"the leader works on it for long": {
			AskView{Leader: works, Told: began, Was: of(AskedOfLeader)}, questionPatience, AskRuling{Standing: of(AskedOfLeaderShown)},
		},
		"the leader asks something itself": {
			AskView{Leader: LeaderView{State: AgentBlocked}, Told: began, Was: of(AskedOfLeader)}, time.Minute, AskRuling{Standing: of(AskedOfLeader), LookAt: patience},
		},
		"the leader rests without an answer": {
			AskView{Leader: rests, Told: began, Was: of(AskedOfLeader)}, time.Minute, AskRuling{Standing: of(AskedOfLeaderShown), Rested: true},
		},
		"another took the place of the leader": {
			AskView{Leader: rests, Told: ToldView{Times: 2, Another: true, Began: true, Rested: true}, Was: of(AskedOfLeaderShown)}, time.Minute,
			AskRuling{Standing: of(AskedOfLeader), Tell: true, Untold: true, LookAt: patience},
		},

		"the turn of the leader failed on it": {
			AskView{Leader: LeaderView{State: AgentIdle, Failed: true}, Told: began, Was: of(AskedOfLeader)}, time.Minute,
			AskRuling{Standing: users, Untold: true},
		},
		"a later turn of the leader failed": {
			AskView{Leader: LeaderView{State: AgentIdle, Failed: true}, Told: ToldView{Times: 1, Began: true, Rested: true}, Was: of(AskedOfLeaderShown)}, time.Minute,
			AskRuling{Standing: users},
		},
		"floe cannot type to the leader": {
			AskView{Leader: LeaderView{State: AgentQuiet}, Was: of(AskedOfLeader)}, 0, AskRuling{Standing: users},
		},

		"the leader has just gone": {
			AskView{Was: of(AskedOfLeaderShown)}, time.Minute,
			AskRuling{Standing: of(AskedOfLeaderShown), Absent: true, LookAt: at(time.Minute + TaskGrace)},
		},
		"it is new and the leader has just gone": {
			AskView{Leader: LeaderView{AbsentSince: at(0)}}, time.Second,
			AskRuling{Standing: of(AskedOfLeader), Absent: true, LookAt: at(TaskGrace)},
		},
		"the leader is gone": {
			AskView{Leader: LeaderView{AbsentSince: at(0)}, Was: of(AskedOfLeader)}, TaskGrace, AskRuling{Standing: users},
		},

		"it stays the user's": {
			AskView{Leader: LeaderView{Closed: true}, Was: users}, time.Minute, AskRuling{Standing: users},
		},
		"it is the user's again": {
			AskView{Leader: LeaderView{Closed: true}, Was: Standing{Of: AskedOfLeader, Called: true}}, time.Minute,
			AskRuling{Standing: Standing{Of: AskedOfUser, Called: true, Hushed: true}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.view.Since = at(0)
			if got := tc.view.Decide(at(tc.after)); got != tc.want {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestHowAQuestionShows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		standing       Standing
		leader, hushed bool
	}{
		{Standing{Of: AskedOfNobody, Hushed: true}, false, false},
		{Standing{Of: AskedOfUser}, false, false},
		{Standing{Of: AskedOfUser, Hushed: true}, false, true},
		{Standing{Of: AskedOfLeader, Hushed: true}, true, false},
		{Standing{Of: AskedOfLeaderShown}, false, true},
	} {
		if leader, hushed := tc.standing.Shows(); leader != tc.leader || hushed != tc.hushed {
			t.Errorf("%+v shows as for the leader %v, hushed %v", tc.standing, leader, hushed)
		}
	}
}
