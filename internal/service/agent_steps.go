package service

import (
	"maps"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// stepService tells the clients that asked what happens to agents, in the
// domain's words. Nobody is told of what only changes in the model's books.
type stepService struct {
	server  *domain.Server
	clients *clientService
	life    *lifecycle.Lifecycle
	// wall turns when something happened into what clients have for it.
	wall      func(time.Time) time.Time
	followers map[domain.ClientID]bool
	// closed has the windows that closed on agents whose end is yet to be heard.
	closed map[domain.PaneID]domain.WindowInfo
}

func newStepService(server *domain.Server, clients *clientService, life *lifecycle.Lifecycle, wall func(time.Time) time.Time) *stepService {
	return &stepService{
		server: server, clients: clients, life: life, wall: wall,
		followers: make(map[domain.ClientID]bool), closed: make(map[domain.PaneID]domain.WindowInfo),
	}
}

func (s *stepService) follow(c domain.ClientID)   { s.followers[c] = true }
func (s *stepService) unfollow(c domain.ClientID) { delete(s.followers, c) }

// closing is for a pane whose window is about to go.
func (s *stepService) closing(pane domain.PaneID) {
	if w, ok := s.window(pane); ok {
		s.closed[pane] = w
	}
}

func (s *stepService) tell(happened []lifecycle.Happening) {
	for _, h := range happened {
		if len(s.followers) == 0 {
			break
		}
		step, ok := stepOf(h)
		if !ok || h.Moved {
			continue
		}
		step.At = s.wall(step.At)
		if step.What == domain.StepChildStarted {
			step.Text = s.life.Details(h.Agent).About
		}
		if w, ok := s.window(paneOf(h.Window)); ok {
			step.SessionName, step.Window, step.Pane = w.SessionName, w.Window, w.Pane
		}
		step = step.Clean()
		for c := range s.followers {
			s.clients.send(c, step)
		}
	}
	maps.DeleteFunc(s.closed, func(pane domain.PaneID, _ domain.WindowInfo) bool {
		return len(s.life.AllIn(paneWindow(pane))) == 0
	})
}

func (s *stepService) window(pane domain.PaneID) (domain.WindowInfo, bool) {
	sess, ok := s.server.SessionForPane(pane)
	if !ok {
		w, ok := s.closed[pane]
		return w, ok
	}
	w, _ := sess.WindowForPane(pane)
	return domain.WindowInfo{SessionName: sess.Name(), Window: w.ID, Pane: pane}, true
}

// stepOf reports false for what is no step.
func stepOf(h lifecycle.Happening) (domain.AgentStep, bool) {
	s := domain.AgentStep{
		At: h.At, Kind: h.Harness, Agent: string(h.Agent), Parent: string(h.Parent), Subagent: h.Child,
		Turn: h.Turn, Tool: h.Tool,
	}
	started, ended := domain.StepAgentStarted, domain.StepAgentEnded
	if h.Parent != "" {
		started, ended = domain.StepChildStarted, domain.StepChildEnded
	}
	asks := func(kind string, id agent.RequestID, text string) {
		s.What, s.Asks, s.Request, s.Text = domain.StepAsked, kind, string(id), text
	}
	settled := func(how string, id agent.RequestID) {
		s.What, s.How, s.Request = domain.StepSettled, how, string(id)
	}
	switch ev := h.Event.(type) {
	case agent.AgentStarted, agent.ExecutionStarted:
		s.What = started
	case agent.ExecutionExited:
		s.What, s.How = ended, exitWords[ev.Reason]
	case agent.TurnStarted:
		s.What = domain.StepTurnStarted
	case agent.TurnCompleted:
		s.What, s.How = domain.StepTurnEnded, "completed"
	case agent.TurnFailed:
		s.What, s.How, s.Text = domain.StepTurnEnded, "failed", ev.Why
	case agent.TurnInterrupted:
		s.What, s.How = domain.StepTurnEnded, "interrupted"
	case agent.TurnOver:
		s.What, s.How = domain.StepTurnEnded, "unknown"
	case agent.ToolStarted:
		s.What, s.Call = domain.StepToolStarted, string(ev.Call.ID)
	case agent.ToolEnded:
		s.What, s.Call = domain.StepToolEnded, string(ev.Call)
	case agent.InputRequested:
		asks("input", ev.Request, ev.Text)
	case agent.PermissionRequested:
		asks("permission", ev.Request, ev.Text)
	case agent.AttentionRequested:
		asks("unknown", ev.Request, ev.Text)
	case agent.RequestResolved:
		settled("answered", ev.Request)
	case agent.RequestWithdrawn:
		settled("withdrawn", ev.Request)
	case agent.RequestClosed:
		settled("unknown", ev.Request)
	default:
		return domain.AgentStep{}, false
	}
	return s, true
}

var exitWords = map[agent.ExitReason]string{
	agent.Finished: "finished", agent.Crashed: "crashed", agent.Stopped: "stopped", agent.ExitUnknown: "unknown",
}
