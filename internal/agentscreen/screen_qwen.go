package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

// qwenPrompt is what Qwen Code shows at its prompt only, which every dialog
// takes the place of: the placeholder and the footer's hints. With one on
// screen, a dialog's words are only quoted.
var qwenPrompt = []string{"type your message or @path/to/file", "type your request, or /usage", "? for shortcuts", "tab to cycle)"}

var qwenPicker = []string{"esc to cancel"}

// qwenScreen is for Qwen Code in English. It has other languages, in which only
// the title tells.
var qwenScreen = screenRules{
	blocked: []screenRule{
		// "✳ Qwen - project" while a tool or a question waits for an answer.
		{in: regionTitle, re: regexp.MustCompile(`^✳\x{FE0E}? `)},
		// "● 1. Yes, allow once" ... "No, suggest changes (esc)" below what it
		// wants to do, "No (esc)" for a command's shell, or "No" for a subagent.
		{
			any:  []string{"apply this change?", "allow execution of", "do you want to proceed?"},
			none: qwenPrompt,
			re:   regexp.MustCompile(`(?s)(?:^|\n)1\. yes, allow once\n(?:.*\n)?\d\. no(?:, suggest changes)?(?: \(esc\))?(?:\n|$)`),
		},
		// Leaving plan mode.
		{all: []string{"would you like to proceed?", "yes, and manually approve edits", "no, keep planning (esc)"}, none: qwenPrompt},
		// A question for the user: "↑/↓: Navigate | Enter: Select | Esc:
		// Cancel", and the review of several answers.
		{all: []string{"↑/↓: navigate", "esc: cancel"}, any: []string{"enter: select", "enter: confirm"}, none: qwenPrompt},
		{all: []string{"ready to submit your answers?", "1. submit answers"}, none: qwenPrompt},
		// Trusting a folder, and what it brings along.
		{all: []string{"do you trust this folder?", "don't trust (esc)"}, none: qwenPrompt},
		{all: []string{"approve this server", "reject (esc)"}, none: qwenPrompt},
		{all: []string{"approve these hooks", "2. reject"}, none: qwenPrompt},
		// Any consent: "1. Yes", "2. No", last in its box.
		{none: qwenPrompt, re: regexp.MustCompile(`\n1\. yes\n2\. no\n+[╰─╯]+$`)},
		// Signing in, and each step of setting up a provider.
		{all: []string{"how would you like to authenticate for this project?", "use enter to"}, none: qwenPrompt},
		{all: []string{"custom provider", "terms of services and privacy notice"}, none: qwenPrompt},
		{all: []string{"esc to go back"}, none: qwenPrompt, re: regexp.MustCompile(`· step \d+/\d+ ·`)},
		{all: []string{"waiting for qwen oauth authentication", "esc to cancel"}, none: qwenPrompt},
		{all: []string{"please visit this url to authorize:"}, any: []string{"waiting for authorization", "esc to cancel"}, none: qwenPrompt},
		{all: []string{"waiting for sign-in", "c to copy link"}, none: qwenPrompt},
		// At the start.
		{all: []string{"settings file corrupted", "exit and restore corrupted file"}, none: qwenPrompt},
		{all: []string{"choose how to proceed with your session:", "start new chat session"}, none: qwenPrompt},
		{all: []string{"skip this version", "remind me later (esc)"}, none: qwenPrompt},
		{all: []string{"command format migration", "no (esc)"}, none: qwenPrompt},
		{all: []string{"do you want to connect", "to qwen code?", "no, don't ask again"}, none: qwenPrompt},
		{all: []string{"auto-generated skill", "keep this skill"}, none: qwenPrompt},
		{all: []string{"press enter to submit, escape to cancel"}, none: qwenPrompt},
	},
	working: []screenRule{
		// "⠏ Thinking (5s · ↓ 1.2k tokens · esc to cancel)", formerly "(esc
		// to cancel, 5s)". Menus say "(Use Enter to select, Esc to cancel)".
		{re: regexp.MustCompile(`\(\d+[hms][^()]*\besc to cancel\)|\(esc to cancel, \d+[hms]`)},
		// All of it that a window up to 30 columns wide gets.
		{re: regexp.MustCompile(`(?m)^\(esc to cancel\)$`)},
		// The footer, also while the user types into a command.
		{all: []string{"enter to steer · ctrl+q to queue"}},
		{in: regionTitle, re: regexp.MustCompile(`^◐\x{FE0E}? `)},
	},
	idle: []screenRule{
		// The status line's picker is the one menu that leaves the prompt up.
		{none: qwenPicker, re: regexp.MustCompile(`(?m)^[>*] +(?:type your message or\b|type your request, or /usage|press 'i' for insert mode)`)},
		// The footer, which the working one takes the place of.
		{none: qwenPicker, re: regexp.MustCompile(`(?m)^\? for shortcuts\b`)},
	},
	otherwise: domain.AgentIdle,
}
