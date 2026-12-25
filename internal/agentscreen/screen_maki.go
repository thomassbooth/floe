package agentscreen

import "regexp"

// There is no idle rule: Maki keeps drawing its prompt and status bar below
// the model picker and its other menus, which on a tall screen are above the
// rows that rules see.
var makiScreen = screenRules{
	blocked: []screenRule{
		// "╭ Permission Required ───╮" in place of the prompt, with "y Allow"
		// and more below, or the step after it.
		{re: regexp.MustCompile(`(?m)^╭ permission required ─`), any: []string{"y allow a ", "enter / y confirm ", "enter deny esc cancel"}},
		// The same with so many commands that its title is out of sight.
		{all: []string{"y allow a ", "n deny d deny"}, re: regexp.MustCompile(`(?m)^y allow +a `)},
		// Its question tool, with its keys in the bottom border:
		// "╰─── Enter submit Tab next Esc dismiss ╯".
		{re: regexp.MustCompile(`(?m)^╰─* enter (?:submit|toggle)\b.* esc (?:dismiss|cancel)(?: alt\+q hide)? ╯$`)},
		// "╭ Plan complete ───╮" above "Implement plan" and the like.
		{re: regexp.MustCompile(`(?m)^╭ plan complete ─`), any: []string{"space toggle parallel", "implement plan"}},
		// Trusting a folder, before the rest is drawn.
		{all: []string{"t/y trust", "n not now", "enter confirm"}},
		// Whether to apply "Package Changes".
		{all: []string{"enter / y apply", "esc / n decline"}},
	},
	working: []screenRule{
		// The status bar, "⠹ [BUILD]", has a second spinner while an old
		// session is read.
		{in: regionLastRow, re: regexp.MustCompile(`^(?:[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] ){1,2}\[(?:build|plan|bash)\]`)},
		// The empty prompt meanwhile, for when a narrow window hides that.
		{re: regexp.MustCompile(`(?m)^queue another prompt\.\.\.\n─+$`)},
	},
}
