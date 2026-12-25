package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

// geminiPrompt is the empty prompt's placeholder, which every dialog takes the
// place of. With it on screen, a dialog's words are only quoted.
var geminiPrompt = []string{"type your message or @path/to/file"}

var geminiScreen = screenRules{
	blocked: []screenRule{
		// "✋  Action Required (project)", also when a command it runs has
		// stopped at what looks like a question.
		{in: regionTitle, re: regexp.MustCompile(`^✋ +action required`)},
		// "● 1. Allow once" (formerly "Yes, allow once") ... "No, suggest
		// changes (esc)" below what it wants to do.
		{
			all:  []string{"no, suggest changes"},
			any:  []string{"apply this change?", "allow execution of", "allow access to the following?", "do you want to proceed?"},
			none: geminiPrompt,
			re:   regexp.MustCompile(`(?m)^1\. (allow|yes)\b`),
		},
		// The footer of its questions, of a plan to approve and of consent:
		// "Enter to select · ↑/↓ to navigate · Esc to cancel". Menus the user
		// opens say "Esc to close".
		{any: []string{"enter to select · ", "enter to submit · "}, all: []string{" · esc to cancel"}, none: geminiPrompt},
		// Trusting a folder. What the folder holds can push the question off.
		{all: []string{"trust folder (", "trust parent folder (", "don't trust"}, none: geminiPrompt},
		{all: []string{"do you trust the following folders being added to this workspace?", "yes, and remember"}, none: geminiPrompt},
		// Signing in.
		{all: []string{"how would you like to authenticate for this project?", "use enter to select"}, none: geminiPrompt},
		{all: []string{"enter gemini api key", "press enter to submit"}, none: geminiPrompt},
		{all: []string{"waiting for authentication...", "to cancel)"}, none: geminiPrompt},
		{all: []string{"you are now signed out", "use enter to select"}, none: geminiPrompt},
		{all: []string{"further action is required to use this service.", "verify your account"}, none: geminiPrompt},
		{all: []string{"waiting for verification...", "press enter when verification is complete"}, none: geminiPrompt},
		{all: []string{"error: account suspended", "change authentication"}, none: geminiPrompt},
		// Out of quota, whatever the reason given: "1. Keep trying" ...
		// "3. Stop", or "Stop - Abort request", last in its box.
		{none: geminiPrompt, re: regexp.MustCompile(`\n[2-4]\. stop(?: - abort request)?\n+[╰─╯]+$`)},
		{all: []string{"a potential loop was detected", "disable loop detection for this session"}, none: geminiPrompt},
		// At the start.
		{all: []string{"do you want to accept and load these policies?", "accept and load"}, none: geminiPrompt},
		{all: []string{"new agents discovered", "acknowledge and enable"}, none: geminiPrompt},
		{all: []string{"do you want to connect", "to gemini cli?", "no, don't ask again"}, none: geminiPrompt},
		{all: []string{"workspace trust has changed", "press 'r' to restart"}, none: geminiPrompt},
	},
	working: []screenRule{
		// "⠏ Thinking... (esc to cancel, 5s)".
		{re: regexp.MustCompile(`\(esc to cancel, \d+[hms]`)},
		// "✦  Working… (project)", and "⏲" once a command is long silent.
		// These alone tell while the user types into a command.
		{in: regionTitle, re: regexp.MustCompile(`^[✦⏲]`)},
	},
	idle: []screenRule{
		{re: regexp.MustCompile(`(?m)^[>*] +(?:type your message or\b|press 'i' for insert mode|press 'esc' for normal mode)`)},
	},
	otherwise: domain.AgentIdle,
}
