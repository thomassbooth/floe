package service

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// agentService keeps track of the coding agents in panes. Two sources say
// what an agent is doing: the agent itself, through ReportAgent from its
// hooks, and what the host sees on its screen. A report is exact, so it
// wins for as long as the agent is running; the screen covers agents that
// report nothing.
type agentService struct {
	server *domain.Server
	now    func() time.Time
	// reported is each pane's latest report, and seq the order number of
	// the latest report for each pane, kept after the agent exits so a
	// late report from it is still dropped.
	reported map[domain.PaneID]sighting
	seq      map[domain.PaneID]int64
	// seen is what the host last saw on each pane's screen.
	seen map[domain.PaneID]sighting
	// sent is the list of agents clients were last sent.
	sent []domain.WindowInfo
}

// sighting is one source's view of a pane's agent.
type sighting struct {
	kind    string
	state   domain.AgentState
	message string
}

func newAgentService(server *domain.Server, now func() time.Time) *agentService {
	return &agentService{
		server:   server,
		now:      now,
		reported: make(map[domain.PaneID]sighting),
		seq:      make(map[domain.PaneID]int64),
		seen:     make(map[domain.PaneID]sighting),
	}
}

// report takes what an agent said about itself. It returns the session
// whose window changed, if one did.
func (a *agentService) report(r domain.ReportAgent) (*domain.Session, bool, error) {
	sess, ok := a.server.SessionForPane(r.Pane)
	if !ok {
		return nil, false, errWindowGone
	}
	if last, ok := a.seq[r.Pane]; ok && r.Seq < last {
		return nil, false, nil // overtaken by a later report
	}
	a.seq[r.Pane] = r.Seq
	if r.State == domain.AgentNone {
		delete(a.reported, r.Pane)
	} else {
		a.reported[r.Pane] = sighting{kind: r.Kind, state: r.State, message: r.Message}
	}
	return sess, a.update(sess, r.Pane), nil
}

// sighted takes what the host saw on a pane's screen. It returns the
// session whose window changed, if one did.
func (a *agentService) sighted(n domain.PaneNotice) (*domain.Session, bool) {
	sess, ok := a.server.SessionForPane(n.Pane)
	if !ok {
		return nil, false
	}
	if n.AtPrompt {
		// Back at the shell, so the agent has exited, even if it never
		// said so.
		delete(a.reported, n.Pane)
	}
	if n.Agent == domain.AgentNone {
		delete(a.seen, n.Pane)
	} else {
		a.seen[n.Pane] = sighting{kind: n.Text, state: n.Agent}
	}
	return sess, a.update(sess, n.Pane)
}

// update gives a pane's window what the two sources say together. It
// reports whether the window changed.
func (a *agentService) update(sess *domain.Session, pane domain.PaneID) bool {
	seen, sawIt := a.seen[pane]
	now, ok := a.reported[pane]
	if !ok {
		now = seen
	} else if now.kind == "" && sawIt {
		now.kind = seen.kind
	}
	if now.kind == "" && now.state != domain.AgentNone {
		now.kind = "agent"
	}
	return sess.SetAgent(pane, now.kind, now.state, now.message, a.now(), a.watched(sess, pane))
}

// watched reports whether someone is looking at a pane: its window has
// focus in a session that a client is showing, in a terminal that has the
// desktop's focus.
func (a *agentService) watched(sess *domain.Session, pane domain.PaneID) bool {
	if !a.server.Watched(sess.ID()) {
		return false
	}
	w, ok := sess.Focused()
	return ok && w.Pane == pane
}

// forget drops a pane that has exited.
func (a *agentService) forget(pane domain.PaneID) {
	delete(a.reported, pane)
	delete(a.seen, pane)
	delete(a.seq, pane)
}

// changes returns the list of agents if it differs from the one clients
// were last sent, and remembers it as sent. With it come the agents that
// have just come to need someone: blocked, or done unseen.
func (a *agentService) changes() (list, needy []domain.WindowInfo, changed bool) {
	now := a.server.Agents()
	if slices.Equal(now, a.sent) {
		return nil, nil, false
	}
	before := make(map[domain.PaneID]string, len(a.sent))
	for _, w := range a.sent {
		before[w.Pane] = w.Agent.Status()
	}
	for _, w := range now {
		if w.Agent.Attention() && before[w.Pane] != w.Agent.Status() {
			needy = append(needy, w)
		}
	}
	a.sent = now
	return now, needy, true
}

// notifyAbout picks the client to raise a desktop notification about an
// agent that needs someone: the most recently active, since that is the
// terminal in front of whoever uses floe, and asking every client would
// raise one notification per terminal. It reports false when nobody needs
// telling, because that client shows the agent's window in a terminal
// with the desktop's focus.
func (a *agentService) notifyAbout(w domain.WindowInfo) (domain.ClientID, bool) {
	c, ok := a.server.MostRecentClient()
	if !ok {
		return 0, false
	}
	if c.Session == w.Session && !c.Background {
		if sess, ok := a.server.Session(w.Session); ok {
			if f, ok := sess.Focused(); ok && f.ID == w.Window {
				return 0, false
			}
		}
	}
	return c.ID, true
}

// list returns the agents as clients were last told.
func (a *agentService) list() []domain.WindowInfo {
	return a.sent
}
