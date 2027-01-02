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
	"github.com/thomassbooth/floe/internal/heard"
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
	// crosses reports whether what one agent asks must not be typed into another.
	crosses func(from, to domain.PaneID) bool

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
	// leader is whom it is with, or 0 if it is not with a leader.
	leader domain.PaneID
	since  time.Time
	// unread is since when floe has yet to read it.
	unread   time.Time
	standing domain.Standing
	// told is nil until the leader is told, and tell is set if it is to be told now.
	told *toldQuestion
	tell bool
}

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

// ending returns the tasks that agents have said are over in the turn that they are
// still in, and forgets the others.
func (s *questionService) ending() map[domain.PaneID]domain.TaskID {
	out := make(map[domain.PaneID]domain.TaskID)
	for pane, e := range s.ended {
		w, ok := s.server.WindowOfPane(pane)
		// Not every agent tells its turns apart.
		same := ok && s.agents.turn(pane).id == e.turn.id
		if same && (w.Agent.State != domain.AgentIdle || !w.Agent.Since.After(e.at)) {
			out[pane] = e.task
			continue
		}
		if same && s.jobs.Hushes(e.task, s.runs) {
			s.hush(pane)
		}
		delete(s.ended, pane)
	}
	return out
}

// runs reports whether an agent runs in a pane, whatever its window shows meanwhile.
func (s *questionService) runs(pane domain.PaneID) bool {
	w, ok := s.server.WindowOfPane(pane)
	return ok && s.agents.actual(w).Agent.Active()
}

// hush has the rest of the agent in a pane call nobody.
func (s *questionService) hush(pane domain.PaneID) {
	if sess, ok := s.server.SessionForPane(pane); ok && sess.HushDone(pane) {
		s.changed(sess.ID())
	}
}

// route has the domain decide whose each question is.
func (s *questionService) route() {
	for pane := range s.away {
		if w, ok := s.server.WindowOfPane(pane); ok && w.Agent.Active() {
			delete(s.away, pane)
		}
	}
	about := s.jobs.AskAbout(s.ending())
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
		q := s.open[pane]
		if kind != askedUnsure {
			q = s.current(pane, w.Agent.Question)
			q.leader, q.task = 0, 0
			if t, ok := about[pane]; ok {
				q.leader, q.task = s.jobs.AsksWhom(t).Pane, t.ID
				if s.crosses(pane, q.leader) {
					q.leader = 0 // the user's to answer
				}
			}
		}
		switch {
		case kind != askedUnread:
			q.unread = time.Time{}
		case q.unread.IsZero():
			q.unread = s.now()
		}
		s.carryOut(pane, q, s.view(q, kind).Decide(s.now()))
	}
}

// view sums up how it stands with a question.
func (s *questionService) view(q *openQuestion, kind askedKind) domain.AskView {
	v := domain.AskView{
		Was: q.standing, Unsure: kind == askedUnsure, Since: q.since, UnreadSince: q.unread,
		Leader: domain.LeaderView{Closed: true},
	}
	w, ok := s.server.WindowOfPane(q.leader)
	if !ok {
		return v
	}
	w = s.agents.actual(w)
	v.Leader = domain.LeaderView{State: w.Agent.State, AbsentSince: s.away[q.leader], Failed: w.Agent.Failed}
	if q.told != nil {
		turn := s.agents.turn(q.leader)
		v.Told = domain.ToldView{
			Times: q.told.times, Another: q.told.leader != q.leader || !q.told.by.sameAgent(turn),
			Began:   turn.id != q.told.by.id || w.Agent.Since.After(q.told.at),
			StartBy: q.told.at.Add(startGrace), Rested: q.told.rested,
		}
	}
	return v
}

func (s *questionService) carryOut(pane domain.PaneID, q *openQuestion, r domain.AskRuling) {
	if _, counts := s.away[q.leader]; r.Absent && !counts {
		s.away[q.leader] = s.now()
	}
	if r.Untold {
		q.told = nil
	}
	if r.Rested {
		q.told.rested = true
	}
	q.standing, q.tell = r.Standing, r.Tell
	if r.Of == domain.AskedOfNobody || r.Of == domain.AskedOfUser {
		q.leader = 0
	}
	if !r.LookAt.IsZero() {
		s.wake(r.LookAt)
	}
	leader, hushed := r.Shows()
	if sess, ok := s.server.SessionForPane(pane); ok && sess.AskLeader(pane, leader, hushed) {
		s.changed(sess.ID())
	}
}

// current is what is known of the question that an agent asks now.
func (s *questionService) current(pane domain.PaneID, asks heard.Heard[*domain.Question]) *openQuestion {
	id, _ := domain.AskedAs(asks)
	requests := s.agents.requests(pane)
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
// Those about tasks of a paused job wait until that goes on.
func (s *questionService) of(leader domain.PaneID, untold bool) []domain.Asked {
	var out []domain.Asked
	for pane, q := range s.open {
		if q.leader != leader || untold && !q.tell {
			continue
		}
		// While floe has yet to read it there is nothing to tell.
		w, ok := s.server.WindowOfPane(pane)
		id, _ := domain.AskedAs(w.Agent.Question)
		if t, known := s.jobs.Task(q.task); ok && known && !s.jobs.Paused(t) && s.agents.asked(pane) == askedChoice && id == q.id {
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
		return !slices.ContainsFunc(now, func(b domain.Asked) bool {
			return a.Task.ID == b.Task.ID && domain.SameQuestion(a.Question, b.Question)
		})
	})
}

func (s *questionService) tell(leader domain.PaneID, asked []domain.Asked) {
	for _, a := range asked {
		q := s.open[a.Task.Agent.Pane]
		if id, _ := domain.AskedAs(a.Question); q == nil || q.id != id {
			continue
		}
		times := 1
		if q.told != nil {
			times += q.told.times
		}
		q.told, q.tell = &toldQuestion{leader: leader, by: s.agents.turn(leader), at: s.now(), times: times}, false
	}
}

// taskOf returns the task that what the agent in a pane asks was last found to be about, or 0.
func (s *questionService) taskOf(pane domain.PaneID) domain.TaskID {
	if q := s.open[pane]; q != nil {
		return q.task
	}
	return 0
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
	id, asks := domain.AskedAs(w.Agent.Question)
	_, reads := agentscreen.DriverFor(s.seen.kind)
	switch {
	case len(needs) > 1 && inputs < len(needs), id != "" && asks != domain.QuestionChoice:
		return askedUnsure
	case id != "":
		return askedChoice
	case inputs > 0 || reads:
		return askedUnread
	}
	return askedUnsure
}
