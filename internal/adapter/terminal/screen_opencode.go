package terminal

import "github.com/thomassbooth/floe/internal/domain"

var openCodeScreen = screenRules{
	blocked: []screenRule{
		{all: []string{"△ permission required"}},
	},
	working: []screenRule{
		{all: []string{"esc interrupt"}},
		{all: []string{"esc again to interrupt"}},
		{all: []string{"esc to interrupt"}},
	},
	otherwise: domain.AgentIdle,
}
