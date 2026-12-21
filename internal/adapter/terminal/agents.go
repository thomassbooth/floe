package terminal

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

// This file is the data behind agent detection: how to recognise each
// coding agent's process, and how to tell from its screen what it is doing.
// Adding an agent is one entry in agentPrograms and, if the generic screen
// rules do not fit it, one in agentScreens.
//
// The screen text the rules see is the bottom of the live screen, one line
// per row, in lower case, with box borders and selection marks ("│", "❯",
// "›", "●" and the like) trimmed from the ends of each row. So "│ ❯ 1. Yes │"
// reads "1. yes". Strings in all and any are looked for with the rows run
// together on one line, so that a sentence wrapped over two rows is still
// found; patterns in re see one line per row.
//
// Sources for the strings below, checked in December 2026:
//   - Claude Code: its 2.1.332 binary (strings) and screens captured from it
//     in a floe pane; herdr's rules (Apache-2.0),
//     https://github.com/herdrdev/herdr/blob/master/distribution/agent-detection/claude.toml
//   - Codex: codex-rs/tui/src/bottom_pane/approval_overlay.rs and the TUI's
//     snapshot tests in https://github.com/openai/codex, and herdr's codex.toml
//   - Gemini CLI: packages/cli/src/ui/components/messages/ToolConfirmationMessage.tsx,
//     its snapshots and LoadingIndicator.tsx in
//     https://github.com/google-gemini/gemini-cli; Qwen Code is a fork of it
//   - OpenCode, Amp and Cursor's agent: herdr's opencode.toml, amp.toml and
//     cursor.toml
//   - Aider: aider/io.py (confirm_ask and the "> " prompt) in
//     https://github.com/Aider-AI/aider

// agentEnv names a variable that says which agent a process is, for agents
// floe cannot recognise by their program, such as ones started by a wrapper:
// FLOE_AGENT=claude.
const agentEnv = "FLOE_AGENT"

// agentProgram says how to recognise one agent's process.
type agentProgram struct {
	kind string
	// names are file names the agent's program or script goes by.
	names []string
	// paths are parts of a path that only the agent's install has, for
	// programs whose file name says nothing, such as Claude Code's native
	// build, named after its version, or a package's cli.js run by node.
	paths []string
}

var agentPrograms = []agentProgram{
	{kind: "claude", names: []string{"claude"}, paths: []string{"/claude/versions/", "/@anthropic-ai/claude-code/"}},
	{kind: "codex", names: []string{"codex"}, paths: []string{"/@openai/codex/"}},
	{kind: "gemini", names: []string{"gemini"}, paths: []string{"/@google/gemini-cli/"}},
	{kind: "qwen", names: []string{"qwen"}, paths: []string{"/@qwen-code/qwen-code/"}},
	{kind: "opencode", names: []string{"opencode"}, paths: []string{"/opencode-ai/"}},
	{kind: "amp", names: []string{"amp"}, paths: []string{"/@sourcegraph/amp/"}},
	{kind: "cursor", names: []string{"cursor-agent"}, paths: []string{"/cursor-agent/"}},
	{kind: "copilot", names: []string{"copilot"}, paths: []string{"/@github/copilot/"}},
	{kind: "aider", names: []string{"aider"}},
}

// interpreters run a script named by their first argument that is not an
// option, such as "node /usr/local/bin/claude". Names starting with
// "python" count too, for "python3.12".
var interpreters = []string{"node", "nodejs", "bun", "python", "ruby", "perl", "sh", "bash", "zsh", "dash", "ksh"}

// region is the part of what a pane shows that a rule looks at.
type region int

const (
	// regionBottom is the last non-empty rows of the screen.
	regionBottom region = iota
	// regionLastRow is the last non-empty row alone, for agents that print a
	// line at a time and leave old questions on screen.
	regionLastRow
	// regionTitle is the title the program set.
	regionTitle
)

// screenRule matches when every string in all appears in its region, at
// least one in any does if it has any, none of none does on the screen's
// bottom rows, and re matches it if set.
type screenRule struct {
	in   region
	all  []string
	any  []string
	none []string
	re   *regexp.Regexp
}

// screenRules tell one agent's states apart. Blocked is checked first, then
// working, then idle; otherwise the agent is in state otherwise, which is
// idle unless set. Blocked rules must be strict: scripts send prompts to
// idle agents, so a blocked agent taken for idle could have its question
// answered by a prompt, while one taken for blocked is merely waited on.
// Idle rules must be strict too, for agents that also report: a state a
// rule matched corrects what the agent last reported, so an idle rule that
// matched a question would say it no longer needs anyone.
type screenRules struct {
	blocked, working, idle []screenRule
	otherwise              domain.AgentState
}

// Patterns several agents share.
var (
	// yesFirst is a menu whose first choice is yes: "❯ 1. Yes".
	yesFirst = regexp.MustCompile(`(?m)^1\. yes\b`)
	// cancels is how a permission prompt says it can be dismissed: by a
	// choice ending "(esc)", or a footer. Requiring it keeps an agent's own
	// answer that asks a question and lists "1. Yes" from counting.
	cancels = []string{"(esc)", "esc to cancel"}
	// brailleSpinner starts a title while the agent works, in Claude Code
	// up to 2.1.227, Amp and Codex.
	brailleSpinner = regexp.MustCompile(`^[\x{2800}-\x{28FF}] `)
	// claudeDialogs are what Claude Code's dialogs show, ones floe knows
	// the shape of and ones it does not yet: footers, and the plan mode
	// question. Claude Code titles itself idle while it asks, so its idle
	// rule must see none of these. Its answers often end in a question of
	// their own, so the questions dialogs ask are not among them.
	claudeDialogs = []string{"esc to cancel", "(esc)", "enter to confirm", "enter to select", "to navigate", "would you like to proceed?"}
)

// agentScreens holds the rules for each kind of agent. Kinds not here use
// genericScreen.
var agentScreens = map[string]screenRules{
	"claude": {
		blocked: []screenRule{
			// A permission prompt: "Do you want to proceed?", "Do you
			// want to make this edit to main.go?", "Do you want to
			// create notes.md?", "Do you want to allow Claude to fetch
			// this content?", above "❯ 1. Yes" and below "3. No, and
			// tell Claude what to do differently (esc)" and "Esc to
			// cancel · Tab to amend".
			{all: []string{"do you want to"}, any: cancels, re: yesFirst},
			// Leaving plan mode: "Claude has written up a plan and is
			// ready to execute. Would you like to proceed?".
			{all: []string{"ready to execute. would you like to proceed?"}, re: yesFirst},
			// Any other dialog, such as trusting a folder: "Enter to
			// confirm · Esc to cancel".
			{all: []string{"enter to confirm", "esc to cancel"}},
			// A question for the user: "Enter to select · ↑/↓ to
			// navigate · Esc to cancel".
			{all: []string{"enter to select", "to navigate", "esc to cancel"}},
		},
		working: []screenRule{
			// "✻ Thinking… (12s · ↑ 1.2k tokens · esc to interrupt)", or
			// in the footer below the prompt in later versions.
			{all: []string{"esc to interrupt"}},
			// The spinner line with its timer, if the hint is hidden.
			{re: regexp.MustCompile(`(?m)^[✻✳✶✢✽·*] \S[^\n]*…\s*\(\d+[smh]`)},
			// A spinning title: braille up to 2.1.227, half circles
			// after. Idle, the title starts with "✳".
			{in: regionTitle, re: regexp.MustCompile(`^[\x{2800}-\x{28FF}\x{25D0}-\x{25D3}] `)},
		},
		idle: []screenRule{
			// The resting title, "✳ Claude Code" or "✳ Fix the test",
			// with no dialog open. A turn cut short with escape, or a
			// question told no, runs no hook, so this is how floe learns
			// the agent is back at its prompt.
			{in: regionTitle, re: regexp.MustCompile(`^✳ `), none: claudeDialogs},
		},
	},
	"codex": {
		blocked: []screenRule{
			// The approval overlay's footer.
			{all: []string{"press enter to confirm or esc to cancel"}},
			// "Would you like to run the following command?", "Would
			// you like to make the following edits?", "Do you want to
			// approve network access to ...?", above "› 1. Yes, proceed
			// (y)".
			{any: cancels, re: regexp.MustCompile(`(?s)(would you like|do you want) to .*?\?.*\n1\. yes\b`)},
			// Older versions: "Allow command?" and "Yes (y)".
			{all: []string{"allow command?", "yes (y)"}},
			// The title while it waits for an approval.
			{in: regionTitle, all: []string{"action required"}},
		},
		working: []screenRule{
			// "• Working (5s • esc to interrupt)".
			{all: []string{"esc to interrupt"}},
			{in: regionTitle, re: regexp.MustCompile(`(?:^| )[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏](?: |$)`)},
		},
	},
	"gemini": geminiScreen,
	"qwen":   geminiScreen,
	"opencode": {
		blocked: []screenRule{
			{all: []string{"△ permission required"}},
		},
		working: []screenRule{
			// The footer while it works: "esc interrupt", then "esc
			// again to interrupt".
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
		// Aider prints a line at a time, so its old questions stay on
		// screen: only the last row counts. A question ends "(Y)es/(N)o
		// [Yes]: ", maybe with the answer typed so far.
		blocked: []screenRule{
			{in: regionLastRow, re: regexp.MustCompile(`\(y\)es/\(n\)o.*\[(yes|no)\]:( \S*)?$`)},
		},
		// At its prompt, "> " or "architect> " and the like, it is idle.
		// It shows no sign of working, so anything else is taken for
		// work.
		idle: []screenRule{
			{in: regionLastRow, re: regexp.MustCompile(`^[\w-]*>( |$)`)},
		},
		otherwise: domain.AgentWorking,
	},
}

// geminiScreen is Gemini CLI's, and its fork Qwen Code's.
var geminiScreen = screenRules{
	blocked: []screenRule{
		// "Apply this change?", "Allow execution of [Shell]?", "Do you
		// want to proceed?" or "Allow execution of MCP tool ...?", then
		// "● 1. Allow once" (or "Yes, allow once" before) and, last, "No,
		// suggest changes (esc)".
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

// genericScreen is for agents floe has no rules of its own for, such as
// ones named by FLOE_AGENT. It uses the signs most agents share.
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
