package service

import (
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

// sayAgain is how long those who can pass answers on have to say so to the next server.
const sayAgain = 10 * time.Second

// holdAgents writes down what floe knows of the agents, for the next server.
func (s *Service) holdAgents() domain.HeldAgents {
	h := domain.HeldAgents{Ahead: s.agentClock.ahead, Processes: slices.Collect(maps.Values(s.life.watched))}
	h.Standing, h.Made = s.life.life.Standing()
	for _, w := range s.server.Windows() {
		h.Windows = append(h.Windows, s.holdWindow(w))
	}
	return h
}

func (s *Service) holdWindow(w domain.WindowInfo) domain.HeldWindow {
	pane := w.Pane
	h := domain.HeldWindow{
		Pane: pane, Shown: w.Agent.Held(),
		Keyed: s.activity.keyed[pane], Drafted: s.activity.drafted[pane], Wrote: s.activity.wrote[pane],
	}
	s.reconcile.writeDown(pane, &h)
	s.agents.writeDown(pane, &h)
	s.place.writeDown(pane, &h)
	s.driver.writeDown(pane, &h)
	s.answers.writeDown(pane, &h)
	if f, ok := s.jobs.failed[pane]; ok {
		h.Failed, h.FailedAt = f.held(), f.at
	}
	s.jobs.questions.writeDown(pane, &h)
	return h
}

// takeAgents goes on with what holdAgents wrote down.
func (s *Service) takeAgents(h domain.HeldAgents) error {
	s.agentClock.ahead = h.Ahead
	if err := s.life.life.GoOn(h.Standing, h.Made); err != nil {
		return err
	}
	for _, who := range h.Processes {
		s.life.watch(who)
	}
	for _, w := range h.Windows {
		pane := w.Pane
		if _, ok := s.server.SessionForPane(pane); !ok {
			continue
		}
		note := func(in map[domain.PaneID]time.Time, at time.Time) {
			if !at.IsZero() {
				in[pane] = at
			}
		}
		note(s.activity.keyed, w.Keyed)
		note(s.activity.drafted, w.Drafted)
		note(s.activity.wrote, w.Wrote)
		s.reconcile.takeUp(w)
		s.place.takeUp(w)
		s.agents.takeUp(w)
		s.driver.takeUp(w)
		s.answers.takeUp(w)
		if w.Failed != (domain.HeldTurn{}) {
			s.jobs.failed[pane] = failedTurn{agentTurn: turnOf(w.Failed), at: w.FailedAt}
		}
		s.jobs.questions.takeUp(w)
	}
	// Nobody is called for what showed before.
	s.agents.sent = s.server.Agents()
	s.past.changed(s.agents.sent)
	return nil
}

func (t agentTurn) held() domain.HeldTurn {
	return domain.HeldTurn{
		Agent: string(t.id.Execution.Agent), Execution: t.id.Execution.Number, Turn: t.id.Number, Conversation: t.conversation,
	}
}

func turnOf(h domain.HeldTurn) agentTurn {
	return agentTurn{
		id:           agent.TurnID{Execution: agent.ExecutionID{Agent: agent.ID(h.Agent), Number: h.Execution}, Number: h.Turn},
		conversation: h.Conversation,
	}
}

// writeDown comes after reconcileService's, whose screen it adds to.
func (a *agentService) writeDown(pane domain.PaneID, h *domain.HeldWindow) {
	if held := a.held[pane]; held != nil {
		h.Behind = &domain.HeldRest{Agent: held.agent.Held(), Awaited: held.awaited}
	}
	s := a.shows[pane]
	if s == nil {
		return
	}
	h.AtPrompt = s.atPrompt
	if h.Screen != nil {
		n := &h.Screen.Notice
		n.Branch, n.Dir, n.Path, n.Dialog = s.seen.branch, s.seen.dir, s.seen.path, s.seen.dialog
	}
	for _, c := range s.openCalls() {
		h.Calls = append(h.Calls, c.ToolCall)
	}
	for _, r := range s.requests {
		h.Requests = append(h.Requests, domain.HeldRequest{Agent: string(r.key.by), ID: string(r.key.id), Who: r.who, Name: string(r.name), Question: r.question})
	}
}

func (a *agentService) takeUp(h domain.HeldWindow) {
	s := a.show(h.Pane)
	s.atPrompt = h.AtPrompt
	if h.Screen != nil {
		s.see(h.Screen.Notice)
	}
	for _, c := range h.Calls {
		s.calls[c.ID] = c
	}
	for _, r := range h.Requests {
		a.unheard = a.now().Add(sayAgain)
		k := requestKey{by: agent.ID(r.Agent), id: agent.RequestID(r.ID)}
		s.requests[k] = &heldRequest{key: k, who: r.Who, name: agent.RequestID(r.Name), question: r.Question}
	}
	if lead, ok := s.pick(); ok {
		s.lead, s.conversation = lead, s.life.Conversation(lead)
		running := s.life.Children(lead)
		for _, t := range h.Shown.Agent().Subagents {
			i := slices.IndexFunc(running, func(id agent.ID) bool { return s.life.ChildID(id) == t.ID })
			switch {
			case i >= 0:
				s.subagents = append(s.subagents, shownSubagent{id: running[i], Subagent: t})
			case t.Finished():
				s.subagents = append(s.subagents, shownSubagent{over: true, Subagent: t})
			}
		}
	}
	if h.Behind != nil {
		a.held[h.Pane] = &heldRest{turn: a.turn(h.Pane), agent: h.Behind.Agent.Agent(), awaited: h.Behind.Awaited, hides: true}
	}
}

func (r *reconcileService) writeDown(pane domain.PaneID, h *domain.HeldWindow) {
	if s, looked := r.screens[pane]; looked {
		h.Screen = &domain.HeldScreen{
			Notice: domain.PaneNotice{Pane: pane, Kind: domain.NoticeAgent, Text: s.harness, Agent: s.state, Sure: s.sure, Process: s.process},
			Was:    s.was, Since: s.since, Asked: s.asked,
		}
	}
}

func (r *reconcileService) takeUp(h domain.HeldWindow) {
	if h.Screen == nil {
		return
	}
	n := h.Screen.Notice
	r.changed = true
	r.screens[h.Pane] = screenSight{
		harness: n.Text, process: n.Process, state: n.Agent, sure: n.Sure, dialog: n.Dialog,
		was: h.Screen.Was, since: h.Screen.Since, asked: h.Screen.Asked,
	}
}

func (p *placeService) writeDown(pane domain.PaneID, h *domain.HeldWindow) {
	if a := p.panes[pane]; a != nil {
		h.Conversations = slices.Sorted(maps.Keys(a.had))
		if h.Screen != nil {
			h.Screen.Notice.Conversation = a.shows
		}
	}
	for t, at := range p.told {
		if at == pane {
			h.Told = append(h.Told, domain.Conversation{Kind: t.harness, ID: t.conversation})
		}
	}
}

func (p *placeService) takeUp(h domain.HeldWindow) {
	if h.Screen != nil {
		p.sighted(h.Screen.Notice)
	}
	if a := p.panes[h.Pane]; a != nil {
		for _, c := range h.Conversations {
			a.had[c] = true
		}
	}
	for _, c := range h.Told {
		p.told[talk{c.Kind, c.ID}] = h.Pane
	}
}

func (s *driverService) writeDown(pane domain.PaneID, h *domain.HeldWindow) {
	h.First, h.Typed, h.Before = s.first[pane], s.typed[pane], agentTurn{id: s.before[pane]}.held()
}

func (s *driverService) takeUp(h domain.HeldWindow) {
	if h.First != "" {
		s.first[h.Pane] = h.First
	}
	if !h.Typed.IsZero() {
		s.typed[h.Pane], s.before[h.Pane] = h.Typed, turnOf(h.Before).id
	}
}

func (s *answerService) writeDown(pane domain.PaneID, h *domain.HeldWindow) {
	if k, ok := s.unread[pane]; ok {
		h.Unread = &domain.HeldKey{Call: k.call, Dialog: k.dialog}
	}
}

func (s *answerService) takeUp(h domain.HeldWindow) {
	if k := h.Unread; k != nil {
		s.unread[h.Pane] = unreadKey{call: k.Call, dialog: k.Dialog}
	}
}

func (s *questionService) writeDown(pane domain.PaneID, h *domain.HeldWindow) {
	if e, ok := s.ended[pane]; ok {
		h.Ended = &domain.HeldEnd{Task: e.task, By: e.turn.held(), At: e.at}
	}
	q := s.open[pane]
	if q == nil {
		return
	}
	h.Asks = &domain.HeldAsk{ID: q.id, Requests: q.requests, Task: q.task, Leader: q.leader, Since: q.since, Unread: q.unread, Standing: q.standing}
	if t := q.told; t != nil {
		h.Asks.Told = &domain.HeldTold{Leader: t.leader, By: t.by.held(), At: t.at, Times: t.times, Rested: t.rested}
	}
}

func (s *questionService) takeUp(h domain.HeldWindow) {
	if e := h.Ended; e != nil {
		s.ended[h.Pane] = endedTask{task: e.Task, turn: turnOf(e.By), at: e.At}
	}
	if h.Asks == nil {
		return
	}
	a := h.Asks
	q := &openQuestion{id: a.ID, requests: a.Requests, task: a.Task, leader: a.Leader, since: a.Since, unread: a.Unread, standing: a.Standing}
	if t := a.Told; t != nil {
		q.told = &toldQuestion{leader: t.Leader, by: turnOf(t.By), at: t.At, times: t.Times, rested: t.Rested}
	}
	s.open[h.Pane] = q
}
