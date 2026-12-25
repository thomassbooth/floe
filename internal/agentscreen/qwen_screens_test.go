package agentscreen

// Screens of Qwen Code 0.31.1, which asked what a stand-in for its model had it
// ask. The bar at the right is for scrolling.
const (
	qwenRuns = `  > SCENARIO two                                                               █
  ? Shell touch one.txt ←                                                      █
                                                                               █
     touch one.txt                                                             █
                                                                               █
   Allow execution of: 'touch'?                                                █
                                                                               █
   › 1. Yes, allow once                                                        █
     2. Always allow run 'touch *' commands in this project                    █
     3. Always allow run 'touch *' commands for this user                      █
     4. No, suggest changes (esc)                                              █
                                                                               █
  ? Shell touch two.txt                                                        █

  ⠏ Waiting for user confirmation...
`
	qwenRunsLong = `  > SCENARIO long                                                              █
  ? Shell touch word01 word02 word03 word04 word05 word06 word07 word08      ← █
    word09 word10 word11 word12 word13 word14 word15 word16 word17 word18      █
    word19 word20 word21 word22 word23 word24 word25 (Make many files)         █
                                                                               █
     touch word01 word02 word03 word04 word05 word06 word07 word08 word09      █
     word10 word11 word12 word13 word14 word15 word16 word17 word18 word19     █
      word20 word21 word22 word23 word24 word25                                █
                                                                               █
   Allow execution of: 'touch'?                                                █
                                                                               █
   › 1. Yes, allow once                                                        █
     2. Always allow run 'touch *' commands in this project                    █
     3. Always allow run 'touch *' commands for this user                      █
     4. No, suggest changes (esc)                                              █
                                                                               █

  ⠏ Waiting for user confirmation...
`
	qwenEdits = `  > SCENARIO edit                                                              │
  ✓ Read app.js                                                                │
  ? Edit app.js ←                                                              │
                                                                               │
   10   line(9);                                                               │
   11   line(10);                                                              █
   12   line(11);                                                              █
   13 - const oldVar = 1;                                                      █
   13 + const newVar = 1;                                                      █
   14 + const added = "a line that is long enough that it has to wrap in       █
      every window which is not very wide at all, honestly";                   █
   15   after(1);                                                              █
   16   after(2);                                                              █
   17   after(3);                                                              █
                                                                               █
   Apply this change?                                                          █
                                                                               █
   › 1. Yes, allow once                                                        █
     2. Yes, allow always                                                      █
     3. No, suggest changes (esc)                                              █
                                                                               █

  ⠏ Waiting for user confirmation...
`
	qwenEditsHidden = `  ✓ Read app.js                                  │
  ? Edit app.js ←                                │
                                                 │
   ... first 9 lines hidden ...                  │
   15   after(1);                                │
   16   after(2);                                │
   17   after(3);                                █
                                                 █
   Apply this change?                            █
                                                 █
   › 1. Yes, allow once                          █
     2. Yes, allow always                        █
     3. No, suggest changes (esc)
Press ctrl-s to show more lines

  ⠏ Waiting for user confirmation...
`
	qwenCreates = `  > SCENARIO create                              │
  ? WriteFile Writing to new.txt ←               │
                                                 │
   1 first line                                  │
   2   indented line                             │
   3     called with a tab                       │
   4 last line                                   │
                                                 █
   Apply this change?                            █
                                                 █
   › 1. Yes, allow once                          █
     2. Yes, allow always                        █
     3. No, suggest changes (esc)                █
                                                 █

  ⠏ Waiting for user confirmation...
`
	qwenPicks = `  > SCENARIO single                                                            █
  ? AskUserQuestion Ask user 1 question ←                                      █
                                                                               █
   Color                                                                       █
                                                                               █
   What is your favorite color?                                                █
                                                                               █
   ❯ 1. Red                                                                    █
        A warm color                                                           █
     2. Blue                                                                   █
        A cool color                                                           █
     3. Type something...                                                      █
                                                                               █
                                                                               █
   ↑/↓: Navigate | Enter: Select | Esc: Cancel                                 █
                                                                               █

  ⠏ Waiting for user confirmation...
`
	qwenTicks = `  > SCENARIO multi                                                             │
  ? AskUserQuestion Ask user 1 question ←                                      █
                                                                               █
   Size                                                                        █
                                                                               █
   Which sizes should be supported by the new component?                       █
                                                                               █
   ❯ [ ] 1. Small                                                              █
            Up to 10                                                           █
     [ ] 2. Medium                                                             █
            Up to 100                                                          █
     [ ] 3. Large                                                              █
            More than that                                                     █
     [ ] 4. Type something...                                                  █
                                                                               █
                                                                               █
   ↑/↓: Navigate | Space: Toggle | Enter: Confirm | Esc: Cancel                █
                                                                               █

  ⠏ Waiting for user confirmation...
`
	qwenReviews = `  > SCENARIO several
  ? AskUserQuestion Ask user 3 questions ←

     Color ✓   Size ✓   Storage ✓ ▸ Submit

   Your answers:
     Color: Blue
     Size: Small
     Storage: A single JSON file in the state directory


   Ready to submit your answers?

   ❯ 1. Submit answers
     2. Cancel

   ↑/↓: Navigate | ←/→: Switch tabs | Enter: Select


  ⠏ Waiting for user confirmation...
`
	qwenHuge = `    echo line number 57                                                        │
    echo line number 58                                                        │
    echo line number 59                                                        │
    echo line number 60                                                        │
                                                                               │
     touch line number 01                                                      │
     echo line number 02                                                       │
     echo line number 03                                                       │
     echo line number 04                                                       │
     echo line number 05                                                       │
     echo line number 06                                                       │
     echo line number 07                                                       │
     echo line number 08                                                       │
     ... last 52 lines hidden ...                                              │
                                                                               │
   Allow execution of: 'touch'?                                                │
                                                                               █
   › 1. Yes, allow once                                                        █
     2. Always allow run 'touch *' commands in this project                    █
     3. Always allow run 'touch *' commands for this user                      █
     4. No, suggest changes (esc)                                              █
Press ctrl-s to show more lines

  ⠏ Waiting for user confirmation...
`
	qwenAuto = `  > SCENARIO short                                                             █
  ? Shell touch hi.txt (Make a file) ←                                         █
                                                                               █
     ⚠ Auto Mode couldn't classify this action (Classifier stage 1             █
     unavailable). Review it manually. Switching to Default Mode is            █
     recommended if you want to continue without the classifier.               █
                                                                               █
     touch hi.txt                                                              █
                                                                               █
   Allow execution of: 'touch'?                                                █
                                                                               █
   › 1. Yes, allow once                                                        █
     2. Switch to Default Mode and allow once (recommended)                    █
     3. No, suggest changes (esc)                                              █
                                                                               █

  ⠏ Waiting for user confirmation...
`
)
