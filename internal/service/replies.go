package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// replyWithin is how long whoever passes an answer on has to say what came of it.
const replyWithin = 10 * time.Second

var (
	errNoWord      = errors.New("the agent does not say whether it took the answer; look in its window")
	errUnreachable = errors.New("the connection to the agent was lost before it said whether it took the answer; look in its window")
	errNotAwaited  = errors.New("no such answer is waited for")
)

// requestKey has the lifecycle's own ID of a request, which stands for no other.
type requestKey struct {
	by agent.ID
	id agent.RequestID
}

// heldRequest is an open request that can be answered by its ID.
type heldRequest struct {
	key requestKey
	// who asked it, and name is what their harness calls it.
	who  observed.Origin
	name agent.RequestID
	// from is the client that told of it and passes the answer on. It is 0 if that was
	// another server's, until it says it again to this one.
	from     domain.ClientID
	question *domain.Question
}

// noteRequest takes what is asked in c, told by a client, for all there is to
// know of it. Said again, it can be another client that passes the answer on.
func (s *agentShow) noteRequest(c domain.ObserveAgent, from domain.ClientID) {
	maps.DeleteFunc(s.requests, func(k requestKey, _ *heldRequest) bool {
		a, ok := s.life.Agent(k.by)
		return !ok || !slices.ContainsFunc(a.Execution.Requests, func(q agent.Request) bool { return q.ID == k.id })
	})
	for _, o := range c.Observations {
		asked, ok := o.What.(observed.Asked)
		if !ok {
			continue
		}
		need, open := s.life.Asking(o.Who, asked.Request)
		if !open {
			continue
		}
		k := requestKey{by: need.Agent, id: need.Request.ID}
		q := *c.Question
		q.ID = heldQuestionID(k, q)
		if r := s.requests[k]; r != nil && r.from == 0 && r.question.ID == q.ID {
			r.from = from
			continue
		}
		if s.requests[k] == nil && len(s.requests) >= maxHeldOpen && s.bounded() {
			continue // it can be answered in its window
		}
		s.requests[k] = &heldRequest{key: k, who: o.Who, name: asked.Request, from: from, question: &q}
	}
}

// heldQuestionID differs for the same request asked in other words, as an answer
// is to the words that were read.
func heldQuestionID(k requestKey, q domain.Question) string {
	// None of it can fail to encode.
	said, _ := json.Marshal([]any{k.by, k.id, q.Kind, q.Items})
	sum := sha256.Sum256(said)
	return hex.EncodeToString(sum[:8])
}

// request returns the one that the window's agent, or one it runs, waits for, if
// it can be answered by its ID. That is the same one whose text the window shows.
func (s *agentShow) request() *heldRequest {
	needs := s.life.TeamStatus(s.lead).Needs
	if len(needs) == 0 {
		return nil
	}
	return s.requests[requestKey{by: needs[0].Agent, id: needs[0].Request.ID}]
}

func (a *agentService) request(pane domain.PaneID) *heldRequest {
	if s := a.shows[pane]; s != nil {
		return s.request()
	}
	return nil
}

// settled takes in what became of a request, before the agent says so itself.
func (a *agentService) settled(pane domain.PaneID, r *heldRequest, withdrawn bool) {
	delete(a.show(pane).requests, r.key)
	a.life.take(observed.Observation{Who: r.who, At: a.life.now(), What: observed.Settled{Request: r.name, Withdrawn: withdrawn}})
}

// unreachable drops the requests that only a client which is gone could answer.
// Their agents still wait, in their windows.
func (a *agentService) unreachable(client domain.ClientID) {
	for _, s := range a.shows {
		had := len(s.requests)
		maps.DeleteFunc(s.requests, func(_ requestKey, r *heldRequest) bool { return r.from == client })
		a.changed = a.changed || len(s.requests) != had
	}
}

// replyService answers requests by their ID, through the client that told of
// them. It never waits: the client says later what came of it, or a timer ends it.
type replyService struct {
	clients *clientService
	agents  *agentService
	now     func() time.Time
	after   func(time.Duration) <-chan time.Time
	open    map[domain.PaneID]*replying
	timer   <-chan time.Time
}

type replying struct {
	id       string
	to       *heldRequest
	reply    func(domain.Result)
	deadline time.Time
	answers  []domain.Answer
	sent     bool
}

func newReplyService(clients *clientService, agents *agentService, now func() time.Time, after func(time.Duration) <-chan time.Time) *replyService {
	return &replyService{clients: clients, agents: agents, now: now, after: after, open: make(map[domain.PaneID]*replying)}
}

func (s *replyService) start(pane domain.PaneID, to *heldRequest, answers []domain.Answer, reply func(domain.Result)) {
	s.open[pane] = &replying{id: rand.Text(), to: to, reply: reply, deadline: s.now().Add(replyWithin), answers: answers}
	s.pass(pane)
	s.schedule()
}

// pass sends the answer in a pane on its way, once there is a client to pass it on.
func (s *replyService) pass(pane domain.PaneID) {
	r := s.open[pane]
	if r == nil || r.sent || r.to.from == 0 {
		return
	}
	r.sent = true
	s.clients.send(r.to.from, domain.PassAnswer{
		ID: r.id, Conversation: r.to.who.Conversation, Child: r.to.who.Child, Request: string(r.to.name), Answers: r.answers,
	})
}

// passed ends an answer by the word of the client that passed it on.
func (s *replyService) passed(client domain.ClientID, c domain.AnswerPassed) error {
	for pane, r := range s.open {
		if r.id != c.ID || r.to.from != client {
			continue
		}
		switch c.How {
		case domain.AnswerAccepted:
			s.agents.settled(pane, r.to, false)
			s.finish(pane, nil)
		case domain.AnswerLate:
			s.agents.settled(pane, r.to, true)
			s.finish(pane, domain.ErrQuestionGone)
		default:
			err := errNoEffect
			if c.Why != "" {
				err = fmt.Errorf("%w: %s", err, c.Why)
			}
			s.finish(pane, err)
		}
		return nil
	}
	return errNotAwaited
}

func (s *replyService) finish(pane domain.PaneID, err error) {
	r := s.open[pane]
	delete(s.open, pane)
	r.reply(domain.Result{Err: err})
}

func (s *replyService) due() <-chan time.Time { return s.timer }

func (s *replyService) schedule() {
	if s.timer != nil {
		return // those that began first end first
	}
	var next time.Time
	for _, r := range s.open {
		if next.IsZero() || r.deadline.Before(next) {
			next = r.deadline
		}
	}
	if !next.IsZero() {
		s.timer = s.after(next.Sub(s.now()))
	}
}

func (s *replyService) tick() {
	s.timer = nil
	for pane, r := range s.open {
		if !s.now().Before(r.deadline) {
			s.finish(pane, errNoWord)
		}
	}
	s.schedule()
}

func (s *replyService) unreachable(client domain.ClientID) {
	for pane, r := range s.open {
		if r.to.from == client {
			s.finish(pane, errUnreachable)
		}
	}
}

func (s *replyService) forget(pane domain.PaneID) {
	if s.open[pane] != nil {
		s.finish(pane, errWindowGone)
	}
}

// stop answers whoever still waits when the server ends.
func (s *replyService) stop() {
	for pane := range s.open {
		s.finish(pane, errStopped)
	}
}
