package agentscreen

import "regexp"

var lettaScreen = screenRules{
	blocked: []screenRule{
		// "[ ! ] Action Required | Name", whose mark blinks.
		{in: regionTitle, re: regexp.MustCompile(`^\[ [!.] \] action required\b`)},
		// "Run this command?", "Write to main.go?" and the like, over
		// "1. Yes" and "3. No, and tell Letta Code what to do
		// differently". The last says something else once text is typed.
		{re: regexp.MustCompile(`(?ms)^1\. yes$.*^(?:enter to select · esc to cancel|type reason · esc to cancel|enter to submit · esc to clear)$`)},
		// Under its questions.
		{re: regexp.MustCompile(`(?m)^enter to (?:select|toggle) · arrow to navigate · esc to cancel$`)},
		// "y approve · n deny · Esc cancel" for the trust of a folder.
		{all: []string{"trustworkspace"}, re: regexp.MustCompile(`(?m)^(?:←/→ \d+/\d+ · )?(?:y approve · )?n deny · esc cancel$`)},
		// First start and sign-in.
		{all: []string{"sign in with letta", "proceed locally"}, re: regexp.MustCompile(`(?m)^use ↑/↓ to navigate, enter to select$`)},
		{re: regexp.MustCompile(`(?m)^waiting for you to authorize in the browser\.\.\.\npress esc to cancel$`)},
	},
	working: []screenRule{
		{in: regionTitle, re: regexp.MustCompile(`^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏](?: |$)`)},
		// "⠶ Name is thinking… (esc to interrupt · 12s)", with a tip
		// below and then the prompt. Resizing leaves copies of it further up.
		{re: regexp.MustCompile(`… *\((?:esc to interrupt|interrupting)[^\n]*\n(?:└  tip: [^\n]*\n)?(?:[^\n]*\n){0,6}─+\n[>!]`)},
	},
	idle: []screenRule{
		// The prompt between its rules, over the names of agent and model.
		// Dialogs and menus take it away, a turn puts its line above.
		{
			none: []string{"(esc to interrupt", "(interrupting", "└  tip: ", "to edit queued message"},
			re:   regexp.MustCompile(`(?m)^─+\n>(?: +[^/@\s].*)?\n─+(?:\n.* · .*)\z`),
		},
	},
}
