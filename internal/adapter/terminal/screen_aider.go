package terminal

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var aiderScreen = screenRules{
	// Old questions stay on screen, so only one at its very end counts. It
	// ends "(Y)es/(N)o [Yes]: ", maybe with a partial answer.
	blocked: []screenRule{
		{re: regexp.MustCompile(wrapped("(y)es/(n)o") + `[^\[]*(` + wrapped("[yes]:") + `|` + wrapped("[no]:") + `)( \S*)?$`)},
	},
	// Its prompt, "> " or "architect> ". It shows no sign of working,
	// so anything else is taken for work. That goes for a prompt being
	// typed that wraps, as an answer that quotes something can end in the
	// same rows.
	idle: []screenRule{
		{in: regionLastRow, re: regexp.MustCompile(`^[\w-]*>( |$)`)},
	},
	otherwise: domain.AgentWorking,
}
