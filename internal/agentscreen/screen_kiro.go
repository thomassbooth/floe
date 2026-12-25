package agentscreen

import "regexp"

// kiroScreen covers the screens of Kiro CLI, and those of its predecessor
// Amazon Q Developer CLI, which its theme "classic" imitates.
var kiroScreen = screenRules{
	blocked: []screenRule{
		// "shell requires approval" over the choices, with "esc to close ·
		// ↑↓ to navigate · ↵ to select · Tab to edit" at the foot.
		{re: regexp.MustCompile(`(?ms)\brequires approval(?: · (?:trust options|modify request))?$.*^(?:esc|\S+) to (?:close|go back|approval list)\b`)},
		// The scope of a trust: "Scope: [session] workspace user (s to
		// cycle scope)".
		{re: regexp.MustCompile(`(?m)^scope: .*\(s to cycle scope\)$`)},
		// Its plainer interface: "[y] allow once · [n] deny", then "[tab]
		// add note · [esc] interrupt".
		{re: regexp.MustCompile(`(?ms)^\[y\] allow once · \[n\] deny\b.*^\[tab\] (?:add|edit) note\b`)},
		// "Allow this action? Use 't' to trust (always allow) this tool for
		// the session. [y/n/t]:" and an empty prompt.
		{all: []string{"allow this action?"}, re: regexp.MustCompile(`\[[a-z](?:/[a-z])+\]:(?:\n>?)?\z`)},
		// Under its questions and plans.
		{re: regexp.MustCompile(`(?m)^\S+ to (?:cancel|go back) · \S+ to navigate · (?:space to toggle · )?\S+ to submit\b`)},
		// "Trust this workspace?"
		{re: regexp.MustCompile(`(?m)^trust, continue\ndon't trust, \S+$`)},
		// Sign-in, before the rest starts.
		{re: regexp.MustCompile(`(?m)^\? select login method\b`)},
		{re: regexp.MustCompile(`(?m)^confirm the following code in the browser\ncode: [^\n]*(?:\n[^\n]*){0,2}\z`)},
	},
	working: []screenRule{
		// "◐ kiro: Fix the test".
		{in: regionTitle, re: regexp.MustCompile(`^[◐◓◑◒] kiro: `)},
		// In the empty prompt: "Kiro is working · 12s · Type to steer ·
		// ctrl+s to queue".
		{re: regexp.MustCompile(`(?m)^(?:\S{1,2} )?kiro is working(?: · \d+[hms][\dhms ]*)? · type to (?:steer|queue)\b`)},
		{re: regexp.MustCompile(`(?m)^(?:\S{1,2} )?goal active: .* · iteration \d+/\d+ · `)},
		{in: regionLastRow, re: regexp.MustCompile(`^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] thinking\.\.\.$`)},
	},
	idle: []screenRule{
		// What the empty prompt says, with a few rows of status below. The
		// classic theme shows nothing that says it rests.
		{
			none: []string{"esc to ", " to navigate", "kiro is working"},
			re:   regexp.MustCompile(`(?m)^(?:\S{1,2} )?ask a question,? or describe a task (?:↵|·)[^\n]*(?:\n[^\n]*){0,4}\z`),
		},
	},
}
