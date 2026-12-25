package agentscreen

import (
	"regexp"

	"github.com/thomassbooth/floe/internal/domain"
)

var cursorScreen = screenRules{
	blocked: []screenRule{
		// "Run this command?" with "Run (once) (y)" and "Skip (esc
		// or n)".
		{all: []string{"run this command?", "skip (esc or n)"}},
		{all: []string{"write to this file?", "proceed (y)"}},
		// Any of its approvals: the question, the choice "(y)" takes and,
		// last, the one "n" takes.
		{re: regexp.MustCompile(`(?m)^(?:run this command(?: outside the sandbox)?|run this mcp tool|(?:delete|write to|read) this file|allow this web (?:search|fetch))\?$(?s:.*)\(y\)$(?s:.*)\((?:esc or )?n(?: or p)?\)$`)},
		// A suggested plan: "1. Yes, build locally (b)".
		{all: []string{"ready to build?", "yes, build locally (b)", "no, propose changes (p or esc)"}},
		// The footer of its questions.
		{all: []string{"space select · enter next/submit · esc to skip"}},
		{all: []string{"do you trust the contents of this directory?", "[a] trust this workspace", "[q] quit"}},
		{in: regionLastRow, all: []string{"press any key to log in..."}},
	},
	working: []screenRule{
		{all: []string{"ctrl+c to stop"}},
		// The hint goes once a draft is typed, the spinner's line stays.
		{re: regexp.MustCompile(`(?m)^[\x{2800}-\x{28FF}]{2}\s+(?:working|composing)\b`)},
	},
	idle: []screenRule{
		// The empty prompt's placeholder, which every dialog and picker
		// takes the place of. A half typed prompt has no such sign.
		{re: regexp.MustCompile(`(?m)^(?:plan, search, build anything|add a follow-up(?: \x{2014} /plan to review and build)?)$`)},
	},
	otherwise: domain.AgentIdle,
}
