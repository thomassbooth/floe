package agentscreen

import "regexp"

// Droid's dialogs take the place of its prompt box. [^╭]*\z asks that no box
// opens further down, so an answer that quotes a dialog does not match.
var droidScreen = screenRules{
	blocked: []screenRule{
		// "> 1. Trust this folder", "2. Exit without trusting" and "Enter
		// to confirm · Esc to exit". The question above can be out of reach.
		{re: regexp.MustCompile(`(?m)^(?:> )?1\. trust this folder\n(?:> )?2\. exit without trusting\nenter to confirm\b[^╭]*\z`)},
		// "Yes, allow" to "No, cancel" in a box, above "↑↓ navigate   Enter
		// select   Esc cancel". Older versions: "Enter to select".
		{re: regexp.MustCompile(`(?m)^(?:> )?(?:\d\. )?no, cancel$[^╭]*\benter\s+(?:to\s+)?select\b[^╭]*\besc\s+(?:to\s+)?cancel\b[^╭]*\z`)},
		// The choice that approves a plan.
		{re: regexp.MustCompile(`(?m)^(?:> )?(?:\d\. )?(?:yes, )?proceed with implementation\b[^╭]*\benter\s+(?:to\s+)?select\b[^╭]*\besc\s+(?:to\s+)?cancel\b[^╭]*\z`)},
		// A question: "Space/Enter/1–9 Select • ESC stop agent", or "Enter
		// submit   ⇧Tab edit   Esc stop Droid" since 1.25.
		{re: regexp.MustCompile(`\b(?:select|submit)\b[^╭]*\besc\s+stop\s+(?:agent|droid)\b[^╭]*\z`)},
	},
	working: []screenRule{
		// "⢰ Thinking...  (Press ESC to stop)", or "(Please wait)".
		{re: regexp.MustCompile(`(?m)^[\x{2800}-\x{28FF}]+\s+\S[^(]*\((?:press\s+esc\s+to\s+stop|please\s+wait)\)`)},
	},
	idle: []screenRule{
		// "Auto (High) · allow all commands" above an empty prompt box. While
		// it works the box says "Enter to steer".
		{
			re:   regexp.MustCompile(`(?m)^auto \([a-z]+\)[^╭]*\n╭[^\n]*\n>\n╰[^╭]*\z`),
			none: []string{"navigate", "enter select", "enter to select", "enter to confirm", "esc to cancel", "esc to close", "esc cancel", "esc close", "please wait"},
		},
	},
}
