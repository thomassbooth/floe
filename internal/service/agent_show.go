package service

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

const (
	// taskLinger is how long a finished subagent stays listed.
	taskLinger = time.Minute
	// maxLingering is how many of them stay in a sandbox, the last that came. It is more than a
	// window lists.
	maxLingering = 64
	// wakeGrace is how long an agent has to wake up and take in what the last
	// of its subagents found, before it counts as done.
	wakeGrace = 2 * time.Second
)

// agentShow is what is needed to show the agents in one pane, besides what the
// lifecycle knows of them.
type agentShow struct {
	pane   domain.PaneID
	window string
	// from is the sandbox that what the agent says may come from.
	from    func() heard.Sandbox
	life    *lifecycle.Lifecycle
	screens *reconcileService
	// seen is what the screen last showed.
	seen sighting
	// atPrompt is set while the pane's shell is at its prompt and no agent has
	// been heard of since. One that was put in the background shows again once
	// it is back or does something.
	atPrompt bool
	// calls are what the open calls that floe may be able to answer for are
	// about, by the harness's ID.
	calls map[string]domain.ToolCall
	// fits has what each of them asks in the dialog last compared with, by the same ID, as
	// one in a sandbox can make that slow.
	fits map[string]fit
	with sighting
	// requests are the open ones that can be answered by their ID.
	requests map[requestKey]*heldRequest

	// lead is the agent shown, and conversation the one it is in.
	lead         agent.ID
	conversation string
	subagents    []shownSubagent
	// othersBusy is set while the lead rests and only what it runs is busy.
	othersBusy bool
	// wakes is until when the lead may yet wake up, or zero.
	wakes time.Time
}

type sighting struct {
	kind, branch, dir, path string
	dialog                  *domain.Dialog
}

// fit is the question that a call is in a dialog, or ok unset if the dialog is about another.
type fit struct {
	question *domain.Question
	ok       bool
}

type shownSubagent struct {
	id   agent.ID
	over bool
	domain.Subagent
}

func newAgentShow(pane domain.PaneID, from func() heard.Sandbox, life *lifecycle.Lifecycle, screens *reconcileService) *agentShow {
	return &agentShow{pane: pane, from: from, window: paneWindow(pane), life: life, screens: screens, calls: make(map[string]domain.ToolCall), fits: make(map[string]fit), requests: make(map[requestKey]*heldRequest)}
}

func (s *agentShow) sighted(n domain.PaneNotice) {
	s.seen = sighting{}
	switch {
	case n.AtPrompt:
		s.atPrompt = true
	case n.Agent != domain.AgentNone:
		s.atPrompt = false
		s.see(n)
	}
}

func (s *agentShow) see(n domain.PaneNotice) {
	s.seen = sighting{kind: n.Text, branch: n.Branch, dir: n.Dir, path: n.Path, dialog: n.Dialog}
}

// agent is what to show now. The window itself knows the rest: since when,
// whether anyone has seen it and what the agent says it is doing. afresh is set
// when that last is no longer about this agent or its conversation.
func (s *agentShow) agent(now time.Time) (shown domain.Agent, afresh bool) {
	lead, ok := s.pick()
	if !ok {
		s.lead, s.conversation, s.subagents, s.othersBusy, s.wakes = "", "", nil, false, time.Time{}
		return domain.Agent{}, false
	}
	conversation := s.life.Conversation(lead)
	if lead != s.lead {
		afresh = s.lead != ""
		s.subagents, s.othersBusy, s.wakes = nil, false, time.Time{}
	} else if s.conversation != "" && conversation != s.conversation {
		afresh = true
		s.subagents = slices.DeleteFunc(s.subagents, func(t shownSubagent) bool { return t.over })
	}
	s.lead, s.conversation = lead, conversation

	s.followSubagents(now)
	state, message := s.state(now)
	why, failed := agent.Failure{}, false
	if state == domain.AgentIdle {
		why, failed = s.life.Failure(lead)
		message = why.Why
	}
	question, _, asks := s.question()
	if r := s.request(); r != nil {
		question, asks = r.question, true
	}
	if asks && state != domain.AgentBlocked {
		// The hooks can miss that it asks.
		state, message, failed = domain.AgentBlocked, "", false
	}
	if !asks && !failed && s.screens.quiet(s.pane, lead) {
		state, message = domain.AgentQuiet, ""
	}
	from := s.from()
	return domain.Agent{
		Kind: cmp.Or(s.life.Harness(lead), s.seen.kind, "agent"), State: state,
		Failed: failed, Failure: failureKinds[why.Kind], Resets: why.Resets, Message: heard.From(from, message),
		Branch: heard.From(from, s.seen.branch), Dir: heard.From(from, s.seen.dir), Path: heard.From(from, s.seen.path),
		Prompt: heard.From(from, s.life.Prompt(lead)), Subagents: s.listed(now), Question: heard.From(from, question),
	}, afresh
}

// pick returns the agent to show of those in the pane: the one that most needs
// someone, else one on the screen, else the newest.
func (s *agentShow) pick() (agent.ID, bool) {
	if s.atPrompt {
		return "", false
	}
	leads := s.life.In(s.window)
	if len(leads) == 0 {
		return "", false
	}
	front, _ := s.screens.inFront(s.pane)
	onScreen := func(id agent.ID) int {
		if id == front {
			return 1
		}
		return 0
	}
	failed := func(id agent.ID) int {
		if _, failed := s.life.Failure(id); failed {
			return 1
		}
		return 0
	}
	slices.Reverse(leads)
	return slices.MaxFunc(leads, func(a, b agent.ID) int {
		return cmp.Or(
			// The states are in order of how pressing they are.
			cmp.Compare(shownAs[s.life.TeamStatus(a).State], shownAs[s.life.TeamStatus(b).State]),
			cmp.Compare(failed(a), failed(b)),
			cmp.Compare(onScreen(a), onScreen(b)),
		)
	}), true
}

// state is that of the lead and all it runs: it is not done while one of those
// works, nor when the last of them has only just finished, as that may wake it.
func (s *agentShow) state(now time.Time) (domain.AgentState, string) {
	team := s.life.TeamStatus(s.lead)
	state := shownAs[team.State]
	if state == domain.AgentIdle {
		if s.othersBusy {
			s.othersBusy, s.wakes = false, now.Add(wakeGrace)
		}
		if now.Before(s.wakes) {
			return domain.AgentWorking, ""
		}
		return state, ""
	}
	s.wakes = time.Time{}
	self := s.life.Status(s.lead)
	s.othersBusy = self == agent.StatusIdle || self == agent.StatusFailed
	if state == domain.AgentBlocked {
		return state, team.Needs[0].Request.Text
	}
	return state, ""
}

// followSubagents notes when each of the lead's subagents came to do what it
// does now, and which have gone.
func (s *agentShow) followSubagents(now time.Time) {
	running, listed := make(map[agent.ID]bool), make(map[agent.ID]bool)
	for _, t := range s.subagents {
		listed[t.id] = true
	}
	for _, id := range s.life.Children(s.lead) {
		running[id] = true
		if !listed[id] {
			s.subagents = append(s.subagents, shownSubagent{id: id})
		}
	}
	for i := range s.subagents {
		t := &s.subagents[i]
		t.over = !running[t.id]
		a, _ := s.life.Agent(t.id)
		state, message := domain.AgentIdle, ""
		if !t.over {
			state, message = s.describe(t, a)
		}
		// Its parent deals with that, so it says nothing of the parent's state.
		failed := state == domain.AgentIdle && a.Execution.Turn.State == agent.Failed
		if failed {
			message = a.Execution.Turn.Failure.Why
		}
		if state != t.State {
			t.State, t.Since = state, now
		}
		t.Failed, t.Message = failed, heard.From(s.from(), message)
	}
	more := len(s.subagents) - len(running) - maxLingering
	s.subagents = slices.DeleteFunc(s.subagents, func(t shownSubagent) bool {
		if !t.over {
			return false
		}
		more--
		return more >= 0 && s.bounded() || t.gone(now)
	})
}

// describe brings a running subagent's details up to date, which can come after
// it began, and returns what it does.
func (s *agentShow) describe(t *shownSubagent, a agent.Agent) (domain.AgentState, string) {
	about := s.life.Details(t.id)
	t.ID, t.Kind, t.Description = s.life.ChildID(t.id), cmp.Or(about.Kind, a.Name), heard.From(s.from(), about.About)
	switch a.Status() {
	case agent.StatusNeedsPermission, agent.StatusNeedsInput, agent.StatusNeedsSomeone:
		return domain.AgentBlocked, a.Execution.Requests[0].Text
	case agent.StatusWorking:
		return domain.AgentWorking, ""
	}
	return domain.AgentIdle, ""
}

// gone reports whether a subagent finished too long ago to be listed.
func (t shownSubagent) gone(now time.Time) bool {
	return t.Finished() && now.Sub(t.Since) >= taskLinger
}

// listed never shares its result, as clients' snapshots keep it.
func (s *agentShow) listed(now time.Time) []domain.Subagent {
	var out []domain.Subagent
	for _, t := range s.subagents {
		if !t.gone(now) {
			out = append(out, t.Subagent)
		}
	}
	return out
}

// due is when time alone next changes what shows, or zero.
func (s *agentShow) due(now time.Time) time.Time {
	var next time.Time
	if now.Before(s.wakes) {
		next = s.wakes
	}
	for _, t := range s.subagents {
		if !t.Finished() || t.gone(now) {
			continue
		}
		if at := t.Since.Add(taskLinger); next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return next
}

// openCall is a tool call that may be what the pane's window asks about.
type openCall struct {
	domain.ToolCall
	by agent.ID
}

// maxHeldOpen bounds the calls, and the requests, of a sandbox's window that floe can answer
// for, as each can be long.
const maxHeldOpen = 64

// bounded reports whether only so much is kept, as the agent can be one that is made up.
func (s *agentShow) bounded() bool { return s.from() != heard.Nowhere }

// heldText is how much text there is in the calls that are held.
func (s *agentShow) heldText() (n int) {
	for _, c := range s.openCalls() {
		long, _ := heldSize(partsOf(c.ToolCall), c.Items)
		n += long
	}
	return n
}

// noteCall also drops what is known of calls that are over. Of those of one in a sandbox it keeps
// the last ones, with as much text as there is room for.
func (s *agentShow) noteCall(c domain.ToolCall, room int) {
	s.calls[c.ID] = c
	delete(s.fits, c.ID)
	open := s.openCalls()
	clear(s.calls)
	if s.bounded() {
		open = open[max(0, len(open)-maxHeldOpen):]
		for i, o := range slices.Backward(open) {
			long, _ := heldSize(partsOf(o.ToolCall), o.Items)
			if room -= long; room < 0 {
				open = open[i+1:]
				break
			}
		}
	}
	for _, o := range open {
		s.calls[o.ID] = o.ToolCall
	}
	maps.DeleteFunc(s.fits, func(id string, _ fit) bool { _, kept := s.calls[id]; return !kept })
}

// openCalls has those of every agent in the pane, each agent's oldest first.
func (s *agentShow) openCalls() []openCall {
	var out []openCall
	for _, id := range s.life.AllIn(s.window) {
		for _, call := range s.life.Calls(id) {
			if c, ok := s.calls[string(call)]; ok {
				out = append(out, openCall{ToolCall: c, by: id})
			}
		}
	}
	return out
}

// question returns what the agent shown asks, if its window shows a dialog that
// fits a call of its own, and the ID of that call. One that fits another agent's
// as well, such as a subagent's, could be either's, so it counts as neither,
// but someone asks all the same. The same goes for two calls that look alike in
// the dialog and are not, such as where only one runs in the background.
func (s *agentShow) question() (q *domain.Question, call string, asks bool) {
	driver, ok := agentscreen.DriverFor(s.seen.kind)
	if s.seen.dialog == nil || !ok {
		return nil, "", false
	}
	if s.with.kind != s.seen.kind || !reflect.DeepEqual(s.with.dialog, s.seen.dialog) {
		clear(s.fits)
	}
	s.with = s.seen
	for _, c := range slices.Backward(s.openCalls()) {
		f, known := s.fits[c.ID]
		if !known {
			f.question, f.ok = driver.Question(c.ToolCall, *s.seen.dialog)
			s.fits[c.ID] = f
		}
		asked := f.question
		switch {
		case !f.ok:
		case c.by != s.lead:
			return nil, "", true
		case q == nil:
			q, call, asks = asked, c.ID, true
		case !reflect.DeepEqual(asked.Items, q.Items):
			return nil, "", true
		}
	}
	return q, call, asks
}
