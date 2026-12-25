package agentscreen

import "regexp"

// ompScreen goes by the title first, "π ! project", where the sign says what
// OMP does. The title can be turned off or replaced by an extension, and
// versions before 17 have no sign in it.
//
// There is no idle rule. "π > project" also stands while a menu that the user
// opened is in the prompt's place, and the prompt looks the same at work.
var ompScreen = screenRules{
	blocked: []screenRule{
		{in: regionTitle, re: regexp.MustCompile(`^(?:\S+ )?π !(?: |$)`)},
		// The footer of a question or an approval, "↑/↓ navigate  ⏎ select  ⎋
		// cancel", or with the names of the keys. Menus set theirs apart by dots.
		{re: regexp.MustCompile(`\S navigate {2}\S+ (?:select|toggle) {2}(?:[^\n]* {2})?\S+ cancel\b`)},
		// The footer of an approval since version 19.
		{re: regexp.MustCompile(`\S approve · \S+ deny\b`)},
		// The same in a narrow window, which cuts its end, and with a message begun.
		{re: regexp.MustCompile(`(?m)^\S+ choose · \S+ select · \S+ approve ·`)},
		{re: regexp.MustCompile(`(?m)^\S+ deny and send ·`)},
		// The form that OMP asks its questions with. Answered, it reads "? Ask".
		{re: regexp.MustCompile(`(?m)^╭─ ask (?:· \d+ of \d+[^\n]* |\(\d+s\) )?─`)},
		// The sign in the status row while it waits, for a form too tall to see all of.
		{re: regexp.MustCompile(`(?m)^[❓\x{F059}] \d+[smh] `)},
		// A finished plan.
		{all: []string{"approve and execute", "approve and compact context", "refine plan"}},
		// Since version 19 the last of those is there only with something to refine.
		{all: []string{"plan mode - next step", "approve and execute"}},
		// Signing in.
		{re: regexp.MustCompile(`\(\S+ to cancel, \S+ to submit\)`)},
	},
	working: []screenRule{
		// Any style of spinner, or ":" where the title is kept still. With the
		// signs turned off the title is "π: project". The "-" of one style is left
		// out, as in Pi's own title it is no spinner.
		{in: regionTitle, re: regexp.MustCompile(`^(?:\S+ )?π [\x{2800}-\x{28FF}○◔◑◕●:\\|/](?: |$)`)},
		// "⎋ Working…", with the key in place of a spinner.
		{re: regexp.MustCompile(`(?m)^(?:⎋|esc|[\x{2800}-\x{28FF}]) working…`)},
		// "⠋ Reading the tests… ⟨esc⟩" before version 19.
		{re: regexp.MustCompile(`(?m)^\S+ [^\n]*… ?[⟦⟨\[]esc[⟧⟩\]]`)},
		{re: regexp.MustCompile(`(?m)^\S+ (?:retrying \(\d+/\d+\) in|(?:auto-)?compacting)\b[^\n]* to cancel\)`)},
	},
}
