package agentscreen

import "regexp"

// copilotPrompt is what GitHub Copilot CLI shows at its prompt only, at rest or
// working, which every dialog takes the place of. With one on screen, a
// dialog's words are only quoted.
var copilotPrompt = []string{"/ commands", "for issues/prs", "@ files/sessions", "esc interrupt", "ctrl+c interrupt"}

// copilotDialog is what the footers of its dialogs and menus say.
var copilotDialog = []string{"esc to cancel", "esc cancel", "esc close", "esc back", "enter to select", "enter select", "to navigate", "↑/↓ navigate"}

// copilotScreen is for GitHub Copilot CLI, whose title names the session only.
var copilotScreen = screenRules{
	blocked: []screenRule{
		// Whatever a tool wants: "Do you want to run this command?", choices,
		// "↑/↓ to navigate · enter to select · esc to cancel".
		{none: copilotPrompt, re: regexp.MustCompile(`(?s)(?:^|\n)do you want to [^?]+\?.*\benter (?:to )?select\b.*\besc (?:to )?cancel\b`)},
		// The last choice of the same, when what it wants is a long read.
		{any: []string{"and tell copilot what to do differently", "no, and tell copilot why..."}, all: []string{"esc to cancel"}, none: copilotPrompt},
		// A plan, whose choices may leave no room for its title.
		{all: []string{"esc to cancel"}, any: []string{"plan ready for review", "exit to interactive execution mode without running the plan", "accept plan and continue in"}, none: copilotPrompt},
		// A question for the user, with choices and without, and a form.
		{all: []string{"↑/↓ to select", "enter to confirm", "esc to cancel"}, none: copilotPrompt},
		{all: []string{"enter to add new line", "to submit", "esc to cancel"}, none: copilotPrompt},
		{all: []string{"enter accept", "ctrl+d decline"}, none: copilotPrompt},
		{all: []string{"wants you to visit", "enter open", "esc cancel"}, none: copilotPrompt},
		// What a running command asks, such as sudo for a password.
		{all: []string{"enter to submit", "esc to cancel"}, any: []string{"needs a password", "needs your input"}, none: copilotPrompt},
		{all: []string{"needs confirmation", "enter to select", "esc to cancel"}, none: copilotPrompt},
		// Extensions, and the credits that autopilot may use.
		{all: []string{"enter to select", "esc to cancel"}, none: copilotPrompt, re: regexp.MustCompile(`(?m)^(?:launch extension ".*"\?|extension ".*" wants to read )`)},
		{all: []string{"autopilot credit limit reached", "esc leave paused"}, none: copilotPrompt},
		// Trusting a folder, and what else it asks at the start.
		{all: []string{"do you trust the files in this folder?", "esc to cancel"}, none: copilotPrompt},
		{all: []string{"session in use", "resume anyway", "esc to cancel"}, none: copilotPrompt},
		{all: []string{"yes, sign up for copilot free", "esc to cancel"}, none: copilotPrompt},
		// Signing in. The first is above its prompt, which cannot be used yet.
		{re: regexp.MustCompile(`(?m)^please use /login to sign in to use copilot$`)},
		{none: copilotPrompt, re: regexp.MustCompile(`(?m)^(?:what account do you want to log into\?|how do you want to sign in\?|which microsoft account do you want to use\?)$`)},
		{all: []string{"waiting for authorization"}, any: []string{"enter one-time code:", "opening your browser to sign in."}, none: copilotPrompt},
	},
	working: []screenRule{
		// "◉ Reading the config · 1.2 KiB esc interrupt · ctrl+q enqueue". While
		// something is typed the key is ctrl+c, and esc clears it instead.
		{re: regexp.MustCompile(`\b(?:esc|ctrl\+c) (?:again to )?(?:interrupt|stop agents|edit prompt)\b`)},
		{re: regexp.MustCompile(`(?m)^(?:[∙∘◉◎○●] )?\S.* esc clear input(?: · .*)?$`)},
		// "◉ Thinking (Esc to cancel · 1.2 KiB)", formerly.
		{re: regexp.MustCompile(`\S \(esc to cancel(?: · [\d.]+ [a-z]+)?\)`)},
		{re: regexp.MustCompile(`(?m)^(?:[∙∘◉◎○●] )?(?:cancelling|resuming session…)$`)},
	},
	idle: []screenRule{
		// The footer, only while nothing is typed: "/ commands · ? help".
		{none: copilotDialog, re: regexp.MustCompile(`(?:^|\n|· )/ commands · \? help\b`)},
		// What the prompt said formerly.
		{none: copilotDialog, re: regexp.MustCompile(`(?m)^type @ to mention files, # for issues/prs\b`)},
	},
}
