package terminal

import (
	"regexp"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// How to read the screens of the harnesses in internal/harness. One that the
// generic rules fit needs no entry in agentScreens.
// ARCHITECTURE.md lists where the strings came from.
//
// Rules see the screen's bottom rows in lower case, with borders and
// selection marks trimmed from each row ("│ ❯ 1. Yes │" reads "1. yes").
// all and any see the rows joined on one line, so wrapped sentences match;
// re sees one line per row.

// agentEnv names an agent floe cannot recognise by its program, such as one
// started by a wrapper: FLOE_AGENT=claude.
const agentEnv = "FLOE_AGENT"

// region is the part of what a pane shows that a rule looks at.
type region int

const (
	// regionBottom is the last non-empty rows of the screen.
	regionBottom region = iota
	// regionLastRow is the last non-empty row alone, for agents that print a
	// line at a time and leave old questions on screen.
	regionLastRow
	regionTitle
	// regionBarred is the block that ends the screen with a bar along its left,
	// "┃", and has nothing below it.
	regionBarred
)

// screenRule matches when its region holds every string in all and one in
// any (if set), the bottom rows hold nothing in none, and re matches.
type screenRule struct {
	in   region
	all  []string
	any  []string
	none []string
	re   *regexp.Regexp
}

// screenRules are checked blocked, working, idle, then fall back to
// otherwise. Unset, that says the screen tells nothing, which is right for every
// agent whose idle rules are known to match whenever it rests. Blocked rules must be strict: scripts prompt
// idle agents, so a question mistaken for idle could get answered by a
// prompt. Idle rules must be strict too, since a matched state can override
// what the agent reported, so one matching a question hides that it needs
// someone.
type screenRules struct {
	blocked, working, idle []screenRule
	otherwise              domain.AgentState
	// seen is set once the rules were checked against the program as it ran, and
	// not only its source or documentation. Only then does a match outrank what
	// the agent says itself. It takes captured screens in seenScreens, in
	// harness_test.go.
	seen bool
}

// Patterns several agents share.
var (
	// yesFirst is a menu whose first choice is yes: "❯ 1. Yes".
	yesFirst = regexp.MustCompile(`(?m)^1\. yes\b`)
	// cancels marks a dismissable prompt. Requiring it keeps an agent's own
	// answer that asks a question and lists "1. Yes" from counting.
	cancels = []string{"(esc)", "esc to cancel"}
	// brailleSpinner starts the title of a working Claude Code (up to
	// 2.1.227), Amp or Codex.
	brailleSpinner = regexp.MustCompile(`^[\x{2800}-\x{28FF}] `)
	// claudeSign starts Claude Code's title: a star at rest, or its spinner.
	claudeSign = regexp.MustCompile(`^[✳\x{2800}-\x{28FF}\x{25D0}-\x{25D3}]$`)
	// codexID is a conversation's ID in Codex's title, which cuts it short.
	codexID = regexp.MustCompile(`^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{5}(?:[0-9a-f]{7}|\.\.\.)$`)
	// codexAsks takes the spinner's place, and blinks.
	codexAsks = regexp.MustCompile(`^\[ [!.] \] Action Required$`)
	// claudeDialogs are footers and prompts of Claude Code's dialogs, known
	// or not. Its title says idle while it asks, so its idle rule must see
	// none of these. Plain questions are left out, since its answers often
	// end in one.
	claudeDialogs = []string{"esc to cancel", "(esc)", "enter to confirm", "enter to select", "to navigate", "would you like to proceed?"}
)

// wrapped is a pattern for text that a narrow window may break anywhere, for
// programs that leave wrapping to the terminal.
func wrapped(text string) string {
	var parts []string
	for _, r := range text {
		parts = append(parts, regexp.QuoteMeta(string(r)))
	}
	return strings.Join(parts, `\n?`)
}

// agentScreens holds each kind's rules; others use genericScreen.
var agentScreens = map[string]screenRules{
	harness.Claude:      claudeScreen,
	harness.Codex:       codexScreen,
	harness.Gemini:      geminiScreen,
	harness.Qwen:        qwenScreen,
	harness.OpenCode:    openCodeScreen,
	harness.Amp:         ampScreen,
	harness.Cursor:      cursorScreen,
	harness.Copilot:     copilotScreen,
	harness.Aider:       aiderScreen,
	harness.Pi:          piScreen,
	harness.OMP:         ompScreen,
	harness.Antigravity: antigravityScreen,
	harness.Cline:       clineScreen,
	harness.Devin:       devinScreen,
	harness.Droid:       droidScreen,
	harness.Grok:        grokScreen,
	harness.Hermes:      hermesScreen,
	harness.Kilo:        kiloScreen,
	harness.Kimi:        kimiScreen,
	harness.Kiro:        kiroScreen,
	harness.Letta:       lettaScreen,
	harness.Maki:        makiScreen,
	harness.MastraCode:  mastraCodeScreen,
	harness.Muse:        museScreen,
}

// genericScreen uses the signs most agents share. It can never be seen, as it is
// for whatever program comes.
var genericScreen = screenRules{
	blocked: []screenRule{
		{any: cancels, re: regexp.MustCompile(`(?s)(would you like|do you want) to .*?\?.*\n1\. yes\b`)},
		{all: []string{"press enter to confirm or esc to cancel"}},
	},
	working: []screenRule{
		{all: []string{"esc to interrupt"}},
		{all: []string{"ctrl+c to interrupt"}},
		{all: []string{"esc to cancel"}},
	},
}
