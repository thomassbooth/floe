package terminal

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var codexScreen = screenRules{
	blocked: []screenRule{
		// The approval overlay's footer.
		{all: []string{"press enter to confirm or esc to cancel"}},
		// "Would you like to run the following command?" and the
		// like, above "› 1. Yes, proceed (y)".
		{any: cancels, re: regexp.MustCompile(`(?s)(would you like|do you want) to .*?\?.*\n1\. yes\b`)},
		// Older versions: "Allow command?" and "Yes (y)".
		{all: []string{"allow command?", "yes (y)"}},
		{in: regionTitle, all: []string{"action required"}},
		// Before the first prompt. None has a footer in common with
		// the rest, and a small window cuts the choices off.
		{all: []string{"choose how you want to use codex", "sign in with"}},
		{all: []string{"trust this folder?", "your trust decision will be saved"}},
		// At the first start after its hooks changed.
		{all: []string{"hooks need review", "trust all and continue"}},
	},
	working: []screenRule{
		// "• Working (5s • esc to interrupt)".
		{all: []string{"esc to interrupt"}},
		{in: regionTitle, re: regexp.MustCompile(`(?:^| )[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏](?: |$)`)},
	},
	idle: []screenRule{
		// "gpt-5 high · ~/project" below the prompt, which every dialog
		// takes the place of.
		{re: regexp.MustCompile(`(?m)^\S+ (?:default|none|minimal|low|medium|high|xhigh|max)\b.* · [~/]`)},
	},
	otherwise: domain.AgentIdle,
}
