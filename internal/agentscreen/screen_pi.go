package agentscreen

import "regexp"

// piScreen. Pi asks for no permission by itself, but its extensions ask in
// its own dialogs, which take the prompt's place.
var piScreen = screenRules{
	blocked: []screenRule{
		// The footers of the dialogs that extensions open, one to choose and
		// two to type. The first is also under "Trust project folder?".
		{all: []string{"↑↓ navigate enter select escape/ctrl+c cancel"}},
		{all: []string{"enter submit escape/ctrl+c cancel"}},
		{all: []string{"enter submit", "newline escape/ctrl+c cancel"}},
		// At its very first start.
		{all: []string{"↑↓ navigate enter finish escape/ctrl+c skip setup"}},
		// Signing in, in every step.
		{all: []string{"(escape/ctrl+c to cancel"}},
	},
	working: []screenRule{
		// In the line above the prompt, "── ⠋ Working ────", which a narrow
		// window leaves only the spinner of.
		{re: regexp.MustCompile(`(?m)^─{1,3} ?[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏][ ─]`)},
		// On a row of its own before version 1, and with some extensions.
		{re: regexp.MustCompile(`(?m)^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] working\b`)},
		// "⠋ Retrying (1/3) in 2s... (escape to cancel)", and the like for
		// compacting and for a command that the user runs.
		{re: regexp.MustCompile(`(?m)^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] [^\n]*\(escape to (?:cancel|interrupt)\)`)},
	},
	idle: []screenRule{
		// An empty prompt is two lines with nothing between them, above the
		// directory and "12.3%/200k (auto)  model". Menus and dialogs take its
		// place and are never empty.
		{re: regexp.MustCompile(`(?m)^─{5,}\n─{5,}\n[^─\n][^\n]*\n[^\n]*(?:\d%|\?)/\d`)},
	},
}
