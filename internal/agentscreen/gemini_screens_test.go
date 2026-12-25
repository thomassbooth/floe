package agentscreen

// Screens of Gemini CLI 0.74.1, which asked what a stand-in for its model had it
// ask.
const (
	geminiRuns = ` > SCENARIO two
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀

╭──────────────────────────────────────────────────────────────────────────╮
│ o  Shell touch one.txt                                                   │
│                                                                          │
╰──────────────────────────────────────────────────────────────────────────╯
╭──────────────────────────────────────────────────────────────────────────────╮
│ ? Shell  touch two.txt                                                2 of 2 │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ touch two.txt                                                            │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Allow execution of [Shell]?                                                  │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`
	geminiRunsLong = ` > SCENARIO long
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀

╭──────────────────────────────────────────────────────────────────────────────╮
│ ? Shell  Make many files                                                     │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ touch word01 word02 word03 word04 word05 word06 word07 word08 word09     │ │
│ │ word10 word11 word12 word13 word14 word15 word16 word17 word18 word19    │ │
│ │ word20 word21 word22 word23 word24 word25                                │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Allow execution of [Shell]?                                                  │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`
	geminiRunsHidden = `╭────────────────────────────────────────────────╮
│ ? Shell  Make many files                       │
│ ╭────────────────────────────────────────────╮ │
│ │ ... 3 hidden (Ctrl+O) ...                  │ │
│ │ word16 word17 word18 word19 word20         │ │
│ │ word21 word22 word23 word24 word25         │ │
│ ╰────────────────────────────────────────────╯ │
│ Allow execution of [Shell]?                    │
│                                                │
│ ● 1. Allow once                                │
│   2. Allow for this session                    │
│   3. No, suggest changes (esc)                 │
╰────────────────────────────────────────────────╯
`
	geminiEdits = `  ✓  ReadFile  app.js
╭──────────────────────────────────────────────────────────────────────────────╮
│ ? Edit  app.js: const oldVar = 1; => const newVar = 1;...                    │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ 10   line(9);                                                            │ │
│ │ 11   line(10);                                                           │ │
│ │ 12   line(11);                                                           │ │
│ │ 13 - const oldVar = 1;                                                   │ │
│ │ 13 + const newVar = 1;                                                   │ │
│ │ 14 + const added = "a line that is long enough that it has to wrap in    │ │
│ │    every window which is not very wide at all, honestly";                │ │
│ │ 15   after(1);                                                           │ │
│ │ 16   after(2);                                                           │ │
│ │ 17   after(3);                                                           │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Apply this change?                                                           │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. Modify with external editor                                             │
│   4. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`
	geminiCreates = ` > SCENARIO create
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀

╭──────────────────────────────────────────────────────────────────────────────╮
│ ? WriteFile  Writing to new.txt                                              │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ 1 first line                                                             │ │
│ │ 2   indented line                                                        │ │
│ │ 3     called with a tab                                                  │ │
│ │ 4 last line                                                              │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Apply this change?                                                           │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. Modify with external editor                                             │
│   4. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`
	geminiHuge = `│          echo line number 58                                                 │
│          echo line number 59                                                 │
│          echo line number 60                                                 │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ ... 50 hidden (Ctrl+O) ...                                               │ │
│ │ echo line number 51                                                      │ │
│ │ echo line number 52                                                      │ │
│ │ echo line number 53                                                      │ │
│ │ echo line number 54                                                      │ │
│ │ echo line number 55                                                      │ │
│ │ echo line number 56                                                      │ │
│ │ echo line number 57                                                      │ │
│ │ echo line number 58                                                      │ │
│ │ echo line number 59                                                      │ │
│ │ echo line number 60                                                      │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Allow execution of [Shell]?                                                  │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`
	geminiPicks = ` > SCENARIO single
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀

╭──────────────────────────────────────────────────────────────────────────────╮
│ Answer Questions                                                             │
│                                                                              │
│ What is your favorite color?                                                 │
│                                                                              │
│ ● 1.  Red                                                                    │
│       A warm color                                                           │
│   2.  Blue                                                                   │
│       A cool color                                                           │
│   3.  Enter a custom value                                                   │
│                                                                              │
│ Enter to select · ↑/↓ to navigate · Esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`
	geminiExpanded = `│ │ echo line number 45                                                      │ │
│ │ echo line number 46                                                      │ │
│ │ echo line number 47                                                      │ │
│ │ echo line number 48                                                      │ │
│ │ echo line number 49                                                      │ │
│ │ echo line number 50                                                      │ │
│ │ echo line number 51                                                      │ │
│ │ echo line number 52                                                      │ │
│ │ echo line number 53                                                      │ │
│ │ echo line number 54                                                      │ │
│ │ echo line number 55                                                      │ │
│ │ echo line number 56                                                      │ │
│ │ echo line number 57                                                      │ │
│ │ echo line number 58                                                      │ │
│ │ echo line number 59                                                      │ │
│ │ echo line number 60                                                      │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Allow execution of [Shell]?                                                  │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`
)
