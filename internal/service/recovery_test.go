package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

const carryOn = "floe was restarted while you worked on your task"

var hadBefore = domain.Conversation{Kind: "claude", ID: "c1"}

// restarted is floe as it starts again with a job that is at work on api, in pane 2, for
// which button waits, in pane 3. Its leader is in pane 1.
func restarted(t *testing.T, conversation domain.Conversation, change func(*domain.Job)) (*harness, *testClient) {
	t.Helper()
	party := func(name string, w domain.WindowID) domain.Party {
		return domain.Party{Name: heard.Outside(name), Session: "work", Window: w}
	}
	began := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	job := domain.Job{ID: 1, Name: "csv-export", Goal: "x", Leader: party("lead", 1), Tasks: []domain.Task{
		{ID: 1, Name: "api", Prompt: "build it", State: domain.TaskWorking, Begun: began, Agent: party("api", 2), Command: []string{"codex", "--full"}, Dir: "/src"},
		{ID: 2, Name: "button", Prompt: "add it", State: domain.TaskWaiting, After: []domain.TaskID{1}, Agent: party("button", 3), Command: []string{"codex"}},
	}}
	if change != nil {
		change(&job)
	}
	window := func(id domain.WindowID, c domain.Conversation) domain.SavedWindow {
		return domain.SavedWindow{ID: id, Frame: domain.Rect{W: 40, H: 24}, Conversation: c}
	}
	h := startWith(t, newFakeHost(), Options{Jobs: &fakeJobs{loaded: []domain.Job{job}}, Store: &fakeStore{loaded: []domain.SavedSession{{
		Name: "work", Area: domain.Rect{W: 120, H: 24},
		Windows: []domain.SavedWindow{window(1, domain.Conversation{}), window(2, conversation), window(3, domain.Conversation{})},
	}}}})
	c := h.connect()
	c.must(domain.ListJobs{})
	return h, c
}

// shows has an agent show at rest in a pane, in a conversation.
func (h *harness) shows(pane domain.PaneID, conversation string) {
	h.t.Helper()
	h.host.setBusy(pane, true)
	h.agents[pane] = h.agentIn(pane, conversation)
	h.agents[pane].says(observed.Began{})
}

func TestATaskCarriesOnOnceItsAgentIsBack(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, hadBefore, nil)
	h.pass(c, time.Minute)
	h.typedNothing(2, 0)
	if got := c.task("api"); got.State != domain.TaskWorking {
		t.Fatalf("it is %s: %s", got.State, got.Report)
	}
	h.shows(1, "lead")
	h.shows(2, "c1")
	h.types(2, 1, carryOn)
	h.types(1, 1, `"api" carries on`)
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	// The agent of the next task never had a turn, so floe starts it anew.
	h.types(3, 1, "codex")
	h.shows(3, "")
	h.types(3, 2, "> GET /x")
	h.pass(c, 9*time.Second)
	h.typedNothing(2, 1)
	h.typedNothing(3, 2)
}

func TestATaskWhoseAgentIsNotBackBeginsAgain(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, domain.Conversation{}, nil)
	h.typedNothing(2, 0)
	h.pass(c, 3*time.Second)
	h.types(2, 1, "cd /src && codex --full")
	h.pass(c, time.Minute)
	h.typedNothing(2, 1)
	h.shows(1, "")
	h.shows(2, "")
	h.types(2, 2, "Its work may be in this folder")
	h.types(1, 1, `"api" begins again`)
	h.pass(c, time.Second)
	h.typedNothing(2, 2)
	h.typedNothing(3, 0)
}

func TestATaskGivenByHandStopsIfItsAgentIsNotBack(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, domain.Conversation{}, func(j *domain.Job) { j.Tasks[0].Command = nil })
	eventually(t, func() bool { return c.task("api").State == domain.TaskStopped })
	h.shows(1, "")
	h.types(1, 1, `"api" stopped`)
	h.pass(c, time.Minute)
	h.typedNothing(1, 1)
	h.typedNothing(2, 0)
}

func TestAConversationThatIsAnothersIsNotToldToCarryOn(t *testing.T) {
	t.Parallel()
	h, _ := restarted(t, hadBefore, nil)
	h.shows(2, "c2")
	h.types(2, 1, "build it")
}

func TestAJobGoesOnWithoutALeaderThatIsNotBack(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, hadBefore, nil)
	h.shows(2, "c1")
	h.types(2, 1, carryOn)
	h.pass(c, interruptedGrace)
	eventually(t, func() bool { return c.must(domain.ListJobs{}).Jobs[0].Orphaned() })
	h.shows(1, "")
	h.pass(c, time.Minute)
	h.typedNothing(1, 0)
}

func TestAPausedJobIsLeftAloneAfterARestart(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, domain.Conversation{}, func(j *domain.Job) { j.State, j.Why = domain.JobPaused, "paused by you" })
	h.pass(c, time.Hour)
	h.typedNothing(2, 0)
	c.resume()
	h.types(2, 1, "codex --full")
}

func TestAnAgentThatWasQuitWhileItsJobWasPausedIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, hadBefore, func(j *domain.Job) { j.State, j.Why = domain.JobPaused, "paused by you" })
	h.shows(2, "c1")
	h.agentIs(2, domain.AgentIdle, "")
	h.agents[2].says(observed.Ended{Reason: agent.Finished})
	h.host.setBusy(2, false)
	c.agentUntil(2, func(a domain.Agent) bool { return !a.Active() })
	h.pass(c, time.Hour)
	c.resume()
	h.pass(c, time.Second)
	h.pass(c, taskGrace)
	eventually(t, func() bool { return c.task("api").State == domain.TaskStopped })
	h.typedNothing(2, 0)
}

func TestATaskThatNeverGetsFurtherStopsAndTheRestOfItsJobGoesOn(t *testing.T) {
	t.Parallel()
	h, c := restarted(t, hadBefore, func(j *domain.Job) {
		j.Tasks[0].Revivals = 3
		docs := j.Tasks[1]
		docs.ID, docs.Name, docs.After = 3, "docs", nil
		j.Tasks = append(j.Tasks, docs)
	})
	h.shows(2, "c1")
	eventually(t, func() bool { return c.task("api").State == domain.TaskStopped })
	h.pass(c, 3*time.Second)
	h.types(3, 1, "codex")
	h.shows(3, "")
	h.types(3, 2, `Your task "docs"`)
	h.shows(1, "")
	h.types(1, 1, "is for the user to decide")
	h.pass(c, time.Second)
	h.typedNothing(1, 1)
	h.typedNothing(2, 0)
	if j := c.must(domain.ListJobs{}).Jobs[0]; j.Paused() || c.task("button").State != domain.TaskWaiting {
		t.Errorf("the job is %s, and what comes after the task %s", j.Status(), c.task("button").State)
	}
}

func TestAStateIsSavedWithoutTheDelayOfOtherChanges(t *testing.T) {
	t.Parallel()
	jobs := &fakeJobs{}
	h := startWith(t, newFakeHost(), Options{Jobs: jobs, Store: &fakeStore{}})
	c := h.open()
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	saved := func(name string) bool {
		jobs.mu.Lock()
		defer jobs.mu.Unlock()
		for _, j := range jobs.saved {
			for _, t := range j.Tasks {
				if t.Name == name {
					return true
				}
			}
		}
		return false
	}
	// A busy machine can be late with any one of them.
	var took time.Duration
	for _, name := range []string{"a", "b", "c", "d"} {
		began := time.Now()
		c.must(domain.GiveTask{Pane: 1, Name: name, Prompt: "build it"})
		eventually3s(t, func() bool { return saved(name) })
		if took = time.Since(began); took < saveDelay/2 {
			return
		}
	}
	t.Errorf("it took %v", took)
}
