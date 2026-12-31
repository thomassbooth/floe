package cli

import (
	"errors"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// endingServer has an agent in window 1:1 until someone watches. Then these events come,
// and it lists the windows that are left, or fails to if it has ended.
type endingServer struct {
	Server
	windows []domain.WindowInfo
	then    []domain.Event
	left    domain.Result
	events  chan domain.Event
}

func (s *endingServer) Request(c domain.Command) <-chan domain.Result {
	reply := make(chan domain.Result, 1)
	switch c.(type) {
	case domain.Watch:
		s.events = make(chan domain.Event, len(s.then))
		for _, ev := range s.then {
			s.events <- ev
		}
		close(s.events)
		reply <- domain.Result{}
	case domain.ListWindows:
		if s.events == nil {
			reply <- domain.Result{Windows: s.windows}
		} else {
			reply <- s.left
		}
	default:
		reply <- domain.Result{Err: errors.New("not expected")}
	}
	return reply
}

func (s *endingServer) Events() <-chan domain.Event { return s.events }
func (s *endingServer) Close()                      {}

// The server ends with its last window, and says so just before.
func TestAWaitTellsAClosedWindowFromALostServer(t *testing.T) {
	t.Setenv(PaneEnv, "")
	agent := domain.WindowInfo{Session: 1, SessionName: "1", Window: 1, Pane: 1, Agent: domain.Agent{Kind: "claude", State: domain.AgentWorking}}
	other := domain.WindowInfo{Session: 2, SessionName: "2", Window: 1, Pane: 2}
	one := domain.SessionsChanged{Sessions: []domain.SessionInfo{{ID: 2, Name: "2"}}}
	ended := domain.Result{Err: errors.New("the floe server stopped")}
	exited := domain.AgentsChanged{Agents: []domain.WindowInfo{other}}
	for name, tc := range map[string]struct {
		then       []domain.Event
		left       domain.Result
		exit, idle int
	}{
		"one of two":                  {[]domain.Event{one}, domain.Result{Windows: []domain.WindowInfo{other}}, 0, exitGone},
		"the last":                    {[]domain.Event{domain.SessionsChanged{}, domain.Detached{}}, ended, 0, exitGone},
		"the last, just after others": {[]domain.Event{one, domain.SessionsChanged{}, domain.Detached{}}, ended, 0, exitGone},
		"the agent went first":        {[]domain.Event{one, exited, domain.Detached{}}, ended, 0, exitGone},
		"none, but the server went":   {[]domain.Event{one, domain.Detached{}}, ended, 1, 1},
	} {
		for until, want := range map[string]int{"exit": tc.exit, "idle": tc.idle} {
			server := &endingServer{windows: []domain.WindowInfo{agent, other}, then: tc.then, left: tc.left}
			err := appOn(server).waitAgent([]string{"1:1", "--until", until})
			code := 0
			if err != nil {
				code = ExitCode(err)
			}
			if code != want {
				t.Errorf("%s: --until %s exits with %d (%v), want %d", name, until, code, err, want)
			}
		}
	}
}
