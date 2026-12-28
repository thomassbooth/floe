package service

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// callService decides what the user is called for, once and at one terminal. The state of
// an agent calls them by itself, as domain.Agent.Calls says. This hushes the rests of agents
// whose job goes on, and calls for what becomes of a job as a whole.
type callService struct {
	server *domain.Server
	agents *agentService
	jobs   *domain.Jobs
	// tasks is what minds them.
	tasks *jobService

	// said is what each agent last said, and at the end of which turn.
	said map[agent.ID]lastWords
	// rests are those that were looked at, so that each counts once.
	rests map[domain.PaneID]rest
	// done, failed and ended are the jobs, checks and tasks that the user was called for, as
	// of when or which run.
	done   map[domain.JobID]time.Time
	failed map[domain.JobID]domain.CheckID
	ended  map[domain.TaskID]time.Time
	due    []dueCall
}

type lastWords struct {
	turn agent.TurnID
	text string
}

type rest struct {
	since  time.Time
	called bool
}

type dueCall struct {
	agent domain.WindowInfo
	// anyway is set for what the agent's window does not show.
	anyway bool
}

// userCall is for the client that is in front of the user.
type userCall struct {
	client domain.ClientID
	agent  domain.WindowInfo
}

func newCallService(tasks *jobService) *callService {
	return &callService{
		server: tasks.server, agents: tasks.agents, jobs: &tasks.jobs, tasks: tasks,
		said: make(map[agent.ID]lastWords), rests: make(map[domain.PaneID]rest),
		done: make(map[domain.JobID]time.Time), failed: make(map[domain.JobID]domain.CheckID), ended: make(map[domain.TaskID]time.Time),
	}
}

// restore has nobody called for what was over before floe restarted. A leader that has yet
// to be told that its job is done still reports.
func (s *callService) restore() {
	for _, j := range s.jobs.List() {
		if j.Finished() && (j.Told || j.Name == "" || j.Leader.Pane == 0) {
			s.done[j.ID] = lastDone(j).Since
		}
		if j.FailedCheck() {
			s.failed[j.ID] = j.CheckID
		}
	}
}

func (s *callService) heard(happened []lifecycle.Happening) {
	for _, h := range happened {
		switch ev := h.Event.(type) {
		case agent.TurnCompleted:
			s.said[h.Agent] = lastWords{ev.Turn, domain.CleanAnswer(h.Said)}
		case agent.ExecutionExited:
			delete(s.said, h.Agent)
		}
	}
}

// words are the last of the agent in a pane in its last turn, or "" if it did not tell.
func (s *callService) words(pane domain.PaneID) string {
	if said := s.said[s.agents.lead(pane)]; said.turn == s.agents.turn(pane).id {
		return said.text
	}
	return ""
}

func (s *callService) forget(pane domain.PaneID) { delete(s.rests, pane) }

// atRest reports whether the user was called as the agent in a pane came to the rest it is in.
func (s *callService) atRest(pane domain.PaneID) bool {
	w, ok := s.server.WindowOfPane(pane)
	r := s.rests[pane]
	return ok && w.Agent.State == domain.AgentIdle && r.called && r.since.Equal(w.Agent.Since)
}

// ofRests decides for each agent that has come to rest whether that calls the user.
func (s *callService) ofRests() {
	for _, w := range s.server.Agents() {
		if w.Agent.State != domain.AgentIdle || w.Agent.Failed || s.rests[w.Pane].since.Equal(w.Agent.Since) {
			continue
		}
		call, hushed := s.ofRest(w.Pane)
		// Someone who looks at the window sees what its agent asks there, but not that
		// an agent below it asks something.
		s.rests[w.Pane] = rest{since: w.Agent.Since, called: !hushed && (w.Agent.Unseen || call.Reason == domain.CallAsks)}
		if sess, ok := s.server.SessionForPane(w.Pane); ok && sess.CallFor(w.Pane, call, hushed) {
			s.tasks.questions.changed(sess.ID())
		}
	}
}

// ofRest says what the rest of the agent in a pane calls the user for, or that it does not.
func (s *callService) ofRest(pane domain.PaneID) (call domain.Call, hushed bool) {
	asks := domain.AsksAtEnd(s.words(pane))
	interrupted := s.agents.interrupted(pane)
	job, leads := s.led(pane)
	if !interrupted {
		// Also in a turn of the user's, as there is to be one call and not two.
		if j, ok := s.reported(pane); ok {
			return j.CallFor(domain.CallJobDone, true), false
		}
	}
	by := s.tasks.activity.began[pane]
	if own, ok := s.jobs.Handed(pane); ok && by == byCommand && !own.Over() {
		by = byTask
	}
	switch {
	case by == byTask:
		return s.ofTask(pane, asks)
	case by != byNews || !leads || interrupted:
		return domain.Call{}, false
	case asks:
		return domain.Call{Reason: domain.CallAsks}, false
	case !job.Finished() && !s.jobs.GoesOn(job, s.helped):
		return job.CallFor(domain.CallJobHalted, true), false
	}
	return domain.Call{}, s.words(pane) != ""
}

// ofTask is ofRest for a turn that was about the agent's own task. Its leader hears of that,
// or else the user as the task or its job ends.
func (s *callService) ofTask(pane domain.PaneID, asks bool) (domain.Call, bool) {
	t, ok := s.jobs.Handed(pane)
	if !ok || !asks || t.State != domain.TaskWorking && t.State != domain.TaskChecking && t.State != domain.TaskDone {
		return domain.Call{}, true
	}
	job, _ := s.jobs.Job(t.Job)
	if s.leader(job) != 0 || job.Finished() {
		return domain.Call{}, true
	}
	return domain.Call{Reason: domain.CallAsks}, false
}

// led returns the newest job that the agent in a pane leads.
func (s *callService) led(pane domain.PaneID) (domain.Job, bool) {
	for _, j := range slices.Backward(s.jobs.List()) {
		if j.Leader.Pane == pane {
			return j, true
		}
	}
	return domain.Job{}, false
}

// reported returns the newest job that is done and that its leader in a pane knew of as it
// came to rest, if the user has yet to be called for it.
func (s *callService) reported(pane domain.PaneID) (job domain.Job, ok bool) {
	for _, j := range s.jobs.List() {
		if j.Leader.Pane == pane && j.Known() && s.news(j) {
			s.done[j.ID] = lastDone(j).Since
			job, ok = j, true
		}
	}
	return job, ok
}

// news reports whether a job is done and the user was not called for that yet.
func (s *callService) news(j domain.Job) bool {
	return j.Finished() && !s.done[j.ID].Equal(lastDone(j).Since)
}

func lastDone(j domain.Job) domain.Task {
	return slices.MaxFunc(j.Tasks, func(a, b domain.Task) int { return a.Since.Compare(b.Since) })
}

// helped reports whether anyone has written to the agent of a task since that came to its state.
func (s *callService) helped(t domain.Task) bool {
	return t.Agent.Pane != 0 && s.tasks.activity.wrote[t.Agent.Pane].After(t.Since)
}

// leader is the pane of the agent that leads a job, or 0 if there is none any more.
func (s *callService) leader(j domain.Job) domain.PaneID {
	pane := j.Leader.Pane
	if pane == 0 {
		return 0
	}
	// After a restart its conversation has yet to be brought back.
	if back := s.tasks.restored.Add(interruptedGrace); s.tasks.now().Before(back) {
		s.tasks.wake(back)
		return pane
	}
	if s.tasks.questions.gone(pane) {
		return 0
	}
	return pane
}

// ofJobs calls the user for what no agent's rest does: how the jobs without a leader end.
func (s *callService) ofJobs() {
	for _, j := range s.jobs.List() {
		if !j.Finished() {
			delete(s.done, j.ID)
		}
		if s.news(j) && s.unreported(j) {
			last := lastDone(j)
			s.done[j.ID] = last.Since
			// The window of an agent with a task given by hand shows that this is done.
			s.call(last.Agent, j.CallFor(domain.CallJobDone, false), j.Name != "" || len(j.Tasks) > 1)
		}
		if j.FailedCheck() && !j.Told && s.failed[j.ID] != j.CheckID && s.leader(j) == 0 {
			s.failed[j.ID] = j.CheckID
			s.call(lastDone(j).Agent, j.CallFor(domain.CallCheckFailed, false), true)
		}
		for _, t := range j.Tasks {
			if t.State != domain.TaskStuck && t.State != domain.TaskStopped || t.Heard || s.ended[t.ID].Equal(t.Since) || s.leader(j) != 0 {
				continue
			}
			s.ended[t.ID] = t.Since
			// Whoever closed its window knows, and an agent that shows as failed calls by itself.
			if w, ok := s.server.WindowOfPane(t.Agent.Pane); ok && !s.agents.actual(w).Agent.Failed {
				s.call(t.Agent, t.CallFor(), false)
			}
		}
	}
	for id := range s.done {
		if !s.jobs.Has(id) {
			delete(s.done, id)
		}
	}
	for id := range s.failed {
		if !s.jobs.Has(id) {
			delete(s.failed, id)
		}
	}
	for id := range s.ended {
		if _, ok := s.jobs.Task(id); !ok {
			delete(s.ended, id)
		}
	}
}

// unreported reports whether no leader will report that a job is done: there is none, or it
// was told and did not begin a turn on it.
func (s *callService) unreported(j domain.Job) bool {
	pane := s.leader(j)
	if pane == 0 {
		return true
	}
	w, _ := s.server.WindowOfPane(pane)
	typed := s.tasks.typed[pane]
	return j.Known() && w.Agent.State == domain.AgentIdle && typed.After(w.Agent.Since) && !s.tasks.now().Before(typed.Add(taskGrace))
}

func (s *callService) call(who domain.Party, call domain.Call, anyway bool) {
	w, ok := s.server.WindowOfPane(who.Pane)
	if !ok {
		w = domain.WindowInfo{SessionName: who.Session, Window: who.Window, Label: who.Name}
	}
	w.Agent.Call = call
	s.due = append(s.due, dueCall{w, anyway})
}

// about takes the agents that have come to need someone.
func (s *callService) about(needy []domain.WindowInfo) {
	for _, w := range needy {
		s.due = append(s.due, dueCall{agent: w})
	}
}

// take returns whom to tell of what the user is called for. That is the terminal in front
// of them, so there is one notification rather than one per terminal, and nobody if that
// already shows the agent's focused window.
func (s *callService) take() []userCall {
	var out []userCall
	for _, d := range s.due {
		if c, ok := s.server.ClientToNotify(); ok && (d.anyway || !s.shows(c, d.agent)) {
			out = append(out, userCall{c.ID, d.agent})
		}
	}
	s.due = nil
	return out
}

func (s *callService) shows(c domain.Client, w domain.WindowInfo) bool {
	if c.Session != w.Session || !c.Looking() {
		return false
	}
	sess, ok := s.server.Session(w.Session)
	if !ok {
		return false
	}
	f, ok := sess.Focused()
	return ok && f.ID == w.Window
}
