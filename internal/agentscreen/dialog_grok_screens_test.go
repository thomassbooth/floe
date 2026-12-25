package agentscreen

// Cards of Grok Build 1.0.116, and of 1.0.45 where the name says old, captured in
// floe's own terminal with a stand-in for its model. What is above them is left
// out, and the spaces at the ends of rows.
const (
	grokShort = `  ┃
  ┃  ›  Make an empty file
  ┃  │ ./mark.sh hi
  ┃  ← widen scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: ./mark.sh hi
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh hi
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  1/5:select  │  Tab:next option  │  ←:scope  │  e:edit pattern  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokWrapped = `  ┃  ›  Print thirty words
  ┃  │ ./mark.sh word01 word02 word03 word04 word05 word06 word07 word08·
  ┃  ┆ word09 word10 word11 word12 word13 word14 word15 word16 word17 word18
  ┃  ┆·word19 word20 word21 word22 word23 word24 word25 word26 word27 word28
  ┃  ┆·word29 word30
  ┃  1 (○) Always allow: ./mark.sh word01
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh word01
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)

  1/5:select  │  Tab:next option  │  ←/→:scope  │  e:edit pattern
`
	grokWrappedWide = `  ┃
  ┃  ›  Print thirty words
  ┃  │ ./mark.sh word01 word02 word03 word04 word05 word06 word07 word08 word09 word10 word11 word12 word13 word14·
  ┃  ┆ word15 word16 word17 word18 word19 word20 word21 word22 word23 word24 word25 word26 word27 word28 word29·
  ┃  ┆ word30
  ┃  ←/→ widen/narrow scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: ./mark.sh word01
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh word01
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  1/5:select  │  Tab:next option  │  ←/→:scope  │  e:edit pattern  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokChain = `  ┃
  ┃  ›  Touch and build
  ┃  │ ./mark.sh a && ./mark.sh b
  ┃  ← widen scope
  ┃
  ┃  2 (●) Yes, proceed
  ┃  3 (○) No, reject (type to add feedback)
  ┃  4 (○) Never allow: ./mark.sh a
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  2/4:select  │  Tab:next option  │  ←:scope  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokChainWidened = `  ┃
  ┃  ›  Touch and build
  ┃  │ touch a.txt && make build
  ┃  ← widen scope · e edit pattern
  ┃
  ┃  2 (●) Yes, proceed
  ┃  3 (○) No, reject (type to add feedback)
  ┃  4 (○) Never allow: make build
  ┃  5 (○) Always allow: make build
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  2/5:select  │  Tab:next option  │  ←:scope  │  e:edit pattern  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokReviewed = ` ┃  ›  Two lines
 ┃  │ ./mark.sh 1
 ┃  │ ./mark.sh 2
 ┃  Auto-review blocked this action.
 ┃  2 (●) Yes, proceed
 ┃  3 (○) No, reject (type to add feedback)
 ┃  4 (○) Never allow: ./mark.sh 1
 ┃    (○) Yes, and don't ask again for anything
 ┃        (always-approve mode)
 2/4:select  │  Tab:next option  │  ←:scope
`
	grokOver = `  ┃
  ┃  ›  Print two hundred words
  ┃  │ ./mark.sh part001 part002 part003 part004 part005 part006 part007 part008 part009 part010 part011 part012·
  ┃  ┆ part013 part014 part015 part016 part017 part018 part019 part020 part021 part022 part023 part024 part025·
  ┃  ┆ part026 part027 part028 part029 part030 part031 part032 part033 part034 part035 part036 part037 part038·
  ┃  ┆ part039 part040 part041 part042 part043 part044 part045 part046 part047 part048 part049 part050 part051·
  ┃  … Ctrl+F to expand
  ┃  ←/→ widen/narrow scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: ./mark.sh part001
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh part001
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  1/5:select  │  Tab:next option  │  ←/→:scope  │  e:edit pattern  │  Ctrl+f:expand  │  Ctrl+c:cancel
`
	grokHeredoc = `  ┃  ›  Write notes
  ┃  │ cat <<'EOF' > notes.txt
  ┃  │ first line
  ┃  │   indented second line
  ┃  │
  ┃  … Ctrl+F to expand
  ┃  2 (●) Yes, proceed
  ┃  3 (○) No, reject (type to add feedback)
  ┃  4 (○) Never allow: cat
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)

  2/4:select  │  Tab:next option  │  Ctrl+f:expand  │  Ctrl+c:cancel
`
	grokNoTitle = ` ┃  │ rm -rf ./build-out
 ┃  1 (○) Always allow: rm -rf ./build-out
 ┃  3 (●) Yes, proceed
 ┃  4 (○) No, reject (type to add feedback)
 ┃  5 (○) Never allow: rm -rf
 ┃    (○) Yes, and don't ask again for
 ┃        anything (always-approve mode)
 1/5:select  │  Tab:next option
`
	grokCutList = ` ┃  │ ./mark.sh 1
 ┃  │ ./mark.sh 2
 ┃  Auto-review blocked this action.
 ┃  2 (●) Yes, proceed
 ┃  3 (○) No, reject (type to add feedback)
 ┃  4 (○) Never allow: ./mark.sh 1
 ┃    (○) Yes, and don't ask again for
 2/4:select  │  Tab:next option  │  ←:scope
`
	grokNoList = ` ┃  │ ./mark.sh 1
 ┃  │ ./mark.sh 2
 ┃  Auto-review blocked this action.
 2/4:select  │  Tab:next option  │  ←:scope
`
	grokEdit = `  ┃
  ┃  ›  Allow Edit to fox.txt?
  ┃
  ┃  2 (○) Yes, allow edits in repo/ and memory for this session
  ┃  3 (●) Yes
  ┃  4 (○) No, reject (type to add feedback)
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  2/4:select  │  Tab:next option  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokSubagent = `  ┃
  ┃  ›  Start subagent "Touch a file"?
  ┃  Permission mode: Ask
  ┃
  ┃  2 (●) Yes, start this subagent
  ┃  3 (○) No, reject (type to add feedback)
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  2/3:select  │  Tab:next option  │  Ctrl+f:show prompt  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokOfSubagent = `  ┃
  ┃  Subagent "Touch a file" (general-purpose):
  ┃  ›  Make an empty file
  ┃  │ ./mark.sh hi
  ┃  ← widen scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: ./mark.sh hi
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh hi
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  1/5:select  │  Tab:next option  │  ←:scope  │  e:edit pattern  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokUnfocused = `  ┃
  ┃  ›  Q one
  ┃  │ ./mark.sh q1
  ┃  ← widen scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: ./mark.sh q1
  ┃  3 (●) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh q1
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  Tab:permission  │  Ctrl+e:collapse thinking  │  Ctrl+c:cancel  │  Ctrl+b:send to bg  │  Ctrl+x:shortcuts
`
	grokFeedback = `  ┃
  ┃  ›  Q one
  ┃  │ ./mark.sh q1
  ┃  ← widen scope · e edit pattern
  ┃
  ┃  1 (○) Always allow: ./mark.sh q1
  ┃  3 (○) Yes, proceed
  ┃  4 (●) ❯ w3
  ┃  5 (○) Never allow: ./mark.sh q1
  ┃    (○) Yes, and don't ask again for anything (always-approve mode)
  ┃

  Enter:send  │  Esc:back
`
	grokOld = `  ┃
  ┃  Q one
  ┃  ./mark.sh q1
  ┃  ← → narrow scope  ·  e edit pattern
  ┃
  ┃  1 (●) Yes, and don't ask again for anything (always-approve mode)
  ┃  2 (○) Always allow: ./mark.sh q1
  ┃  3 (○) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh q1
  ┃

  1/5:select  │  Tab:next option  │  ←/→:scope  │  e:edit pattern  │  Ctrl+o:always-approve  │  Ctrl+c:cancel  │  Esc:
`
	grokOldTab = `  ┃
  ┃  Tab inside
  ┃  printf 'ab  c' > t.txt
  ┃  ← → narrow scope
  ┃
  ┃  1 (●) Yes, and don't ask again for anything (always-approve mode)
  ┃  2 (○) Yes, proceed
  ┃  3 (○) No, reject (type to add feedback)
  ┃  4 (○) Never allow: printf
  ┃

  1/4:select  │  Tab:next option  │  ←/→:scope  │  Ctrl+o:always-approve  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokOldOver = `  ┃
  ┃  Print two hundred words
  ┃  ./mark.sh part001 part002 part003 part004 part005 part006 part007 part008 part009 part010 part011 part012
  ┃  part013 part014 part015 part016 part017 part018 part019 part020 part021 part022 part023 part024 part025 part026
  ┃  part027 part028 part029 part030 part031 part032 part033 part034 part035 part036 part037 part038 part039 part040
  ┃  part041 part042 part043 part044 part045 part046 part047 part048 part049 part050 part051 part052 part053 part054
  ┃  ... Ctrl-F to expand
  ┃  ← → narrow scope  ·  e edit pattern
  ┃
  ┃  1 (●) Yes, and don't ask again for anything (always-approve mode)
  ┃  2 (○) Always allow: ./mark.sh part001
  ┃  3 (○) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh part001
  ┃

  1/5:select  │  Tab:next option  │  ←/→:scope  │  e:edit pattern  │  Ctrl+f:expand  │  Ctrl+o:always-approve  │
`
	grokOldEdit = `  ┃
  ┃  Allow Edit to fox.txt?
  ┃
  ┃  1 (●) Yes, and don't ask again for anything (always-approve mode)
  ┃  2 (○) Yes, allow all edits during this session
  ┃  3 (○) Yes
  ┃  4 (○) No, reject (type to add feedback)
  ┃

  1/4:select  │  Tab:next option  │  Ctrl+o:always-approve  │  Ctrl+c:cancel  │  Esc:scrollback
`
	grokOldNarrow = `  ┃
  ┃  Same
  ┃  ← → narrow scope  ·  e edit pattern
  ┃
  ┃  1 (●) Yes, and don't ask again for anything (always-approve m
  ┃  2 (○) Always allow: ./mark.sh s
  ┃  3 (○) Yes, proceed
  ┃  4 (○) No, reject (type to add feedback)
  ┃  5 (○) Never allow: ./mark.sh s
  ┃

  1/5:select  │  Tab:next option  │  ←/→:scope  │  e:edit pattern
`
	grokSingle = `  ┃
  ┃  Which storage should it use?
  ┃
  ┃
  ┃  1 (○) SQLite    One file, no server
  ┃  2 (○) Postgres  Needs a server
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                                                                            Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokLong = `  ┃
  ┃  When the import finds a record that already exists in the database, with the same key but with different values
  ┃  in some of its fields, what should it do with the two of them?
  ┃
  ┃
  ┃  1 (○) Keep the record that is already there and skip the new one  Nothing that anyone changed by hand is lost,
  ┃                                                                    but later corrections in the import file
  ┃                                                                    never arrive either
  ┃  2 (○) Replace it                                                  The import file always wins, whatever was…
  ┃  3 (○) Stop                                                        The import ends at the first of them
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                                                                            Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokLongCut = `  ┃
  ┃  When the import finds a record that already exists in the database,…
  ┃
  ┃
  ┃  1 (○) Keep the record that is already there and skip the new one
  ┃        Nothing that anyone changed by hand is lost, but later
  ┃        corrections in the import file never arrive either
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                                    Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokMarkdown = `  ┃
  ┃  Use ` + "`" + `go test` + "`" + ` or **make**?
  ┃
  ┃
  ┃  1 (○) ` + "`" + `go test` + "`" + `  Runs go test ./... with all flags
  ┃  2 (○) make_all   Runs snake_case_name and <b>x</b>
  ┃  3 (○) Neither
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                          Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokHidesOptions = `  ┃
  ┃  Pick one of seven?
  ┃
  ┃
  ┃  1 (○) Choice 1  Number 1
  ┃  2 (○) Choice 2  Number 2
  ┃  3 (○) Choice 3  Number 3
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                          Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokMulti = `  ┃
  ┃  Which tests should run?
  ┃
  ┃
  ┃  1 [ ] Unit        Fast ones
  ┃  2 [ ] End to end  Slow ones
  ┃  3 [ ] Bench       Speed only
  ┃  z [ ] Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                                    Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokAskUnfocused = `  ┃
  ┃  Which storage should it use?
  ┃
  ┃
  ┃  1 (○) SQLite    One file, no server
  ┃  2 (○) Postgres  Needs a server
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                                                                            Enter:submit
  ┃

  Tab:question  │  Ctrl+e:collapse thinking  │  Ctrl+c:cancel  │  Ctrl+x:shortcuts
`
	grokFirst = `  ┃
  ┃  Which storage should it use?
  ┃
  ┃
  ┃  1 (○) SQLite    One file, no server
  ┃  2 (○) Postgres  Needs a server
  ┃  z (○) Type your answer here
  ┃
  ┃  [1/3] ↑/↓ navigate · ←/→ question · y copy     Enter:select
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokSecond = `  ┃
  ┃  Which license?
  ┃
  ┃
  ┃  1 (○) MIT         Short
  ┃  2 (○) Apache-2.0  With patents
  ┃  z (○) Type your answer here
  ┃
  ┃  [2/3] ↑/↓ navigate · ←/→ question · y copy     Enter:select
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokPicked = `  ┃
  ┃  Which storage should it use?
  ┃
  ┃
  ┃  1 (○) SQLite    One file, no server
  ┃  2 (●) Postgres  Needs a server
  ┃  z (○) Type your answer here
  ┃
  ┃  [1/3] ↑/↓ navigate · ←/→ question · y copy     Enter:select
  ┃

  Tab:next answer  │  Esc:unselect  │  Shift+x:dismiss
`
	grokOpened = `  ┃
  ┃  Which license?
  ┃
  ┃
  ┃  1 (○) MIT         Short
  ┃  2 (○) Apache-2.0  With patents
  ┃  z (●) ❯
  ┃
  ┃  [2/3] ↑/↓ navigate · ←/→ question · y copy       Enter:edit
  ┃

  Enter:submit  │  Esc:back
`
	grokTyped = `  ┃
  ┃  Which license?
  ┃
  ┃
  ┃  1 (○) MIT         Short
  ┃  2 (○) Apache-2.0  With patents
  ┃  z (●) ❯ my own answer, which is rather long and goes on for
  ┃          quite a while so that it has to wrap somewhere, I
  ┃          think, at least once
  ┃
  ┃  [2/3] ↑/↓ navigate · ←/→ question · y copy       Enter:edit
  ┃

  Enter:submit  │  Esc:back
`
	grokThird = `  ┃
  ┃  Which port?
  ┃
  ┃
  ┃  1 (○) 8080  Common
  ┃  2 (○) 9090  Less so
  ┃  z (○) Type your answer here
  ┃
  ┃  [3/3] ↑/↓ navigate · ←/→ question · y copy     Enter:submit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokHeld = `  ┃
  ┃  Which license?
  ┃
  ┃
  ┃  1 (○) MIT         Short
  ┃  2 (○) Apache-2.0  With patents
  ┃  z (●) ❯ my own answer, which is rather long and goes on f…
  ┃
  ┃  [2/3] ↑/↓ navigate · ←/→ question · y copy       Enter:edit
  ┃

  Tab:next answer  │  Esc:unselect  │  Shift+x:dismiss
`
	grokOnField = `  ┃
  ┃  Which storage should it use?
  ┃
  ┃
  ┃  1 (○) SQLite    One file, no server
  ┃  2 (○) Postgres  Needs a server
  ┃  z (○) Type your answer here
  ┃
  ┃  ↑/↓ navigate · y copy                            Enter:edit
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
	grokOldTyped = `  ┃
  ┃  Which license?
  ┃
  ┃
  ┃  z (●) ❯ my own answer, which is rather long and goes on for
  ┃          quite a while so that it has to wrap somewhere, I
  ┃          think, at least once
  ┃
  ┃  [2/3] ↑/↓ navigate · ←/→ question · y copy       Enter:edit
  ┃

  Enter:submit  │  Esc:back
`
	grokOldSecond = `  ┃
  ┃  Which license?
  ┃
  ┃
  ┃  1 (○) MIT         Short                                       █
  ┃  2 (○) Apache-2.0  With patents                                █
  ┃  z (○) Type your answer here
  ┃
  ┃  [2/3] ↑/↓ navigate · ←/→ question · y copy     Enter:select
  ┃

  Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`
)
