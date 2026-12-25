package agentscreen

import "regexp"

// mastraCodeScreen. Menus and choices open in the prompt's place, between the
// same two half-block edges.
var mastraCodeScreen = screenRules{
	blocked: []screenRule{
		// "Allow?   y yes  ·  a always allow Execute  ·  Y YOLO  ·  n no",
		// which a narrow window spreads over rows.
		{all: []string{"y yes", "a always allow", "y yolo", "n no"}},
		// As version 0.44 had it: "Allow? yes  no  always allow edit  Yolo".
		{all: []string{"⚠ tool approval required", "allow? yes no always allow"}},
		// A plan, and the footer it had in older versions.
		{all: []string{"request changes", "esc to reject"}},
		{all: []string{"request changes", "up/down navigate enter select esc reject"}},
		// A question. What Esc does depends on it.
		{re: regexp.MustCompile(`enter to (?:select|confirm) · esc to `)},
		{re: regexp.MustCompile(`enter to submit · (?:shift\+enter[^\n]* · )?esc to `)},
		// The answer is typed into the empty prompt.
		{all: []string{"type your answer below · esc to"}},
		{all: []string{"this folder can load the following:", "esc skip once"}},
		// The first start, which also signs in.
		{all: []string{"welcome to mastra code", "configure your models and preferences"}},
		{re: regexp.MustCompile(`↑↓ navigate · enter select · esc (?:skip|use default)`)},
	},
	working: []screenRule{
		// "• working   12s · 40 tok/s · esc to interrupt" above the prompt.
		{re: regexp.MustCompile(`(?m)^• (?:working|thinking) +\d+[smh]`)},
		{all: []string{"tok/s · esc to interrupt"}},
		// The status line while it checks if a goal is met, between two turns.
		{re: regexp.MustCompile(`(?m)^judge · `)},
	},
	idle: []screenRule{
		// An empty prompt: its arrow is trimmed off as a selection mark, which
		// leaves nothing between the edges. A menu has its search there.
		{re: regexp.MustCompile(`(?m)^▄{5,}\n\n▀{5,}$`)},
	},
}
