package terminal

import "regexp"

// qoderPrompt is what Qoder CLI shows at its prompt only, which every dialog
// takes the place of. With one on screen, a dialog's words are only quoted.
var qoderPrompt = []string{"type your message or @path/to/file", "type your shell command", "' for normal mode.", "' for insert mode."}

// qoderDialog is what the footers of its dialogs and menus say.
var qoderDialog = []string{"esc close", "esc back", "esc cancel", "esc go back", "↑↓ navigate", "↑/↓ navigate"}

// qoderScreen is for Qoder CLI in English. In Chinese, only the title tells.
var qoderScreen = screenRules{
	blocked: []screenRule{
		// "▲ Fix the parser | Action Required" while a tool or a question waits.
		{in: regionTitle, re: regexp.MustCompile(`^▲ .*\| action required`)},
		// Below what a tool wants to do. The two swap places when no is the
		// answer it suggests, and then have no numbers.
		{all: []string{"reject and type something"}, none: qoderPrompt, re: regexp.MustCompile(`(?m)^(?:\d\. )?no$`)},
		// Auto mode after several denials, and a call it keeps repeating.
		{all: []string{"do you want to proceed?", "deny this action."}, none: qoderPrompt},
		{all: []string{"continue once", "deny this repeated call and stop"}, none: qoderPrompt},
		// Any consent, last on its screen.
		{none: qoderPrompt, re: regexp.MustCompile(`\n1\. yes\n2\. no\n+↑↓ navigate · enter select$`)},
		// Leaving plan mode, with the ways to go on, or without a plan.
		{none: qoderPrompt, re: regexp.MustCompile(`(?m)^\d\. reject plan$`)},
		{all: []string{"switch to yolo mode?", "no, go back"}, none: qoderPrompt},
		{all: []string{"yes, exit plan mode", "no, stay in plan mode"}, none: qoderPrompt},
		// A question for the user, whose last choice this is, and the review of
		// several answers.
		{all: []string{"esc cancel"}, none: qoderPrompt, re: regexp.MustCompile(`(?m)^(?:\d+\. )?chat about this$`)},
		{all: []string{"ready to submit your answers?", "submit answers"}, none: qoderPrompt},
		// Trusting a folder, and what it brings along.
		{all: []string{"trust folder", "don't trust and exit"}, none: qoderPrompt},
		{all: []string{"always approve all project mcp servers"}, any: []string{"reject this server", "reject all listed servers"}, none: qoderPrompt},
		{all: []string{"outside the project", "always allow for this project"}, none: qoderPrompt},
		{all: []string{"another session sent this one a message", "deliver it to this session"}, none: qoderPrompt},
		// Signing in.
		{all: []string{"sign in to continue", "exit the application"}, none: qoderPrompt},
		{all: []string{"sign in again", "change authentication"}, none: qoderPrompt},
		{all: []string{"how would you like to authenticate for this project?"}, none: qoderPrompt, re: regexp.MustCompile(`(?m)^(?:\d\. )?login with .*\(browser\)$`)},
		{all: []string{"in your browser to sign in:", "waiting for authorization..."}, none: qoderPrompt},
		{all: []string{"personal access token (pat).", "you can generate a pat at"}, none: qoderPrompt},
		// The usage limit, or a model that will not answer.
		{all: []string{"usage limit"}, any: []string{"keep trying", "switch to"}, none: qoderPrompt, re: regexp.MustCompile(`(?m)^\d\. stop$`)},
	},
	working: []screenRule{
		{in: regionTitle, re: regexp.MustCompile(`^✦ .*\| working`)},
		// "⠏ Thinking... (esc to cancel, 5s)", in two rows when narrow.
		{re: regexp.MustCompile(`\(esc to cancel, \d+[hms]`)},
		// Its other spinners, such as for hooks and for compacting.
		{none: qoderDialog, re: regexp.MustCompile(`(?m)^[\x{2801}-\x{28FF}] \S`)},
	},
	idle: []screenRule{
		{none: qoderDialog, re: regexp.MustCompile(`(?m)^[>*] +(?:type your message or @path/to/file|press '.+' for (?:normal|insert) mode\.)`)},
		// Beside the status, also when the prompt suggests what to ask next.
		{none: qoderDialog, re: regexp.MustCompile(`(?m)(?:^|\s)\? for shortcuts$`)},
	},
}
