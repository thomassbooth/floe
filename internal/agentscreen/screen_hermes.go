package agentscreen

import "regexp"

// hermesScreen covers both faces of Hermes: its prompt_toolkit program, with
// the layouts "modern" and "classic", and "hermes --tui". Their words follow the
// user's language; these are the English ones, and the titles of the second.
var hermesScreen = screenRules{
	blocked: []screenRule{
		// "⚠ Fix the test · hermes-5 · ~/project" of hermes --tui, for an
		// approval, a question or a password.
		{in: regionTitle, re: regexp.MustCompile(`^⚠\x{fe0f}?(?: |$)`)},
		// The row under a panel, with the seconds that are left: "↑/↓ to
		// select, Enter to confirm  (42s)". Questions say "to lock".
		{re: regexp.MustCompile(`(?m)^(?:type 1/2/3, or )?↑/↓ to select, enter to (?:confirm|lock)\b`)},
		{re: regexp.MustCompile(`(?m)^(?:password|secret) hidden · enter to skip\b`)},
		{re: regexp.MustCompile(`(?m)^shown as you type · enter to continue\b`)},
		{re: regexp.MustCompile(`(?m)^type your answer and press enter(?:  \(\d+s\))?$`)},
		// Connecting a service.
		{re: regexp.MustCompile(`(?m)^(?:type the value, enter for next field · ↑/↓ move|enter to open in browser) · esc cancel`)},
		// A small window has no room for that row.
		{all: []string{"dangerous command"}, re: regexp.MustCompile(`(?ms)^1\. allow once$.*^[2-5]\. deny$`)},
		// hermes --tui: "↑/↓ select · Enter confirm · 1-4 quick pick ·
		// Esc/Ctrl+C deny", and for a question "0/1 answered · ...".
		{re: regexp.MustCompile(`(?m)^↑/↓ select · (?:enter confirm · (?:1-\d quick pick|y/n quick)|space/1-\d toggle job)`)},
		{re: regexp.MustCompile(`(?m)^\d+/\d+ answered · (?:↑/↓ select|space toggle|enter (?:confirm|lock))`)},
		{re: regexp.MustCompile(`(?m)^type what hermes should do instead · enter deny and send`)},
		{re: regexp.MustCompile(`(?m)^🔐 sudo password required\n>`)},
	},
	working: []screenRule{
		{in: regionTitle, re: regexp.MustCompile(`^⏳\x{fe0f}?(?: |$)`)},
		// "── ⠹ Running tests · 14s ───────" above the modern prompt.
		{re: regexp.MustCompile(`(?m)^── [⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] `)},
		// "enter interrupt · tab queue · ctrl+c stop" at its foot.
		{in: regionLastRow, re: regexp.MustCompile(`\benter (?:interrupt|steer|queue) · (?:tab queue · )?ctrl\+c stop$`)},
		// In the empty prompt of the classic layout, or that of hermes
		// --tui.
		{all: []string{"msg=interrupt · /queue · /bg · /steer"}},
		{re: regexp.MustCompile(`(?m)(?:^| )ctrl\+c to interrupt…$`)},
		{re: regexp.MustCompile(`(?m)^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] command in progress · `)},
	},
	idle: []screenRule{
		// The modern prompt between its rules, with "/ commands · @ files
		// · ! shell" below, which dialogs, menus and turns take away. The
		// classic layout shows nothing that says it rests.
		{re: regexp.MustCompile(`(?m)^─+(?: .* ─)?\n(?:[^/@─\n].*)?\n─+\n.*/ commands · @ files · ! shell\z`)},
		// hermes --tui: "─ ready │ hermes-5 │ 12k/200k" right above the
		// prompt, which is gone while anything else is open.
		{re: regexp.MustCompile(`(?m)^─ ready │ .*\n(?:[^/@?!╭┌╔─\n].*)?\z`)},
	},
}
