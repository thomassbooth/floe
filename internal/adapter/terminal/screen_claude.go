package terminal

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var claudeScreen = screenRules{
	blocked: []screenRule{
		// A permission prompt: "Do you want to proceed?" (or "to make
		// this edit to main.go?" and the like), "❯ 1. Yes", ... "3.
		// No, and tell Claude what to do differently (esc)".
		{all: []string{"do you want to"}, any: cancels, re: yesFirst},
		// Leaving plan mode.
		{all: []string{"ready to execute. would you like to proceed?"}, re: yesFirst},
		// Any other dialog, such as trusting a folder.
		{all: []string{"enter to confirm", "esc to cancel"}},
		// A question for the user.
		{all: []string{"enter to select", "to navigate", "esc to cancel"}},
	},
	working: []screenRule{
		// "✻ Thinking… (12s · ↑ 1.2k tokens · esc to interrupt)", or
		// in the footer in later versions.
		{all: []string{"esc to interrupt"}},
		// The spinner line with its timer, if the hint is hidden.
		{re: regexp.MustCompile(`(?m)^[✻✳✶✢✽·*] \S[^\n]*…\s*\(\d+[smh]`)},
		// A spinning title: braille up to 2.1.227, half circles after.
		{in: regionTitle, re: regexp.MustCompile(`^[\x{2800}-\x{28FF}\x{25D0}-\x{25D3}] `)},
	},
	idle: []screenRule{
		// The resting title, "✳ Fix the test", with no dialog open.
		// A turn cut short or a question told no runs no hook, so
		// this is how floe learns the agent is back at its prompt.
		{in: regionTitle, re: regexp.MustCompile(`^✳ `), none: claudeDialogs},
	},
	otherwise: domain.AgentIdle,
}
