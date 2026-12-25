package agentscreen

import "regexp"

// grokScreen covers xAI's Grok Build, and grok-dev, the community's program of
// the same name, whose screens have nothing in common with it. Grok Build ends
// its screen with the keys of whatever has the keyboard, such as "Shift+Tab:mode
// │ Ctrl+.:shortcuts".
var grokScreen = screenRules{
	blocked: []screenRule{
		// "⚠ Action Required - Fix the test - grok". It blinks while the
		// window has no focus, so the screen has to do as well.
		{in: regionTitle, re: regexp.MustCompile(`(?:^| - )⚠ action required(?: - |$)`)},
		// A permission: "1/4:select │ Tab:next option │ ...", or from 2. The
		// menu that cancels a turn has choices instead.
		{in: regionLastRow, re: regexp.MustCompile(`^[1-9]/[1-9]:select  │  (?:tab:next option|←/→:scope|e:edit pattern|ctrl\+)`)},
		{re: regexp.MustCompile(`(?m)^[1-9] \([●○]\) no, reject \(type to add feedback\)$`)},
		{in: regionLastRow, re: regexp.MustCompile(`^enter:send  │  (?:ctrl\+f:\w+  │  )?esc:back$`)},
		// A question, with the keyboard in its choices or its answer.
		{in: regionLastRow, re: regexp.MustCompile(`^tab:next answer(?:  │  |$)|  │  shift\+x:dismiss$|^enter:submit  │  esc:`)},
		{re: regexp.MustCompile(`(?m)^z [(\[][ ●○x][)\]] type your answer here$`)},
		// A form of an MCP server.
		{in: regionLastRow, re: regexp.MustCompile(`^enter:accept / toggle(?:  │  |$)`)},
		// Any of them while the keyboard is in the conversation.
		{in: regionLastRow, re: regexp.MustCompile(`(?:^|  │  )tab(?:/space)?:(?:permission|question|elicitation)(?:  │  |$)`)},
		// A plan.
		{re: regexp.MustCompile(`(?m)^◆ (?:waiting on plan approval|no plan written: approve or request changes)$`)},
		{in: regionLastRow, re: regexp.MustCompile(`^(?:a:approve|enter:request changes)  │  tab:plan(?:  │  |$)`)},
		{all: []string{"do you trust the contents of this directory?", "yes, proceed", "no, quit"}},
		{re: regexp.MustCompile(`(?m)^login with \S.* l\nquit +q$`)},
		{all: []string{"a browser window will open for authentication.", "waiting for login to complete..."}},
		{all: []string{"approve in your browser to finish signing in.", "waiting for approval..."}},
		// grok-dev: "↑↓ select   enter submit   esc dismiss" under the
		// questions of its plan mode, and much the same under a payment.
		{re: regexp.MustCompile(`(?m)^(?:⇆ tab +)?↑↓ select +enter (?:submit|toggle|confirm) +esc (?:dismiss|reject)$`)},
	},
	working: []screenRule{
		// "⠧ Thinking… 2.8s      13s ⇣29.7k [stop]".
		{re: regexp.MustCompile(`(?m)^[⠋⠙⠹⠸⠼⠴⠦⠧] \S.*\[stop\]$`)},
		// "⠋ - Thinking - Fix the test - grok".
		{in: regionTitle, re: regexp.MustCompile(`(?:^| - )[⠋⠙⠹⠸⠼⠴⠦⠧](?: - |$)`)},
		// grok-dev, below its prompt.
		{re: regexp.MustCompile(`(?m)\benter queue +esc (?:interrupt|clear queue)$`)},
	},
	idle: []screenRule{
		// The keys of an empty prompt. While Grok waits for its own tasks
		// they are the same, but then the row above the prompt says so. A
		// menu or dialog has keys of its own, or none.
		{in: regionLastRow, re: regexp.MustCompile(`^(?:tab/→:accept suggestion  │  )?shift\+tab:mode(?:  │  |$)`),
			none: []string{"[stop]", "to interrupt", "waiting on", "starting session", " queued", "⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", ":cancel"}},
	},
}
