package service

import (
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	errAsksItself     = errors.New("that is your own window: ask another agent")
	errAsksWhileAsked = errors.New("your agent is answering another agent's question, and cannot ask one until it is done: answer with what you know")
)

// askService knows which agents are answering a question of another, by the client
// that waits for the answer. It goes by that and not by the agent's turns, so it
// holds for agents that report nothing.
type askService struct {
	answering map[domain.ClientID]domain.PaneID
}

func newAskService() *askService {
	return &askService{answering: make(map[domain.ClientID]domain.PaneID)}
}

func (s *askService) open(client domain.ClientID, c domain.PromptAgent) error {
	if c.Asker != 0 {
		if c.Asker == c.Pane {
			return errAsksItself
		}
		for _, pane := range s.answering {
			if pane == c.Asker {
				return errAsksWhileAsked
			}
		}
	}
	s.answering[client] = c.Pane
	return nil
}

func (s *askService) close(client domain.ClientID) { delete(s.answering, client) }
