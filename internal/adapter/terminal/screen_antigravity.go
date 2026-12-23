package terminal

import "regexp"

// Antigravity's dialogs take the place of its prompt box. [^─]*\z asks that no
// rule, as the box has, comes below, so an old or quoted dialog does not match.
var antigravityScreen = screenRules{
	blocked: []screenRule{
		// "↑/↓ Navigate · tab Amend · ctrl+g edit/expand command", under
		// "Run this command?" and the like.
		{re: regexp.MustCompile(`(?m)^↑/↓ navigate\s+·\s+tab\s+amend\b[^─]*\z`)},
		// Its choices: "1. Yes", "2. Yes, and always allow in this
		// conversation ...", "3. ... (Persist to settings.json)", "4. No".
		{re: regexp.MustCompile(`(?m)^(?:> )?1\. yes\b[^─]*^(?:> )?2\. yes, and always allow\b[^─]*^(?:> )?\d\. no\b[^─]*\z`)},
		// A question: "↑/↓ Navigate · enter Select · esc Skip".
		{re: regexp.MustCompile(`(?m)^↑/↓ navigate\s+·[^─]*·\s+esc\s+skip\b[^─]*\z`)},
		// "Do you trust the contents of this project?"
		{re: regexp.MustCompile(`(?m)^(?:> )?yes, i trust this folder$[^─]*^↑/↓ navigate\s+·\s+enter\s+confirm\b[^─]*\z`)},
		// A subagent's: "self needs approval for Bash" and "ctrl+k approve ·
		// alt+j manage", with the prompt still there.
		{re: regexp.MustCompile(`(?m)^\S[^\n]* needs approval for [^\n]+\n[^>]*^ctrl\+k approve · alt\+j manage$`)},
		{all: []string{"select login method:", "1. google oauth", "use arrow keys to navigate, enter to select"}},
	},
	working: []screenRule{
		// The footer below the prompt box, "? for shortcuts" at rest.
		{re: regexp.MustCompile(`(?m)^─[^\n]*\nesc to cancel\b`)},
		// "⣾ Running command... 18s". Some versions show no hint, and the
		// spinner can stand by a summary of the agent's thoughts.
		{re: regexp.MustCompile(`(?m)^[\x{2801}-\x{28FF}]{1,2}\s+[^\s\x{2800}-\x{28FF}]`)},
	},
	idle: []screenRule{
		// "? for shortcuts" below the prompt box.
		{
			re:   regexp.MustCompile(`(?m)^─[^\n]*\n>[^─]*\n─[^\n]*\n\? for shortcuts\b[^─]*\z`),
			none: []string{"↑/↓ navigate", "esc to cancel", "esc close", "esc back", "alt+j manage"},
		},
	},
}
