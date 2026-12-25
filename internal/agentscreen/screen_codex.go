package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var codexScreen = screenRules{
	blocked: []screenRule{
		// The approval overlay's footer.
		{all: []string{"press enter to confirm or esc to cancel"}},
		// "Would you like to run the following command?" and the
		// like, above "› 1. Yes, proceed (y)".
		{any: cancels, re: regexp.MustCompile(`(?s)(would you like|do you want) to .*?\?.*\n1\. yes\b`)},
		// Older versions: "Allow command?" and "Yes (y)".
		{all: []string{"allow command?", "yes (y)"}},
		{in: regionTitle, all: []string{"action required"}},
		// Before the first prompt. None has a footer in common with
		// the rest, and a small window cuts the choices off.
		{all: []string{"choose how you want to use codex", "sign in with"}},
		{all: []string{"trust this folder?", "your trust decision will be saved"}},
		// At the first start after its hooks changed.
		{all: []string{"hooks need review", "trust all and continue"}},
		// The same as "Trust this folder?", up to 0.150 at least.
		{all: []string{"do you trust the contents of this directory?", "1. yes, continue"}},
		// Questions, and forms of MCP servers: "tab to add notes | enter to
		// submit answer | esc to interrupt". The key can be another.
		{re: regexp.MustCompile(`(?m)(?:^|\| )\S+(?: enter)? to submit (?:answer|all)(?: \||$)`)},
		{all: []string{"submit with unanswered questions?", "1. proceed"}},
		{all: []string{"enter to submit |", "esc to cancel"}, re: regexp.MustCompile(`(?m)^field \d+/\d+`)},
		{all: []string{"implement this plan?", "1. yes, implement this plan"}, any: []string{"enter select · esc back", "press enter to confirm or esc to go back"}},
		// What an app or a server needs done in the browser.
		{all: []string{"in your browser, then return here.", "enter select · esc close"}},
		{all: []string{"waiting for verification…", "press esc to cancel this request"}},
		// Menus that open unasked.
		{all: []string{"approaching rate limits", "keep current model", "enter select · esc back"}},
		{all: []string{"1. update now", "skip until next version"}},
		{all: []string{"1. use session directory", "2. use current directory"}},
		{all: []string{"1. try new model", "2. use existing model"}},
	},
	working: []screenRule{
		// "• Working (5s • esc to interrupt)".
		{all: []string{"esc to interrupt"}},
		// With another key, "esc twice" in its Vim mode, or cut short as
		// "• Working (esc to stop)" and "(esc: stop)" in a narrow window.
		{re: regexp.MustCompile(`(?m)\(\d+[hms][^()\n]* • [^()\n]+ to interrupt\)`)},
		{re: regexp.MustCompile(`(?m)^(?:[•◦] )?\S[^()\n]* \((?:esc|⌃c|ctrl ?\+ ?c)(?: twice)?(?: to stop|: stop)\)`)},
		{in: regionTitle, re: regexp.MustCompile(`(?:^| )[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏](?: |$)`)},
	},
	idle: []screenRule{
		// "gpt-5 high · ~/project" below the prompt, which most
		// dialogs take the place of. The one that sets up this very line
		// shows it too.
		{re: regexp.MustCompile(`(?m)^\S+ (?:default|none|minimal|low|medium|high|xhigh|max)\b.* · [~/]`), none: []string{"esc cancel", "esc back"}},
	},
	// A narrow window or the user's own choice of that line leaves the idle
	// rule without its sign.
	otherwise: domain.AgentIdle,
}
