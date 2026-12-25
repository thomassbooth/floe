package agentscreen

import "regexp"

// moons are Kimi's spinner while it waits for the model or a tool.
const moons = "🌑🌒🌓🌔🌕🌖🌗🌘"

// kimiPrompt is Kimi Code's boxed prompt, empty or with a plain draft.
const kimiPrompt = `[╭├]─+[╮┤]\n>(?: [^/@\n][^@\n]*)?\n╰─+╯$`

// kimiWelcome is what Kimi Code 2.11 says until there is a session, and at first
// about its fullscreen mode.
const kimiWelcome = `(?:no session yet [^\n]*\n)?(?:kimi code now starts in fullscreen [^\n]*\nto keep the conversation [^●❯╭]*?tui mode\.\n)?`

// kimiScreen covers Kimi Code and the Python program before it.
var kimiScreen = screenRules{
	blocked: []screenRule{
		// "↑/↓ select · 1/2/3 choose · ↵ confirm" under "▶ Run this
		// command?" and the like, which a long plan pushes off the screen.
		// A narrow window wraps it between its hints.
		{re: regexp.MustCompile(`(?m)^↑/↓ select ·\s+[1-9](?:/[1-9])* choose ·\s+↵ confirm`)},
		// While typing why not.
		{re: regexp.MustCompile(`(?m)^type feedback ·\s+↵ submit\.$`)},
		// "↑↓ select  1-4 / ↵ choose  esc cancel" under a question.
		{re: regexp.MustCompile(`(?m)^↑↓ select\s+(?:[1-9](?:-[1-9])? / ↵ (?:choose|toggle)|1/2 choose\s+↵ confirm)`)},
		{re: regexp.MustCompile(`(?m)^type answer\s+↵ save`)},
		// "↑↓ line  PgUp/PgDn page  g/G top/bot  Q/Esc/Ctrl+E cancel" under all
		// of what one of those asks about, which takes the whole screen.
		{re: regexp.MustCompile(`(?m)^↑↓ line .* q/esc/ctrl\+e cancel`)},
		// "Trust this project?" Its sources can push the title away.
		{all: []string{"tool approvals follow your permission settings.", "trust and continue"}},
		{all: []string{"visit the url below in your browser to authorize:", "waiting for authorization…"}},
		// The Python program.
		{re: regexp.MustCompile(`(?m)^\[1\] approve once\n\[2\] approve for this session\n\[3\] reject$`)},
		{re: regexp.MustCompile(`(?ms)^╭─ question ─+╮$.*^\[[1 ✓]\] `)},
	},
	working: []screenRule{
		// "🌒 · Tip: @: mention files", or the moon alone.
		{re: regexp.MustCompile(`(?m)^[` + moons + `](?:$| · tip: | · press ctrl\+b | working…| retrying \()`)},
		// "⠹ Working for 12s · Tip: ...", and in the Python program
		// "⠹ Composing... 3s · 80 tokens" or "⠹ Using Shell (ls)".
		{re: regexp.MustCompile(`(?m)^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏] (?:working for \d|working…|compacting…|compacting\.\.\.|composing\.\.\. |thinking\.\.\. |using \S)`)},
		// "Thinking ...  3s · 120 tokens" there too.
		{re: regexp.MustCompile(`(?m)^thinking [. ]{3}  \d.* · \S+ tokens`)},
	},
	idle: []screenRule{
		// "Worked for 12s · done 3:04 PM" right above the prompt, which every
		// dialog and menu takes the place of. A command or a mention being
		// typed has a menu of its own.
		{re: regexp.MustCompile(`(?m)^worked for .+ · done \d{1,2}:\d\d[ \x{202f}][ap]m\n` + kimiPrompt)},
		// The prompt right below the welcome box and what may be said under it,
		// before the first turn.
		{re: regexp.MustCompile(`(?m)^version: +\S+\n(?:mcp: .*\n)?\n?╰─+╯\n` + kimiWelcome + kimiPrompt), none: []string{"run /login"}},
	},
}
