package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var claudeScreen = screenRules{
	seen: true,
	blocked: []screenRule{
		// A permission prompt: "Do you want to proceed?" (or "to make
		// this edit to main.go?" and the like), "❯ 1. Yes", ... "3.
		// No, and tell Claude what to do differently (esc)".
		{all: []string{"do you want to"}, any: cancels, re: yesFirst},
		// Leaving plan mode.
		{all: []string{"ready to execute. would you like to proceed?"}, re: yesFirst},
		// The same from 2.1.337 on, which has "Ready to code?" above it.
		{all: []string{"would you like to proceed?"}, any: []string{"no, keep planning", "esc to cancel"}, re: yesFirst},
		{all: []string{"enter plan mode?", "yes, enter plan mode"}},
		{all: []string{"run a dynamic workflow?", "yes, run it"}},
		// While someone types, a question waits (2.1.339 on): "Claude has a
		// question for you. It shows once you send or clear what you're
		// typing." Its title says idle meanwhile.
		{all: []string{"claude has a question for you. it shows once you send or clear"}},
		{all: []string{"a request is waiting for your answer. it shows once this"}},
		// Before the first prompt.
		{all: []string{"↑/↓ to navigate · enter to continue"}},
		{all: []string{"quick safety check: is this a project you created or one you trust?", "yes, i trust this"}},
		{all: []string{"managed settings require approval", "yes, i trust these settings"}},
		// Any other dialog, such as trusting a folder.
		{all: []string{"enter to confirm", "esc to cancel"}},
		// A question for the user.
		{all: []string{"enter to select", "to navigate", "esc to cancel"}},
		// One of several questions, in a window that leaves out the rest:
		// "←/→ to switch · enter to select · esc to cancel".
		{all: []string{"←/→ to switch", "enter to select", "esc to cancel"}},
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
