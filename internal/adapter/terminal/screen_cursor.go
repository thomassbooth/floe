package terminal

import "github.com/thomassbooth/floe/internal/domain"

var cursorScreen = screenRules{
	blocked: []screenRule{
		// "Run this command?" with "Run (once) (y)" and "Skip (esc
		// or n)".
		{all: []string{"run this command?", "skip (esc or n)"}},
		{all: []string{"write to this file?", "proceed (y)"}},
	},
	working: []screenRule{
		{all: []string{"ctrl+c to stop"}},
	},
	otherwise: domain.AgentIdle,
}
