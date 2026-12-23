package terminal

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

// geminiScreen serves Gemini CLI and its fork Qwen Code.
var geminiScreen = screenRules{
	blocked: []screenRule{
		// "Apply this change?" and the like, "● 1. Allow once" (formerly
		// "Yes, allow once") ... "No, suggest changes (esc)".
		{
			all: []string{"no, suggest changes"},
			re:  regexp.MustCompile(`(?s)(apply this change\?|allow execution of|do you want to proceed\?).*\n1\. (allow|yes)\b`),
		},
	},
	working: []screenRule{
		// "⠏ Thinking... (esc to cancel, 5s)".
		{all: []string{"esc to cancel"}},
	},
	otherwise: domain.AgentIdle,
}
