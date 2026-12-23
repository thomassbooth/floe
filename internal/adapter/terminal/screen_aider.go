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
	// "░█        Waiting for sonnet" sweeps to and fro until the answer
	// starts, or "=#" where the terminal has no such letters. Versions
	// before 0.83 show nothing.
	working: []screenRule{
		{in: regionLastRow, re: regexp.MustCompile(`^(?:[░█]+|[=#]+) +(?:waiting for|generating commit message with|updating repo map)`)},
	},
	// Its prompt, "> ", "architect> " or "architect multi> ". One that wraps
	// is left out, as an answer that quotes something can end in the same
	// rows.
	idle: []screenRule{
		{in: regionLastRow, re: regexp.MustCompile(`^(?:[\w-]+ multi|[\w-]*)>( |$)`)},
	},
	otherwise: domain.AgentWorking,
}
