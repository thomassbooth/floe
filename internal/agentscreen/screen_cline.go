package agentscreen

import "regexp"

// clinePrompt is the empty prompt's placeholder in a conversation, which a
// question takes the place of. With it on screen, a question is only quoted.
var clinePrompt = []string{"ask anything...", "plan something..."}

// clineScreen leaves otherwise unset: a conversation looks the same at rest as
// while its model prepares a tool call, which shows no spinner.
var clineScreen = screenRules{
	blocked: []screenRule{
		// "Cline needs permission", "Approve tool call?" and the buttons
		// "[y] Approve  [n] Deny".
		{none: clinePrompt, re: regexp.MustCompile(`(?m)^\[y\] approve +\[n\] deny$`)},
		// "Cline is asking a question", above its choices, of which the last
		// is "Type a response...". A long question pushes the title off.
		{none: clinePrompt, re: regexp.MustCompile(`(?m)^cline is asking a question$`)},
		{all: []string{"auto-approve all"}, none: clinePrompt, re: regexp.MustCompile(`(?m)^(?:> +)?type a response(?:\.\.\.| first\.\.\.)$`)},
		// Earlier in 3.x, a question's footer: "↑/↓ navigate, Enter to
		// select, 1-3 to pick".
		{re: regexp.MustCompile(`enter to select,\s1-\d+ to pick`)},
		// 2.x: "Approve (1)   Reject (2)", and "(1-3 or type)" at the prompt.
		{re: regexp.MustCompile(`(?m)^(?:approve|save|run command) \(1\) +reject \(2\)$`)},
		{re: regexp.MustCompile(`(?m)^proceed anyways \(1\) +start new task \(2\)$`)},
		{all: []string{"/ for commands"}, re: regexp.MustCompile(`(?m)^\(1-\d+ or type\)`)},
		// At the start. An answer leaves only the question and the choice.
		{all: []string{"do you trust the files in this folder?", "yes, i trust this folder", "no, exit"}},
		// Signing in, and every other step of the first start.
		{any: []string{
			"enter to select, ctrl+c to exit",
			"enter to select, esc to go back, ctrl+c to exit",
			"enter to save, esc to go back, ctrl+c to exit",
			"r to recheck, esc to go back, ctrl+c to exit",
			"esc to go back to model selection, ctrl+c to exit",
			"esc to cancel, ctrl+c to exit",
		}, none: clinePrompt},
		// Dialogs that open by themselves.
		{any: []string{
			"press enter to update and restart, esc to dismiss",
			"press enter to update now, esc to keep the hub running",
			"press enter to choose another provider, any other key to close",
			"press enter to open, any other key to close",
		}},
	},
	working: []screenRule{
		// "⠋ Thinking... (esc to cancel)", then the spinner before the text or
		// the tool call that comes in.
		{re: regexp.MustCompile(`(?m)^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] +\S`)},
		// Above prompts that wait in line.
		{all: []string{"↑/↓ navigate", "tab edit, esc cancels turn"}},
		// 2.x: "⠋ Acting... (5s · esc to interrupt)".
		{re: regexp.MustCompile(`\d+s · esc to interrupt\)`)},
	},
	idle: []screenRule{
		// The first screen, which the first prompt takes away.
		{
			all:  []string{"use / for slash commands, @ for file mentions, ctrl+p for menu", "(shift+tab)"},
			none: []string{"esc to", "/esc", "enter to", "any key", "any other key", "switch tabs"},
			re:   regexp.MustCompile(`(?m)^(?:what can i do for you\?|plan something\.\.\.)\n[^\n]*─`),
		},
	},
}
