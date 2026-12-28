package service

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// questionGrace is how long floe has to read what an agent asks, before that is the
	// user's to answer in its window. A dialog takes a moment to show.
	questionGrace = 2 * time.Second
	// questionPatience is how long after it was asked a question can be with a leader, such
	// as one that is at work, before the user can see that something is asked.
	questionPatience = 10 * time.Minute
	// questionTells is how often a leader is told that never begins a turn on it.
	questionTells = 2
)

// questionService has what agents ask about their tasks go to the agents that lead them,
// and says which of those still have to be told. Whose a question is follows anew from what
// the windows show, in every round, so that none is lost with a leader.
type questionService struct {
	server *domain.Server
	agents *agentService
	jobs   *domain.Jobs
	now    func() time.Time
	wake   func(time.Time)
	// changed takes the sessions whose windows did.
	changed func(domain.SessionID)

	// open is what each agent asks, or last asked, and ended the turn in which it said that
	// a task of its own was over.
	open  map[domain.PaneID]*openQuestion
	ended map[domain.PaneID]endedTask
	// away is since when a leader's pane shows no agent.
	away map[domain.PaneID]time.Time
}

type openQuestion struct {
	// id is the Question's once floe has read it, and requests has what it answers.
	id, requests string
	task         domain.TaskID
	leader       domain.PaneID
	since        time.Time
	whose        whose
	// told is nil until the leader is told, and tell is set if it is to be told now.
	told *toldQuestion
	tell bool
	// unread is since when floe has yet to read it, and late is set if that took too long.
	unread time.Time
	late   bool
	// called is set once the user was called for it, and hushed if that was before it last
	// came to be the user's.
	called, hushed bool
}

type whose int

const (
	// nobodys is one that is not shown, or not on its own.
	nobodys whose = iota
	users
	leaders
	// leadersShown is still for the leader to answer, but shows as asking: the leader may
	// have asked the user, or may not come to it for long.
	leadersShown
)

// toldQuestion is what a leader knows of, as long as it is in the same conversation.
type toldQuestion struct {
	leader domain.PaneID
	by     agentTurn
	at     time.Time
	times  int
	// rested is set once the leader came to rest with it.
	rested bool
}

type endedTask struct {
	task domain.TaskID
	turn agentTurn
	at   time.Time
}

func newQuestionService(server *domain.Server, agents *agentService, jobs *domain.Jobs, now func() time.Time, wake func(time.Time)) *questionService {
	return &questionService{
		server: server, agents: agents, jobs: jobs, now: now, wake: wake,
		open: make(map[domain.PaneID]*openQuestion), ended: make(map[domain.PaneID]endedTask),
		away: make(map[domain.PaneID]time.Time),
	}
}

// end notes that the agent in a pane has just said that a task is done, or stuck.
func (s *questionService) end(pane domain.PaneID, task domain.TaskID) {
	s.ended[pane] = endedTask{task: task, turn: s.agents.turn(pane), at: s.now()}
}

// about returns the task that each agent's questions are about, if any: the one it works on,
// or for the rest of its turn the one it has just said is over.
func (s *questionService) about() map[domain.PaneID]domain.Task {
	out := make(map[domain.PaneID]domain.Task)
	for _, t := range s.jobs.InHand() {
		if t.State != domain.TaskStuck {
			out[t.Agent.Pane] = t
		}
	}
	for pane, e := range s.ended {
		w, ok := s.server.WindowOfPane(pane)
		// Not every agent tells its turns apart.
		if !ok || s.agents.turn(pane).id != e.turn.id || w.Agent.State == domain.AgentIdle && w.Agent.Since.After(e.at) {
			if ok && s.agents.turn(pane).id == e.turn.id {
				s.hush(pane, e.task)
			}
			delete(s.ended, pane)
			continue
		}
		t, ok := s.jobs.Task(e.task)
		if _, busy := out[pane]; ok && !busy && (t.State == domain.TaskDone || t.State == domain.TaskStuck) {
			out[pane] = t
		}
	}
	return out
}

// hush has an agent that has just come to rest call nobody if it is done with a task of which
// its leader hears. One that is stuck still calls.
func (s *questionService) hush(pane domain.PaneID, task domain.TaskID) {
	t, ok := s.jobs.Task(task)
	if !ok || t.State != domain.TaskDone && t.State != domain.TaskChecking {
		return
	}
	leader, ok := s.server.WindowOfPane(s.jobs.AsksWhom(t).Pane)
	if !ok || !s.agents.actual(leader).Agent.Active() {
		return
	}
	if sess, ok := s.server.SessionForPane(pane); ok && sess.HushDone(pane) {
		s.changed(sess.ID())
	}
}

// route has each question be its leader's or the user's.
func (s *questionService) route() {
	for pane := range s.away {
		if w, ok := s.server.WindowOfPane(pane); ok && w.Agent.Active() {
			delete(s.away, pane)
		}
	}
	about := s.about()
	for pane := range about {
		if s.open[pane] == nil {
			s.open[pane] = &openQuestion{}
		}
	}
	for pane := range s.open {
		w, ok := s.server.WindowOfPane(pane)
		kind := askedUnsure
		if ok && w.Agent.State == domain.AgentBlocked {
			kind = s.agents.asked(pane)
		}
		if kind == askedUnsure {
			q := s.open[pane]
			q.whose, q.leader, q.unread = nobodys, 0, time.Time{}
			s.mark(pane, q)
			continue
		}
		q := s.current(pane, w.Agent.Question)
		q.leader, q.task, q.tell = 0, 0, false
		if t, ok := about[pane]; ok {
			q.leader, q.task = s.jobs.AsksWhom(t).Pane, t.ID
		}
		now := users
		if s.readInTime(q, kind) && q.leader != 0 {
			now = s.with(q)
		}
		if now == users {
			q.leader, q.tell = 0, false
			if q.whose != users {
				q.hushed, q.called = q.called, true
			}
		}
		q.whose = now
		s.mark(pane, q)
	}
}

// current is what is known of the question that an agent asks now.
func (s *questionService) current(pane domain.PaneID, asks *domain.Question) *openQuestion {
	id, requests := "", s.agents.requests(pane)
	if asks != nil {
		id = asks.ID
	}
	q := s.open[pane]
	same := q.requests == requests
	if id != "" && q.id != "" {
		same = q.id == id
	}
	if !same || q.since.IsZero() {
		q = &openQuestion{since: s.now()}
		s.open[pane] = q
	}
	q.requests = requests
	if id != "" {
		q.id = id
	}
	return q
}

func (s *questionService) mark(pane domain.PaneID, q *openQuestion) {
	leader := q.whose == leaders
	hushed := q.whose == leadersShown || q.whose == users && q.hushed
	if sess, ok := s.server.SessionForPane(pane); ok && sess.AskLeader(pane, leader, hushed) {
		s.changed(sess.ID())
	}
}

// readInTime also is false for one that was read only once the user was called.
func (s *questionService) readInTime(q *openQuestion, kind askedKind) bool {
	if kind != askedUnread {
		q.unread = time.Time{}
		return !q.late
	}
	if q.unread.IsZero() {
		q.unread = s.now()
	}
	until := q.unread.Add(questionGrace)
	if s.now().Before(until) {
		s.wake(until)
	} else {
		q.late = true
	}
	return !q.late
}

// with says whose a question is that has a leader, and whether that is to be told of it. A
// leader that asks something itself can still come to it: the user is called for that.
func (s *questionService) with(q *openQuestion) whose {
	w, ok := s.server.WindowOfPane(q.leader)
	if !ok {
		return users
	}
	w = s.agents.actual(w)
	if !w.Agent.Active() {
		// A new conversation can take an agent away for a moment.
		since, ok := s.away[q.leader]
		if !ok {
			since = s.now()
			s.away[q.leader] = since
		}
		until := since.Add(taskGrace)
		if !s.now().Before(until) {
			return users
		}
		s.wake(until)
		if q.whose != nobodys {
			return q.whose
		}
		return leaders
	}
	turn := s.agents.turn(q.leader)
	if q.told != nil && (q.told.leader != q.leader || !q.told.by.sameAgent(turn)) {
		q.told = nil
	}
	if w.Agent.Failed {
		if q.told != nil && !q.told.rested {
			q.told = nil // it may not have taken it in
		}
		return users
	}
	if q.told == nil {
		if w.Agent.State == domain.AgentQuiet {
			return users // floe types nothing into it, as it may be asking something
		}
		q.tell = true
		return s.patiently(q)
	}
	began := turn.id != q.told.by.id || w.Agent.Since.After(q.told.at)
	grace := q.told.at.Add(taskGrace)
	switch {
	case w.Agent.State == domain.AgentWorking || w.Agent.State == domain.AgentBlocked:
		return s.patiently(q)
	case began:
		q.told.rested = true
		return leadersShown
	case s.now().Before(grace):
		s.wake(grace)
		return s.patiently(q)
	case q.told.times < questionTells:
		q.tell = true
		return s.patiently(q)
	}
	// It never worked, so no rest of its own has called the user.
	return users
}

func (s *questionService) patiently(q *openQuestion) whose {
	until := q.since.Add(questionPatience)
	if !s.now().Before(until) {
		return leadersShown
	}
	s.wake(until)
	return leaders
}

// any reports whether any question is with a leader.
func (s *questionService) any() bool {
	for _, q := range s.open {
		if q.leader != 0 {
			return true
		}
	}
	return false
}

// of returns the questions that are with a leader, or only those that it is to be told of.
func (s *questionService) of(leader domain.PaneID, untold bool) []domain.Asked {
	var out []domain.Asked
	for pane, q := range s.open {
		if q.leader != leader || untold && !q.tell {
			continue
		}
		// While floe has yet to read it there is nothing to tell.
		w, ok := s.server.WindowOfPane(pane)
		if t, known := s.jobs.Task(q.task); ok && known && s.agents.asked(pane) == askedChoice && w.Agent.Question.ID == q.id {
			out = append(out, domain.Asked{Task: t, Question: w.Agent.Question})
		}
	}
	slices.SortFunc(out, func(a, b domain.Asked) int { return cmp.Compare(a.Task.ID, b.Task.ID) })
	return out
}

// still reports whether all of these are asked of the leader in the same words.
func (s *questionService) still(leader domain.PaneID, asked []domain.Asked) bool {
	now := s.of(leader, false)
	return !slices.ContainsFunc(asked, func(a domain.Asked) bool {
		return !slices.ContainsFunc(now, func(b domain.Asked) bool { return a.Task.ID == b.Task.ID && a.Question.ID == b.Question.ID })
	})
}

func (s *questionService) tell(leader domain.PaneID, asked []domain.Asked) {
	for _, a := range asked {
		q := s.open[a.Task.Agent.Pane]
		if q == nil || q.id != a.Question.ID {
			continue
		}
		times := 1
		if q.told != nil {
			times += q.told.times
		}
		q.told, q.tell = &toldQuestion{leader: leader, by: s.agents.turn(leader), at: s.now(), times: times}, false
	}
}

// taskOf returns the task that what the agent in a pane asks now is about, if any.
func (s *questionService) taskOf(pane domain.PaneID) (domain.TaskID, bool) {
	if q := s.open[pane]; q != nil && q.task != 0 {
		return q.task, true
	}
	// Whose it is may not be worked out yet.
	for _, t := range s.jobs.InHand() {
		if t.Agent.Pane == pane && t.State != domain.TaskStuck {
			return t.ID, true
		}
	}
	return 0, false
}

func (s *questionService) forget(pane domain.PaneID) {
	delete(s.open, pane)
	delete(s.ended, pane)
	delete(s.away, pane)
}

// requests names what the agent in a pane waits for, which no later request shares.
func (a *agentService) requests(pane domain.PaneID) string {
	var names []string
	for _, n := range a.life.life.TeamStatus(a.lead(pane)).Needs {
		names = append(names, fmt.Sprintf("%v/%v", n.Agent, n.Request.ID))
	}
	return strings.Join(names, " ")
}

type askedKind int

const (
	// askedUnsure may be a permission, or what floe cannot read.
	askedUnsure askedKind = iota
	// askedChoice is a question that can be answered from outside, and is no permission.
	askedChoice
	// askedUnread is no permission as far as is known, and floe may yet read it.
	askedUnread
)

// asked says what kind of thing the blocked agent in a pane asks. Agents may answer only
// what is an askedChoice.
func (a *agentService) asked(pane domain.PaneID) askedKind {
	s := a.shows[pane]
	w, ok := a.server.WindowOfPane(pane)
	if s == nil || !ok || w.Agent.State != domain.AgentBlocked {
		return askedUnsure
	}
	needs := a.life.life.TeamStatus(s.lead).Needs
	inputs := 0
	for _, n := range needs {
		switch n.Request.Kind {
		case agent.Permission:
			return askedUnsure
		case agent.Input:
			inputs++
		}
	}
	q := w.Agent.Question
	_, reads := agentscreen.DriverFor(s.seen.kind)
	switch {
	case len(needs) > 1 && inputs < len(needs), q != nil && q.Kind != domain.QuestionChoice:
		return askedUnsure
	case q != nil:
		return askedChoice
	case inputs > 0 || reads:
		return askedUnread
	}
	return askedUnsure
}
