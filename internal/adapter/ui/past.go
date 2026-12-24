package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// pastLook collects what agents did of late from every machine.
type pastLook struct {
	of      map[*view]domain.AgentPast
	pending int
}

type pastMsg struct {
	by   *pastLook
	on   *view
	past *domain.AgentPast
}

func (m *Model) askPast() (*pastLook, tea.Cmd) {
	look := &pastLook{of: map[*view]domain.AgentPast{}}
	var cmds []tea.Cmd
	for _, v := range m.around() {
		backend := m.backend
		if v != m.view {
			backend = v.link
		}
		if backend == nil || m.several() && m.troubleOf(v) != "" {
			continue
		}
		reply := backend.Request(domain.PastAgents{})
		cmds = append(cmds, func() tea.Msg { return pastMsg{by: look, on: v, past: (<-reply).Past} })
	}
	look.pending = len(cmds)
	return look, tea.Batch(cmds...)
}

func (m *Model) tookPast(msg pastMsg) {
	msg.by.pending--
	if msg.past != nil {
		msg.by.of[msg.on] = byClockHere(*msg.past, msg.on.clockAhead)
	}
	if msg.by == m.missedLook && msg.by.pending == 0 {
		from, to, _ := msg.by.period(m.now())
		m.missed, m.missedAt, m.missedLook = countPast(msg.by.rows(m.around(), from, to)), m.now(), nil
	}
}

func byClockHere(p domain.AgentPast, ahead time.Duration) domain.AgentPast {
	here := func(t time.Time) time.Time {
		if t.IsZero() {
			return t
		}
		return t.Add(-ahead)
	}
	p.From, p.To = here(p.From), here(p.To)
	p.Agents = slices.Clone(p.Agents)
	for i := range p.Agents {
		a := &p.Agents[i]
		a.Spans = slices.Clone(a.Spans)
		for j := range a.Spans {
			a.Spans[j].At = here(a.Spans[j].At)
		}
	}
	return p
}

// turnedWithin is how long after the user left another machine this one does not
// speak of them as away.
const turnedWithin = 10 * time.Minute

// cameBack finds out what to say of the time the user was away.
func (m *Model) cameBack() tea.Cmd {
	if !m.turnedAt.IsZero() && m.now().Sub(m.turnedAt) < turnedWithin {
		return nil
	}
	look, cmd := m.askPast()
	m.missedLook = look
	return cmd
}

// missedFor is how long the status bar says what the user missed, unless they
// look at it.
const missedFor = 10 * time.Minute

func (m Model) missedCounts() agentCounts {
	if m.now().Sub(m.missedAt) > missedFor {
		return agentCounts{}
	}
	return m.missed
}

// period is when the user was away last, or else the last hour. Each machine
// knows only when it was used itself, so of several the shortest time counts.
func (l *pastLook) period(now time.Time) (from, to time.Time, away bool) {
	to = now
	for _, p := range l.of {
		if p.From.IsZero() {
			continue
		}
		away = true
		if p.From.After(from) {
			from = p.From
		}
		if !p.To.IsZero() && p.To.Before(to) {
			to = p.To
		}
	}
	if !away || !from.Before(to) {
		return now.Add(-time.Hour), now, false
	}
	return from, to, true
}

// pastRow is what one agent did in a time.
type pastRow struct {
	agentAt
	spans []domain.AgentSpan
	// last is the state it was in at the end, since when, and waited how long
	// it waited for someone in all.
	last   domain.AgentSpan
	waited time.Duration
}

// rows leaves out agents that did nothing.
func (l *pastLook) rows(around []*view, from, to time.Time) []pastRow {
	var out []pastRow
	for _, v := range around {
		for _, a := range l.of[v].Agents {
			r := pastRow{agentAt: agentAt{on: v, WindowInfo: a.WindowInfo}}
			did := false
			for i, s := range a.Spans {
				end := to
				if i+1 < len(a.Spans) {
					end = a.Spans[i+1].At
				}
				if !s.At.Before(to) || !end.After(from) {
					continue
				}
				if s.State == domain.AgentBlocked {
					r.waited += earlier(end, to).Sub(later(s.At, from))
				}
				did = did || s.State == domain.AgentWorking || s.State == domain.AgentBlocked || s.State == domain.AgentQuiet ||
					s.Failed && s.At.After(from)
				r.spans = append(r.spans, s)
				r.last = s
			}
			if did {
				out = append(out, r)
			}
		}
	}
	return out
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// agent is as it was at the end, with what it finished not seen yet.
func (r pastRow) agent() domain.Agent {
	return domain.Agent{Kind: r.Agent.Kind, State: r.last.State, Failed: r.last.Failed, Message: r.last.Message, Unseen: true}
}

func countPast(rows []pastRow) agentCounts {
	list := make([]domain.WindowInfo, len(rows))
	for i, r := range rows {
		list[i].Agent = r.agent()
	}
	c := countAgents(list, 0)
	c.working = 0
	return c
}
