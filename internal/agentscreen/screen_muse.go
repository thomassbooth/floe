package agentscreen

import "regexp"

// There is no idle rule: it is not known whether Muse Code hides its prompt,
// "⟩", while one of its menus is open.
var museScreen = screenRules{
	blocked: []screenRule{
		// An approval, for a whole command or for one stage of it.
		{
			re:  regexp.MustCompile(`(?m)^\W*would\s+you\s+like\s+to\s+(?:run\s+the\s+following\s+command|allow\s+this\s+(?:network\s+access|file\s+access|tool\s+action|memory\s+write))\?`),
			any: []string{"yes, proceed", "allow this stage once", "abort the entire command", "allow once"},
		},
		// A question's footer: "Enter to select · ↑/↓ to move · Tab for an
		// optional note · Esc to interrupt".
		{all: []string{"tab for an optional note", "esc to interrupt"}},
		{all: []string{"do you trust this workspace?", "trust and continue"}},
		{all: []string{"use up/down or 1/2, then enter. esc quits."}},
		// Signing in: how, and then with a code.
		{all: []string{"log in with browser", "set an api key", "enter to choose"}},
		{all: []string{"sign in at this page:", "waiting for approval…"}},
		// Whether to hear from another session or machine.
		{all: []string{"allow once", "enter to confirm", "esc to reject"}},
	},
	working: []screenRule{
		// "◆ Working (12s · esc to interrupt)".
		{all: []string{"esc to interrupt"}},
	},
}
