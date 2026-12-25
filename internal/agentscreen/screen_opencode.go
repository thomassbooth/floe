package agentscreen

import (
	"regexp"
	"slices"
)

var openCodeScreen = screenRules{
	blocked: slices.Concat(openCodeAsks, []screenRule{
		{all: []string{"△ session location unavailable", "enter confirm"}},
	}),
	working: openCodeWorks,
	idle: []screenRule{
		// The bottom edge of the prompt's box, which every dialog that opens by
		// itself takes the place of. A menu the user opens leaves it in sight and
		// says "esc" beside its title, but in a tall window that is above the
		// rows that rules see.
		{re: regexp.MustCompile(`(?m)^╹▀{5,}`), none: []string{" esc "}},
	},
}

// openCodeAsks and openCodeWorks also fit Kilo Code, a fork of OpenCode.
// Text in a sidebar can follow on the same row, so no pattern ends at the end
// of one.
var (
	openCodeAsks = []screenRule{
		{all: []string{"△ permission required"}},
		// The footer below "Allow once  Allow always  Reject", also of the
		// question that follows "Allow always". A dialog made to fill the window
		// has its title out of sight.
		{re: regexp.MustCompile(`⇆ select +enter confirm`)},
		{all: []string{"△ reject permission", "enter confirm", "esc cancel"}},
		// The footer of a question, "↑↓ select  enter submit  esc dismiss",
		// which names other actions by the kind of question.
		{re: regexp.MustCompile(`enter (?:submit|toggle|confirm|choose|save|done|edit|continue|i finished|open link) +(?:tab next +|c copy +)?esc (?:dismiss|close)`)},
		// Signing in, which opens by itself while there is no provider.
		{re: regexp.MustCompile(`connect (?:a provider|an integration) +esc\b`)},
		{all: []string{"waiting for authorization"}, any: []string{"c copy", "copy c", "copy link"}},
	}
	openCodeWorks = []screenRule{
		{all: []string{"esc interrupt"}},
		{all: []string{"esc again to interrupt"}},
		{all: []string{"esc to interrupt"}},
	}
)
