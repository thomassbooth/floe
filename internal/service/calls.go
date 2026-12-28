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
	// late is when each leader was typed the news that it did not begin on in time, so that
	// the user was called for that.
	late map[domain.PaneID]time.Time
	due  []dueCall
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
		late: make(map[domain.PaneID]time.Time),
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
		for _, t := range j.Tasks {
			s.ended[t.ID] = t.Since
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

func (s *callService) forget(pane domain.PaneID) {
	delete(s.rests, pane)
	delete(s.late, pane)
}

// atRest reports whether the user was called as the agent in a pane came to the rest it is in.
func (s *callService) atRest(pane domain.PaneID) bool {
	w, ok := s.server.WindowOfPane(pane)
	r := s.rests[pane]
	return ok && w.Agent.State == domain.AgentIdle && r.called && r.since.Equal(w.Agent.Since)
}

// ofRests decides for each agent that has come to rest whether that calls the user.
func (s *callService) ofRests() {
	for _, w := range s.server.Agents() {
		if w.Agent.State != domain.AgentIdle {
			continue
		}
		if w.Agent.Failed || s.rests[w.Pane].since.Equal(w.Agent.Since) {
			s.settle(w)
			continue
		}
		call, hushed := s.ofRest(w.Pane)
		// Someone who looks at the window is not called.
		s.rests[w.Pane] = rest{since: w.Agent.Since, called: !hushed && w.Agent.Unseen}
		if !hushed {
			s.left(w.Pane)
		}
		s.settle(w)
		if sess, ok := s.server.SessionForPane(w.Pane); ok && sess.CallFor(w.Pane, call, hushed) {
			s.tasks.questions.changed(sess.ID())
		}
	}
}

// settle has the later turns of an agent at rest be as any agent's, unless someone is seen
// to begin them, once its task is over or the job that it leads was reported.
func (s *callService) settle(w domain.WindowInfo) {
	if s.untaken(w) {
		return
	}
	began := s.tasks.activity.began
	t, ok := s.jobs.Handed(w.Pane)
	atTask := ok && !t.Over()
	switch began[w.Pane] {
	case byTask:
		if !atTask {
			delete(began, w.Pane)
		}
	case byNews:
		if j, leads := s.led(w.Pane); leads && (!j.Finished() || s.news(j)) {
			return
		}
		if delete(began, w.Pane); atTask {
			began[w.Pane] = byTask
		}
	}
}

// prompts says whose the turn is that a prompt from outside begins. What an agent tells its
// leader in mid-job is as news from floe.
func (s *callService) prompts(c domain.PromptAgent) beginner {
	from, ok := s.server.WindowOfPane(c.From)
	if j, leads := s.led(c.Pane); ok && from.Leader == c.Pane && leads && (!j.Finished() || s.news(j)) {
		return byNews
	}
	return byCommand
}

// worksBelow reports whether the agent in a pane works for a leader that is there.
func (s *callService) worksBelow(pane domain.PaneID) bool {
	w, _ := s.server.WindowOfPane(pane)
	return w.Leader != 0 && !s.tasks.questions.gone(w.Leader)
}

// ofRest says what the rest of the agent in a pane calls the user for, or that it does not.
func (s *callService) ofRest(pane domain.PaneID) (call domain.Call, hushed bool) {
	asks := domain.AsksAtEnd(s.words(pane))
	interrupted := s.agents.interrupted(pane)
	job, leads := s.led(pane)
	if !interrupted {
		// Also in a turn of the user's, as there is to be one call and not two.
		if j, ok := s.reported(pane); ok && !s.worksBelow(pane) {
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
	case !job.Finished() && !s.jobs.GoesOn(job, s.helped) && !s.late[pane].Equal(s.tasks.typed[pane]):
		return job.CallFor(domain.CallJobHalted, true), false
	}
	return domain.Call{}, s.words(pane) != ""
}

// ofTask is ofRest for a turn that was about the agent's own task. Its leader hears of that,
// or else the user as the task or its job ends.
func (s *callService) ofTask(pane domain.PaneID, asks bool) (domain.Call, bool) {
	t, ok := s.jobs.Handed(pane)
	if !ok {
		return domain.Call{}, false // it was dropped
	}
	job, _ := s.jobs.Job(t.Job)
	switch {
	case s.leader(job) != 0, stands(t), job.Finished(), job.ByHand() && t.State == domain.TaskDone:
		return domain.Call{}, true
	case asks:
		return domain.Call{Reason: domain.CallAsks}, false
	}
	return domain.Call{}, s.words(pane) != ""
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

// ofJobs calls the user for what no agent's rest does: how the jobs end that no leader sees to.
func (s *callService) ofJobs() {
	for _, j := range s.jobs.List() {
		if !j.Finished() {
			delete(s.done, j.ID)
		}
		if !j.ByHand() && s.news(j) && s.unheeded(j, j.Known()) {
			last := lastDone(j)
			s.done[j.ID] = last.Since
			s.instead(j)
			s.call(last.Agent, j.CallFor(domain.CallJobDone, false), true)
		}
		if j.FailedCheck() && s.failed[j.ID] != j.CheckID && s.unheeded(j, j.Told) {
			s.failed[j.ID] = j.CheckID
			s.instead(j)
			s.call(lastDone(j).Agent, j.CallFor(domain.CallCheckFailed, false), true)
		}
		for _, t := range j.Tasks {
			if !stands(t) && (t.State != domain.TaskDone || !j.ByHand()) || s.ended[t.ID].Equal(t.Since) || !s.unheeded(j, t.Heard) {
				continue
			}
			s.ended[t.ID] = t.Since
			// Whoever closed its window knows, and an agent that shows as failed calls by itself.
			if w, ok := s.server.WindowOfPane(t.Agent.Pane); ok && !s.agents.actual(w).Agent.Failed {
				s.instead(j)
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

// stands reports whether a task needs help to go on.
func stands(t domain.Task) bool {
	return t.State == domain.TaskStuck || t.State == domain.TaskStopped
}

// unheeded reports whether no leader will see to what became of a job: there is none, or it
// was told and did not begin a turn on it.
func (s *callService) unheeded(j domain.Job, told bool) bool {
	pane := s.leader(j)
	if pane == 0 {
		return true
	}
	w, _ := s.server.WindowOfPane(pane)
	if !told || w.Agent.State != domain.AgentIdle || !s.untaken(w) {
		return false
	}
	until := s.tasks.typed[pane].Add(taskGrace)
	if s.tasks.now().Before(until) {
		s.tasks.wake(until)
		return false
	}
	return true
}

// untaken reports whether the agent at rest in a window has yet to begin a turn on what
// floe typed to it.
func (s *callService) untaken(w domain.WindowInfo) bool {
	typed, ok := s.tasks.typed[w.Pane]
	return ok && !w.Agent.Since.After(typed) && s.agents.turn(w.Pane).id == s.tasks.before[w.Pane]
}

// instead notes that the user is called for what floe last told a job's leader.
func (s *callService) instead(j domain.Job) {
	if pane := j.Leader.Pane; pane != 0 {
		s.late[pane] = s.tasks.typed[pane]
	}
}

// left notes that the leader in a pane called the user as it came to rest, for all that it
// knows to be at a standstill.
func (s *callService) left(pane domain.PaneID) {
	for _, j := range s.jobs.List() {
		if j.Leader.Pane != pane {
			continue
		}
		if j.FailedCheck() && j.Told {
			s.failed[j.ID] = j.CheckID
		}
		for _, t := range j.Tasks {
			if stands(t) && t.Heard {
				s.ended[t.ID] = t.Since
			}
		}
	}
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
