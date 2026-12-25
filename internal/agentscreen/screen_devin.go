package agentscreen

import "regexp"

// Devin's dialogs take the place of its prompt. [^─]*\z asks that nothing with
// a rule, as its prompt has, comes below, so an old or quoted dialog does not
// match.
var devinScreen = screenRules{
	blocked: []screenRule{
		// "❭ 1 Yes  (Approve once)", up to eight choices, and "↑↓ select ·
		// ↵ confirm · esc cancel".
		{re: regexp.MustCompile(`(?m)^(?:[❭·] )?1 yes\b[^─]*↵\s+confirm\s+·\s+esc\s+cancel[^─]*\z`)},
		// "Allow", "Bypass mode" and "Deny" above "↑↓ select · ←→ 1-4 scope
		// · e edit · ↵ confirm · esc cancel", since 3000.12.
		{all: []string{"allow", "deny"}, re: regexp.MustCompile(`←→\s+\S+\s+scope\s+·[^─]*↵\s+confirm\s+·\s+esc\s+cancel[^─]*\z`)},
		// Leaving plan mode: "Yes, implement plan and accept edits".
		{re: regexp.MustCompile(`(?m)^(?:[❭·] )?\d no, plan needs changes\b[^─]*esc\s+cancel[^─]*\z`)},
		// A question: "↑↓ navigate · ↵ select · ? help me out · esc cancel",
		// or with "switch question" when it has several.
		{re: regexp.MustCompile(`·\s+(?:\?\s+help\s+me\s+out|\S+\s+switch\s+question)\s+·[^─]*esc\s+cancel[^─]*\z`)},
		{all: []string{"do you trust the authors of this directory?"}, re: regexp.MustCompile(`(?m)^(?:[❭·] )?1 yes, trust\b[^─]*\z`)},
	},
	working: []screenRule{
		// "⣄ Running tools · 5m 52s (esc twice to interrupt)", "esc again"
		// after the first press, "esc to interrupt" in older versions.
		{re: regexp.MustCompile(`·\s+(?:\d+[hms]\s+)+\(esc\s+(?:(?:twice|again)\s+)?to\s+interrupt\b`)},
		// The prompt's placeholder, also without the hint above.
		{re: regexp.MustCompile(`(?m)^❭ (?:guide\s+devin\s+while\s+it\s+works|press\s+enter\s+to\s+send\s+queued\s+messages)\b[^─]*\n─`)},
	},
	idle: []screenRule{
		// "❭ Ask Devin to build features, fix bugs, or work on your code",
		// which the prompt says only at rest.
		{
			re:   regexp.MustCompile(`(?m)^❭ ask\s+devin\s+to\s+build\b[^─]*\n─[^─]*(?:─+[^─]*)?\z`),
			none: []string{"to interrupt", "esc cancel", "esc close", "esc back"},
		},
	},
}
