package domain

import (
	"strings"
	"testing"
)

// chain has agents in windows 1 to n, each of which works for the one before it.
func chain(t *testing.T, n int) (*Server, []PaneID) {
	t.Helper()
	server := NewServer()
	sess, err := server.CreateSession("work")
	if err != nil {
		t.Fatal(err)
	}
	sess.SetArea(Rect{W: 80, H: 24})
	var panes []PaneID
	for i := range n {
		w, err := sess.OpenAt("sh", server.NewPaneID(), Rect{})
		if err != nil {
			t.Fatal(err)
		}
		sess.windows[w.ID].Agent = Agent{Kind: "claude", State: AgentIdle}
		if i > 0 {
			sess.windows[w.ID].Leader = panes[i-1]
		}
		panes = append(panes, w.Pane)
	}
	return server, panes
}

func (s *Server) leaderOf(pane PaneID) PaneID {
	w, _ := s.WindowOfPane(pane)
	return w.Leader
}

func TestWhoMayLeadAndWorkForWhom(t *testing.T) {
	says := func(what string, err error, want string) {
		t.Helper()
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}
	server, p := chain(t, 3)
	alone := func() PaneID {
		w, err := server.sessionNamed(t, "work").OpenAt("sh", server.NewPaneID(), Rect{})
		if err != nil {
			t.Fatal(err)
		}
		server.sessionNamed(t, "work").windows[w.ID].Agent = Agent{Kind: "claude", State: AgentIdle}
		return w.Pane
	}
	other := alone()
	says("the top", server.MayLead(p[0]), "")
	says("the middle", server.MayLead(p[1]), "")
	says("the deepest", server.MayLead(p[2]), "do the work yourself")
	says("another for the middle", server.MayWorkFor(other, p[1]), "")
	says("another for the deepest", server.MayWorkFor(other, p[2]), "do the work yourself")
	says("the top for the middle", server.MayWorkFor(p[0], p[1]), "is above you")
	says("the top with two levels for another", server.MayWorkFor(p[0], other), "too many levels")
	says("one that leads for the top", server.MayWorkFor(p[1], other), "")

	// What is refused is not assigned either.
	server.Assign(other, p[2])
	server.Assign(p[0], p[1])
	server.Assign(p[0], other)
	if server.leaderOf(other) != 0 || server.leaderOf(p[0]) != 0 {
		t.Errorf("they work for %d and %d", server.leaderOf(other), server.leaderOf(p[0]))
	}
	// One that leads takes its agents along.
	server.Assign(p[1], other)
	if server.leaderOf(p[1]) != other || server.leaderOf(p[2]) != p[1] {
		t.Errorf("they work for %d and %d", server.leaderOf(p[1]), server.leaderOf(p[2]))
	}
}

func TestAnAgentMovesUpOnceTheOneAboveItIsGone(t *testing.T) {
	server, p := chain(t, 3)
	sess := server.sessionNamed(t, "work")
	for _, w := range sess.windows {
		if w.Pane == p[0] {
			w.Agent = Agent{} // its window is a shell again
		}
	}
	if err := server.MayLead(p[2]); err != nil {
		t.Error(err)
	}
}

func TestJobsOfOldThatGoInACircle(t *testing.T) {
	server, p := chain(t, 2)
	sess := server.sessionNamed(t, "work")
	for _, w := range sess.windows {
		if w.Pane == p[0] {
			w.Leader = p[1]
		}
	}
	_ = server.MayLead(p[0]) // it comes to an end
	_ = server.MayWorkFor(p[0], p[1])
}

func (s *Server) sessionNamed(t *testing.T, name string) *Session {
	t.Helper()
	for _, sess := range s.Sessions() {
		if sess.Name() == name {
			return sess
		}
	}
	t.Fatalf("no session %q", name)
	return nil
}

func another(name string) JobSpec {
	return JobSpec{Name: name, Goal: "Something else", Tasks: []TaskSpec{{Name: name + "-task", Agent: []string{"pi"}, Prompt: "do it"}}}
}

func TestAnAgentLeadsOneJobAtATime(t *testing.T) {
	js := newJobsAt(t)
	js.applies(export(), lead, true)
	for _, want := range []string{`still leads the job "csv-export"`, "to its file, and apply that again", "leader: COMMAND"} {
		js.wontApply(want, another("docs"), lead, true)
	}
	// Tasks it gives by hand are part of the one it has.
	if got := js.give("extra", server, ""); got.Job != 1 || len(js.List()) != 1 {
		t.Errorf("got %+v", js.List())
	}
	// For another goal it has a leader opened, or nobody lead.
	led := another("docs")
	led.Leader = []string{"claude"}
	js.wontApply("one job at a time", led, lead, true)
	if j := js.applies(led, lead, false); j.Leader.Pane == lead.Pane || j.Leader.IsUser() {
		t.Errorf("%+v leads", j.Leader)
	}
	if j := js.applies(another("site"), lead, false); !j.Leader.IsUser() {
		t.Errorf("%+v leads", j.Leader)
	}
}

func TestOnceItsJobIsDoneAnAgentLeadsAnother(t *testing.T) {
	js, first := finished(t)
	js.applies(another("docs"), lead, true)

	// The first cannot be opened again meanwhile, whoever asks.
	more := export()
	more.Tasks = append(more.Tasks, TaskSpec{Name: "docs", Agent: []string{"pi"}, Prompt: "write them"})
	js.wontApply(`still leads the job "docs"`, more, lead, false)
	js.wontApply(`still leads the job "docs"`, more, Party{}, false)
	js.wontApply(`still leads the job "docs"`, export(), lead, false) // its check would run again

	docs, _ := js.Find("docs-task", 0)
	js.Begin(docs.ID, js.tick())
	js.end(docs.Agent.Pane, TaskDone, "ok")
	if j := js.applies(more, lead, false); j.ID != first.ID || len(j.Tasks) != 3 {
		t.Errorf("got %+v", j)
	}
}

func TestTasksGivenByHandAreAJobToo(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.wontApply(`the job that its task "api" is part of`, export(), lead, true)
	js.wontApply("floe task give", export(), lead, true)
	js.end(server.Pane, TaskDone, "ok")
	js.applies(export(), lead, true)
}

func TestAStoppedTaskOfAJobThatIsOverIsNotGivenAgainBesideAnother(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(another("docs"), lead, true)
	js.Begin(j.Tasks[0].ID, js.tick())
	js.Stop(j.Tasks[0].ID, "it was interrupted", js.tick())
	for _, n := range js.News(lead.Pane) {
		js.Hear(n.ID, n.Since)
	}
	js.applies(export(), lead, true)
	js.refused(`still leads the job "csv-export"`, Task{Name: "docs-task", Prompt: "again", Agent: server}, lead, "")
}

func TestAnAgentWhoseTaskIsNotDoneStartsNoJob(t *testing.T) {
	for state, want := range map[TaskState]string{TaskWaiting: "is waiting", TaskWorking: "while it works", TaskStuck: "is stuck"} {
		js := newJobsAt(t)
		own := js.give("api", server, "")
		if state != TaskWaiting {
			js.Begin(own.ID, js.tick())
		}
		if state == TaskStuck {
			js.end(server.Pane, TaskStuck, "which port?")
		}
		js.wontApply(want, export(), server, true)
		js.refused(want, Task{Name: "x", Prompt: "y", Agent: css}, server, "")
	}
	for name, end := range map[string]func(*jobsAt, Task){
		"done":    func(js *jobsAt, own Task) { js.end(server.Pane, TaskDone, "ok") },
		"stopped": func(js *jobsAt, own Task) { js.Stop(own.ID, "it was interrupted", js.tick()) },
	} {
		js := newJobsAt(t)
		own := js.give("api", server, "")
		js.Begin(own.ID, js.tick())
		end(js, own)
		if j := js.applies(export(), server, true); j.Leader != server {
			t.Errorf("%s: %+v leads", name, j.Leader)
		}
	}
}

func TestWhoeverTakesAJobOverLeadsNoOther(t *testing.T) {
	js := newJobsAt(t)
	js.applies(export(), lead, true)
	js.applies(another("docs"), css, true)
	js.Closed(lead.Pane, js.tick())
	js.wontApply(`still leads the job "docs"`, export(), css, true)
	js.applies(export(), server, true)
}

func TestJobsOfOldWithOneLeaderGoOn(t *testing.T) {
	js := newJobsAt(t)
	js.Restore([]Job{
		{ID: 1, Name: "csv-export", Goal: "x", Leader: lead},
		{ID: 2, Name: "docs", Goal: "y", Leader: lead},
	}, js.tick())
	for _, name := range []string{"csv-export", "docs"} {
		if j := js.applies(another(name), lead, false); len(j.Tasks) != 1 || j.Leader != lead {
			t.Errorf("%s: %+v", name, j)
		}
	}
	js.wontApply("one job at a time", another("site"), lead, true)
}
