package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// unsureServer has an agent that worked on more than the question.
type unsureServer struct {
	Server
	events chan domain.Event
}

func (s *unsureServer) Request(c domain.Command) <-chan domain.Result {
	reply := make(chan domain.Result, 1)
	win := domain.WindowInfo{Session: 1, SessionName: "1", Window: 1, Pane: 1, Agent: domain.Agent{Kind: "claude", State: domain.AgentIdle}}
	switch c.(type) {
	case domain.ListWindows:
		reply <- domain.Result{Windows: []domain.WindowInfo{win}}
	case domain.PromptAgent:
		s.events <- domain.PromptFollowed{Pane: 1, Started: true, Over: true, Unsure: true, Agent: win.Agent}
		reply <- domain.Result{PromptFollowed: true}
	default:
		reply <- domain.Result{Err: errors.New("not expected")}
	}
	return reply
}

func (s *unsureServer) Events() <-chan domain.Event { return s.events }
func (s *unsureServer) Close()                      {}

func TestAskFailsIfThereIsNoTellingWhichAnswerIsIts(t *testing.T) {
	t.Setenv(PaneEnv, "")
	for name, tc := range map[string]struct {
		run  func(*App) error
		code int
	}{
		"ask":           {func(a *App) error { return a.askAgent([]string{"1:1", "which port?"}) }, 1},
		"prompt --wait": {func(a *App) error { return a.promptAgent([]string{"1:1", "fix it", "--wait"}) }, 0},
	} {
		server := &unsureServer{events: make(chan domain.Event, 1)}
		err := tc.run(&App{opts: Options{Dial: func() (Server, error) { return server, nil }}})
		code := 0
		if err != nil {
			code = ExitCode(err)
		}
		if code != tc.code || code != 0 && !strings.Contains(err.Error(), "cannot tell which answer") {
			t.Errorf("%s exits with %d: %v", name, code, err)
		}
	}
}
