package agentscreen

import (
	"regexp"
	"slices"
)

// kiloScreen has no idle rule: the prompt stays in sight below an open menu, such
// as the model picker, which in a tall window is above the rows that rules see.
var kiloScreen = screenRules{
	blocked: slices.Concat(openCodeAsks, []screenRule{
		// Its title has these icons only if the user turned them on. It also
		// warns of a lost network, which needs nobody.
		{in: regionTitle, re: regexp.MustCompile(`^(?:⚠|🔶) kilo cli`), none: kiloOffline},
		// A narrow window breaks the footer of a question into rows.
		{re: regexp.MustCompile(`enter\s+(?:submit|toggle|confirm)\s+esc\s+dismiss`)},
		// A question that is too tall for the window has its end, footer and all,
		// cut off. No other time does a list end the screen in place of the prompt.
		{in: regionBarred, re: regexp.MustCompile(`(?m)^\d+\. `), none: kiloOffline},
	}),
	working: slices.Concat(openCodeWorks, []screenRule{
		{in: regionTitle, re: regexp.MustCompile(`^(?:◔|💭) kilo cli`)},
		// The footer while a subagent is in view: "Interrupt esc  Parent up".
		{re: regexp.MustCompile(`interrupt \S+(?: again)? +parent\b`)},
		// These take the prompt's place, and the turn goes on by itself.
		{all: []string{"network disconnected", "press esc to stop this turn."}},
		{all: []string{"network reconnected", "press enter to resume now."}},
	}),
}

var kiloOffline = []string{"network disconnected", "network reconnected", "[waiting for network]"}
