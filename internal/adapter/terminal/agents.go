package terminal

import (
	"regexp"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// The data behind agent detection. Adding an agent is one entry in
// agentPrograms and, if the generic rules do not fit, one in agentScreens.
// ARCHITECTURE.md lists where the strings came from.
//
// Rules see the screen's bottom rows in lower case, with borders and
// selection marks trimmed from each row ("│ ❯ 1. Yes │" reads "1. yes").
// all and any see the rows joined on one line, so wrapped sentences match;
// re sees one line per row.

// agentEnv names an agent floe cannot recognise by its program, such as one
// started by a wrapper: FLOE_AGENT=claude.
const agentEnv = "FLOE_AGENT"

type agentProgram struct {
	kind  string
	names []string
	// paths are path parts only the agent's install has, for programs whose
	// file name says nothing, such as Claude Code's native build (named
	// after its version) or a package's cli.js run by node.
	paths []string
	// pastes is set for an agent that turns on bracketed paste once it reads
	// keys, which can be after its first hook.
	pastes bool
	// task reads what the agent works on from its title, or is nil for one
	// that does not say it there.
	task func(title string) string
	// conversation reads the ID of the agent's conversation, or enough of its
	// beginning to tell it, from the arguments that resume it or from its
	// title. Either can be empty. It is nil for an agent that says neither.
	conversation func(resume []string, title string) string
}

var agentPrograms = []agentProgram{
	{kind: "claude", names: []string{"claude"}, paths: []string{"/claude/versions/", "/@anthropic-ai/claude-code/"}, pastes: true, task: claudeTask},
	{kind: "codex", names: []string{"codex"}, paths: []string{"/@openai/codex/"}, task: codexTask, conversation: codexConversation},
	{kind: "gemini", names: []string{"gemini"}, paths: []string{"/@google/gemini-cli/"}},
	{kind: "qwen", names: []string{"qwen"}, paths: []string{"/@qwen-code/qwen-code/"}},
	{kind: "opencode", names: []string{"opencode"}, paths: []string{"/opencode-ai/"}, task: openCodeTask},
	{kind: "amp", names: []string{"amp"}, paths: []string{"/@sourcegraph/amp/"}},
	{kind: "cursor", names: []string{"cursor-agent"}, paths: []string{"/cursor-agent/"}},
	{kind: "copilot", names: []string{"copilot"}, paths: []string{"/@github/copilot/"}},
	{kind: "aider", names: []string{"aider"}},
}

// interpreters run the script in their first operand, as in
// "node /usr/local/bin/claude". Any name starting "python" counts too.
var interpreters = []string{"node", "nodejs", "bun", "python", "ruby", "perl", "sh", "bash", "zsh", "dash", "ksh"}

// region is the part of what a pane shows that a rule looks at.
type region int

const (
	// regionBottom is the last non-empty rows of the screen.
	regionBottom region = iota
	// regionLastRow is the last non-empty row alone, for agents that print a
	// line at a time and leave old questions on screen.
	regionLastRow
	regionTitle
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
// otherwise (idle if unset). Blocked rules must be strict: scripts prompt
// idle agents, so a question mistaken for idle could get answered by a
// prompt. Idle rules must be strict too, since a matched state overrides
// what the agent reported, so one matching a question hides that it needs
// someone.
type screenRules struct {
	blocked, working, idle []screenRule
	otherwise              domain.AgentState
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
	"claude": {
		blocked: []screenRule{
			// A permission prompt: "Do you want to proceed?" (or "to make
			// this edit to main.go?" and the like), "❯ 1. Yes", ... "3.
			// No, and tell Claude what to do differently (esc)".
			{all: []string{"do you want to"}, any: cancels, re: yesFirst},
			// Leaving plan mode.
			{all: []string{"ready to execute. would you like to proceed?"}, re: yesFirst},
			// Any other dialog, such as trusting a folder.
			{all: []string{"enter to confirm", "esc to cancel"}},
			// A question for the user.
			{all: []string{"enter to select", "to navigate", "esc to cancel"}},
		},
		working: []screenRule{
			// "✻ Thinking… (12s · ↑ 1.2k tokens · esc to interrupt)", or
			// in the footer in later versions.
			{all: []string{"esc to interrupt"}},
			// The spinner line with its timer, if the hint is hidden.
			{re: regexp.MustCompile(`(?m)^[✻✳✶✢✽·*] \S[^\n]*…\s*\(\d+[smh]`)},
			// A spinning title: braille up to 2.1.227, half circles after.
			{in: regionTitle, re: regexp.MustCompile(`^[\x{2800}-\x{28FF}\x{25D0}-\x{25D3}] `)},
		},
		idle: []screenRule{
			// The resting title, "✳ Fix the test", with no dialog open.
			// A turn cut short or a question told no runs no hook, so
			// this is how floe learns the agent is back at its prompt.
			{in: regionTitle, re: regexp.MustCompile(`^✳ `), none: claudeDialogs},
		},
	},
	"codex": {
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
		},
		working: []screenRule{
			// "• Working (5s • esc to interrupt)".
			{all: []string{"esc to interrupt"}},
			{in: regionTitle, re: regexp.MustCompile(`(?:^| )[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏](?: |$)`)},
		},
		idle: []screenRule{
			// "gpt-5 high · ~/project" below the prompt, which every dialog
			// takes the place of.
			{re: regexp.MustCompile(`(?m)^\S+ (?:default|none|minimal|low|medium|high|xhigh|max)\b.* · [~/]`)},
		},
	},
	"gemini": geminiScreen,
	"qwen":   geminiScreen,
	"opencode": {
		blocked: []screenRule{
			{all: []string{"△ permission required"}},
		},
		working: []screenRule{
			{all: []string{"esc interrupt"}},
			{all: []string{"esc again to interrupt"}},
			{all: []string{"esc to interrupt"}},
		},
	},
	"amp": {
		blocked: []screenRule{
			{all: []string{"waiting for approval"}},
			{all: []string{"allow editing file:"}},
			{all: []string{"allow creating file:"}},
			{all: []string{"approve", "deny with feedback"}},
			{in: regionTitle, all: []string{"plugin confirmation needed"}},
		},
		working: []screenRule{
			{all: []string{"esc to cancel"}},
			{re: regexp.MustCompile(`(?m)^╰\s+\S+\s+(thinking|streaming|running tools|waiting)\s+─`)},
			{in: regionTitle, re: brailleSpinner},
		},
	},
	"cursor": {
		blocked: []screenRule{
			// "Run this command?" with "Run (once) (y)" and "Skip (esc
			// or n)".
			{all: []string{"run this command?", "skip (esc or n)"}},
			{all: []string{"write to this file?", "proceed (y)"}},
		},
		working: []screenRule{
			{all: []string{"ctrl+c to stop"}},
		},
	},
	"aider": {
		// Old questions stay on screen, so only one at its very end counts. It
		// ends "(Y)es/(N)o [Yes]: ", maybe with a partial answer.
		blocked: []screenRule{
			{re: regexp.MustCompile(wrapped("(y)es/(n)o") + `[^\[]*(` + wrapped("[yes]:") + `|` + wrapped("[no]:") + `)( \S*)?$`)},
		},
		// Its prompt, "> " or "architect> ". It shows no sign of working,
		// so anything else is taken for work.
		idle: []screenRule{
			{in: regionLastRow, re: regexp.MustCompile(`^[\w-]*>( |$)`)},
		},
		otherwise: domain.AgentWorking,
	},
}

// geminiScreen serves Gemini CLI and its fork Qwen Code.
var geminiScreen = screenRules{
	blocked: []screenRule{
		// "Apply this change?" and the like, "● 1. Allow once" (formerly
		// "Yes, allow once") ... "No, suggest changes (esc)".
		{
			all: []string{"no, suggest changes"},
			re:  regexp.MustCompile(`(?s)(apply this change\?|allow execution of|do you want to proceed\?).*\n1\. (allow|yes)\b`),
		},
	},
	working: []screenRule{
		// "⠏ Thinking... (esc to cancel, 5s)".
		{all: []string{"esc to cancel"}},
	},
}

// genericScreen uses the signs most agents share.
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
