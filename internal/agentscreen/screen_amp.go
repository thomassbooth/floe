package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var ampScreen = screenRules{
	blocked: []screenRule{
		{all: []string{"waiting for approval"}},
		{all: []string{"allow editing file:"}},
		{all: []string{"allow creating file:"}},
		{all: []string{"approve", "deny with feedback"}},
		{in: regionTitle, all: []string{"plugin confirmation needed"}},
	},
	working: []screenRule{
		{all: []string{"esc to cancel"}},
		{re: regexp.MustCompile(`(?m)^╰\s+\S+\s+(thinking|streaming|running tools|waiting)\s+─`)},
		{in: regionTitle, re: brailleSpinner},
	},
	otherwise: domain.AgentIdle,
}
