package service

import (
	"errors"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// promptReady bounds the wait for an agent that has said it is idle to read
// keys. It is short of how long floe agent prompt waits for a result.
const promptReady = 15 * time.Second

var errNotReady = errors.New("the agent is not ready for a prompt, so nothing was typed")

// promptService types prompts into agents. An agent's first hook can run
// before it reads keys, and would then take the prompt and its enter for one
// paste, which it does not submit. So a prompt is held until the agent is
// ready, without the actor ever waiting for it.
type promptService struct {
	server   *domain.Server
	host     PaneHost
	activity *activityService
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	// held are the prompts of each pane, in the order they came.
	held  map[domain.PaneID][]heldPrompt
	timer <-chan time.Time
	// follow has a client told what becomes of the prompt it had typed at a time,
	// if the pane's agent reports that.
	follow func(domain.ClientID, domain.PaneID, time.Time) bool
}

type heldPrompt struct {
	client   domain.ClientID
	follow   bool
	text     string
	by       beginner
	deadline time.Time
	// still says why the text is not to be typed after all, or is nil if nothing can
	// change that.
	still func() error
	reply func(domain.Result)
}

func newPromptService(server *domain.Server, host PaneHost, activity *activityService, follow func(domain.ClientID, domain.PaneID, time.Time) bool, now func() time.Time, after func(time.Duration) <-chan time.Time) *promptService {
	return &promptService{
		server: server, host: host, activity: activity, follow: follow,
		now: now, after: after, held: make(map[domain.PaneID][]heldPrompt),
	}
}

// start types a prompt for by, or holds it until the agent is ready; reply gets the
// result.
func (s *promptService) start(client domain.ClientID, c domain.PromptAgent, by beginner, reply func(domain.Result)) {
	s.startIf(client, c, by, nil, reply)
}

// startIf is start for a prompt that still can call off until it is typed.
func (s *promptService) startIf(client domain.ClientID, c domain.PromptAgent, by beginner, still func() error, reply func(domain.Result)) {
	s.held[c.Pane] = append(s.held[c.Pane], heldPrompt{
		client: client, follow: c.Follow, text: c.Text, by: by, deadline: s.now().Add(promptReady), still: still, reply: reply,
	})
	s.advance(c.Pane)
}

// advance types the pane's prompts if its agent is ready for them, and
// refuses them if the agent has come to need an answer or has gone.
func (s *promptService) advance(pane domain.PaneID) {
	if len(s.held[pane]) == 0 {
		return
	}
	ready, err := s.ready(pane)
	switch {
	case err != nil:
		s.refuse(pane, err)
	case ready:
		s.enter(pane)
	default:
		s.expire(pane)
	}
}

func (s *promptService) enter(pane domain.PaneID) {
	held := s.held[pane]
	delete(s.held, pane)
	called, state := "", domain.AgentNone
	if sess, ok := s.server.SessionForPane(pane); ok {
		w, _ := sess.WindowForPane(pane)
		called, state = w.Agent.Kind, w.Agent.State
	}
	for _, p := range held {
		if p.still != nil {
			if err := p.still(); err != nil {
				p.reply(domain.Result{Err: err})
				continue
			}
		}
		typed := s.now()
		// What the agent last said can lag behind what its window shows.
		if !s.host.Prompt(pane, called, p.text) {
			p.reply(domain.Result{Err: domain.ErrAgentBlocked})
			continue
		}
		s.activity.sent(pane, state, p.by)
		p.reply(domain.Result{PromptFollowed: p.follow && s.follow(p.client, pane, typed)})
	}
}

// ready refuses an agent that is waiting for an answer, or may be, and a shell that
// would run the prompt as a command. A program floe does not recognise may still be
// an agent, so it gets the prompt, as does a pane the system will not tell
// about.
func (s *promptService) ready(pane domain.PaneID) (bool, error) {
	sess, ok := s.server.SessionForPane(pane)
	if !ok {
		return false, errWindowGone
	}
	w, _ := sess.WindowForPane(pane)
	switch w.Agent.State {
	case domain.AgentBlocked:
		return false, domain.ErrAgentBlocked
	case domain.AgentQuiet:
		return false, domain.ErrAgentQuiet
	}
	if atPrompt, known := s.host.AtPrompt(pane); known && atPrompt {
		return false, errNoAgentRunning
	}
	return s.host.ReadsPrompts(pane, w.Agent.Kind), nil
}

// expire refuses the pane's prompts that have waited too long.
func (s *promptService) expire(pane domain.PaneID) {
	now := s.now()
	kept := slices.DeleteFunc(s.held[pane], func(p heldPrompt) bool {
		if now.Before(p.deadline) {
			return false
		}
		p.reply(domain.Result{Err: errNotReady})
		return true
	})
	if len(kept) == 0 {
		delete(s.held, pane)
		return
	}
	s.held[pane] = kept
	if s.timer == nil {
		s.timer = s.after(kept[0].deadline.Sub(now))
	}
}

func (s *promptService) refuse(pane domain.PaneID, err error) {
	held := s.held[pane]
	delete(s.held, pane)
	for _, p := range held {
		p.reply(domain.Result{Err: err})
	}
}

func (s *promptService) due() <-chan time.Time { return s.timer }

func (s *promptService) tick() {
	s.timer = nil
	for pane := range s.held {
		s.advance(pane)
	}
}

func (s *promptService) forget(pane domain.PaneID) { s.refuse(pane, errWindowGone) }

// stop answers whoever still waits when the server ends.
func (s *promptService) stop() {
	for pane := range s.held {
		s.refuse(pane, errStopped)
	}
}
