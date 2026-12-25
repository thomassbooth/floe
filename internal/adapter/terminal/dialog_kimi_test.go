package terminal

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
)

// Screens of Kimi Code 2.11.0 in a floe window, which asked what a stand-in for its
// model had it ask, from the rule above the dialog on. Only the directories are
// others.
const (
	kimiRun = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Run this command?

   cwd: /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx...
   $ ./mark.sh hi
     Make an empty file

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiRunWrapped = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Run this command?

   cwd: /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx...
   $ ./mark.sh word01 word02 word03 word04 word05 word06 word07 word08 word09
     word10 word11 word12 word13 word14 word15 word16 word17 word18 word19
     word20 word21 word22 word23 word24 word25 word26 word27 word28 word29
     word30
     Print thirty words

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiRunLines = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Run this command?

   cwd: /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx...
   $ cat <<'EOF' > notes.txt
   · first line
   ·   indented second line
   ·
   · fourth line after a blank
   · EOF
   · echo written
     Write notes

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm
 ──────────────────────────────────────────────────────────────────────────────
 stand-in  ~/repo  main                                          ctrl+o expand
                                                      context: 12% (22.7k/195k)
`
	kimiRunTooLong = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Run this command?

   cwd: /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx... ┃
   $ cat <<'EOF' > notes.txt                                                   ┃
   · first line                                                                ┃
   ·   indented second line                                                    ┃
   ·                                                                           │
   · fourth line after a blank                                                 │

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm · shift+↑/↓ scroll
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiRunDanger = ` ────────────────────────────────────────────────
   ▶ Run this command?

   cwd: /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxx...
   Dangerous: recursive delete
   $ rm -rf ./build-out
     Remove the build output

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm
 ────────────────────────────────────────────────
`
	kimiFeedback = ` ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
   ▶ Run this command?

   cwd: /srv/repo
   $ ./mark.sh hi
     Make an empty file

     1. Approve once
     2. Approve for this session
     3. Reject
   ▶ 4. Reject with feedback

   Type feedback · ↵ submit.
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
`
	kimiAppend = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Write this file?

   /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx...
      1  one more line
      2

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm · ctrl+e preview
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiWriteTooLong = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Write this file?

   /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx... ┃
      1  package main                                                          ┃
      2                                                                        ┃
      3  func main() {                                                         ┃
      4     println("hi")                                                      ┃
      5  }                                                                     │

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm · ctrl+e preview · shift+↑/↓ scroll
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiWriteLinesHidden = ` ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
   ▶ Write this file?

   /srv/repo/big.txt
      1  line 01 of the new file
      2  line 02 of the new file
      3  line 03 of the new file
      4  line 04 of the new file
      5  line 05 of the new file
      6  line 06 of the new file
      7  line 07 of the new file
      8  line 08 of the new file
      9  line 09 of the new file
     10  line 10 of the new file
        … 31 more lines hidden (ctrl+e to preview)

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm · ctrl+e preview
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
 stand-in  ~/repo
                                                                                              context: 12% (22.6k/195k)
`
	kimiEditSmall = ` ──────────────────────────────────────────────────────────────────────────────
   ▶ Apply these edits?

   +1 -1 /srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx...
      1 - jumps over
      1 + leaps across

   ▶ 1. Approve once
     2. Approve for this session
     3. Reject
     4. Reject with feedback

   ↑/↓ select · 1/2/3/4 choose · ↵ confirm · ctrl+e preview
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiAskOne = ` ────────────────────────────────────────────────
  question

   Storage    Submit

  ? Which storage should it use?                 ┃
                                                 ┃
   → [1] SQLite                                  ┃
         One file, no server                     ┃
     [2] Postgres                                ┃
         Needs a server                          │
     [3] Other                                   │

   ↑↓ select  1-3 / ↵ choose  ←/→/tab switch  ...
 ────────────────────────────────────────────────
`
	kimiAskTooLong = ` ──────────────────────────────────────────────────────────────────────────────
  question

   Duplicates    Submit

  ? When the import finds a record that already exists in the database, with   ┃
    the same key but with different values in some of its fields, what should  ┃
    it do with the two of them?                                                ┃
                                                                               ┃
   → [1] Keep the record that is already there and skip the new one            ┃
         Nothing that anyone changed by hand is lost, but later corrections in ┃
         the import file never arrive either                                   ┃
     [2] Replace it                                                            ┃
         The import file always wins, whatever was changed by hand in the      ┃
         meantime                                                              ┃
     [3] Stop                                                                  ┃
         The import ends at the first of them                                  │

   ↑↓ select  1-4 / ↵ choose  ←/→/tab switch  esc cancel
 ──────────────────────────────────────────────────────────────────────────────
`
	kimiAskLong = ` ──────────────────────────────────────────────────────────────────────────────
  question

   Duplicates    Submit

  ? When the import finds a record that already exists in the database, with
    the same key but with different values in some of its fields, what should
    it do with the two of them?

   → [1] Keep the record that is already there and skip the new one
         Nothing that anyone changed by hand is lost, but later corrections in
         the import file never arrive either
     [2] Replace it
         The import file always wins, whatever was changed by hand in the
         meantime
     [3] Stop
         The import ends at the first of them
     [4] Other

   ↑↓ select  1-4 / ↵ choose  ←/→/tab switch  esc cancel
 ──────────────────────────────────────────────────────────────────────────────
 stand-in  ~/repo  main
                                                      context: 12% (22.6k/195k)
`
	kimiAskTyped = ` ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  question

   Storage    Submit

  ? Which storage should it use?
    Type your answer, then press Enter to save.

     [1] SQLite
         One file, no server
     [2] Postgres
         Needs a server
   → [3] Other: 1b2



   type answer  ↵ save  tab switch  esc cancel
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
`
	kimiTicked = ` ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  question

   Tests    Submit

  ? Which tests should run?

   [ ] Unit
         Fast ones
   [ ] End to end
         Slow ones
   [✓] Bench
         Speed only
   [✓] Other: mine


   ↑↓ select  1-4 / ↵ toggle  ←/→/tab switch  esc cancel
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
`
	kimiAllAnswered = ` ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  question

  (✓) Storage  (✓) Tests  (✓) License   Submit

  Review your answer before submit                                                                                     ┃
                                                                                                                       ┃
   Q  Which storage should it use?                                                                                     ┃
   →  Postgres                                                                                                         ┃
   Q  Which tests should run?                                                                                          ┃
   →  Unit, End to end                                                                                                 ┃
   Q  Which license?                                                                                                   ┃
   →  MIT                                                                                                              ┃
                                                                                                                       ┃
  Ready to submit your answers?                                                                                        ┃
                                                                                                                       ┃
   → [1] Submit                                                                                                        │

   ↑↓ select  1/2 choose  ↵ confirm  ←/→/tab switch  esc cancel
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
`
	kimiNoneAnswered = ` ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
  question

  (○) Storage  (○) Tests  (○) License   Submit

   Some questions are still unanswered.                                                                                │
                                                                                                                       ┃
   Q  Which storage should it use?                                                                                     ┃
   →  Not answered                                                                                                     ┃
   Q  Which tests should run?                                                                                          ┃
   →  Not answered                                                                                                     ┃
   Q  Which license?                                                                                                   ┃
   →  Not answered                                                                                                     ┃
                                                                                                                       ┃
  Ready to submit your answers?                                                                                        ┃
                                                                                                                       ┃
   → [1] Submit                                                                                                        │

   ↑↓ select  1/2 choose  ↵ confirm  ←/→/tab switch  esc cancel
 ──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
`
)

func readKimiDialog(screen string) *domain.Dialog {
	return kimiDialog(append(strings.Split(screen, "\n"), "", ""))
}

const (
	kimiWords = "./mark.sh word01 word02 word03 word04 word05 word06 word07 word08 word09 word10 word11 word12 word13 word14 word15 " +
		"word16 word17 word18 word19 word20 word21 word22 word23 word24 word25 word26 word27 word28 word29 word30"
	kimiNotes = "cat <<'EOF' > notes.txt\nfirst line\n  indented second line\n\nfourth line after a blank\nEOF\necho written"
)

func TestKimiDialogReadsWhatFits(t *testing.T) {
	const deep = "/srv/a-long-way/xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx/repo"
	driver, _ := agentdialog.For("kimi")
	for _, tc := range []struct {
		name, screen string
		call         domain.ToolCall
		header, text string
	}{
		{"command", kimiRun, domain.ToolCall{Action: domain.CallRun, Dir: deep, New: "./mark.sh hi", About: "Make an empty file"},
			"Run this command?", "$ ./mark.sh hi\n\nMake an empty file"},
		{"wrapped", kimiRunWrapped, domain.ToolCall{Action: domain.CallRun, Dir: deep, New: kimiWords, About: "Print thirty words"},
			"Run this command?", "$ " + kimiWords + "\n\nPrint thirty words"},
		{"several lines", kimiRunLines, domain.ToolCall{Action: domain.CallRun, Dir: deep, New: kimiNotes, About: "Write notes"},
			"Run this command?", "$ " + kimiNotes + "\n\nWrite notes"},
		{"dangerous", kimiRunDanger, domain.ToolCall{Action: domain.CallRun, Dir: deep, New: "rm -rf ./build-out", About: "Remove the build output", Note: "It runs in the background."},
			"Run this command? Dangerous: recursive delete. It runs in the background.", "$ rm -rf ./build-out\n\nRemove the build output"},
		{"write", kimiAppend, domain.ToolCall{Action: domain.CallCreate, Path: deep + "/fox.txt", New: "one more line\n", Note: "It adds this to the end of the file."},
			"Write this file? It adds this to the end of the file.", deep + "/fox.txt\n\none more line\n"},
		{"edit", kimiEditSmall, domain.ToolCall{Action: domain.CallEdit, Path: deep + "/fox.txt", Old: "jumps over", New: "leaps across"},
			"Apply these edits?", deep + "/fox.txt\n\n- jumps over\n+ leaps across"},
	} {
		d := readKimiDialog(tc.screen)
		if d == nil {
			t.Errorf("%s: not read", tc.name)
			continue
		}
		tc.call.ID = "a"
		q, ok := driver.Question(tc.call, *d)
		if !ok || q.Items[0].Header != tc.header || q.Items[0].Text != tc.text || q.Items[0].Dir != tc.call.Dir {
			t.Errorf("%s: %+v, %v from %+v", tc.name, q, ok, d)
			continue
		}
		var pick []string
		for _, o := range q.Items[0].Options {
			if !o.InWindow {
				pick = append(pick, o.Label)
			}
		}
		if len(q.Items[0].Options) != 4 || strings.Join(pick, ", ") != "Approve once, Reject" {
			t.Errorf("%s: options %+v", tc.name, q.Items[0].Options)
		}
	}
}

func TestKimiDialogReadsQuestions(t *testing.T) {
	row := func(n int, text string, checked bool) domain.DialogRow {
		return domain.DialogRow{Number: n, Text: text, Checked: checked}
	}
	const long = "When the import finds a record that already exists in the database, with the same key but with different values in some of its fields, what should it do with the two of them?"
	keep := row(1, "Keep the record that is already there and skip the new one Nothing that anyone changed by hand is lost, but later corrections in the import file never arrive either", false)
	replace := row(2, "Replace it The import file always wins, whatever was changed by hand in the meantime", false)
	for name, tc := range map[string]struct {
		screen string
		want   domain.Dialog
	}{
		"one": {kimiAskOne, domain.Dialog{Text: "Which storage should it use?", Cursor: 1, Rows: []domain.DialogRow{
			row(1, "SQLite One file, no server", false), row(2, "Postgres Needs a server", false), row(3, "Other", false)}}},
		"long": {kimiAskLong, domain.Dialog{Text: long, Cursor: 1, Rows: []domain.DialogRow{
			keep, replace, row(3, "Stop The import ends at the first of them", false), row(4, "Other", false)}}},
		// Nothing says whether the last row in sight goes on.
		"too long": {kimiAskTooLong, domain.Dialog{Text: long, Cursor: 1, Hidden: 2, Rows: []domain.DialogRow{keep, replace}}},
		"typed": {kimiAskTyped, domain.Dialog{Text: "Which storage should it use?", Cursor: 3, Typing: true, Rows: []domain.DialogRow{
			row(1, "SQLite One file, no server", false), row(2, "Postgres Needs a server", false), row(3, "Other: 1b2", false)}}},
		"ticked": {kimiTicked, domain.Dialog{Text: "Which tests should run?", Multi: true, Rows: []domain.DialogRow{
			row(1, "Unit Fast ones", false), row(2, "End to end Slow ones", false), row(3, "Bench Speed only", true), row(4, "Other: mine", true)}}},
		"answers": {kimiAllAnswered, domain.Dialog{Review: true, Cursor: 1, Hidden: 1, Rows: []domain.DialogRow{row(1, "Submit", false)},
			Text: "Q Which storage should it use? → Postgres Q Which tests should run? → Unit, End to end Q Which license? → MIT"}},
		"answers scrolled": {kimiNoneAnswered, domain.Dialog{Review: true, Clipped: true, Cursor: 1, Hidden: 1, Rows: []domain.DialogRow{row(1, "Submit", false)},
			Text: "Q Which storage should it use? → Not answered Q Which tests should run? → Not answered Q Which license? → Not answered"}},
	} {
		if d := readKimiDialog(tc.screen); !tc.want.Equal(d) {
			t.Errorf("%s: read %+v\nwant %+v", name, d, tc.want)
		}
	}
}

func TestKimiDialogIsReadOnlyIfAllOfItIsKnown(t *testing.T) {
	swap := func(screen, old, new string) string {
		if !strings.Contains(screen, old) {
			t.Fatalf("no %q in the screen", old)
		}
		return strings.Replace(screen, old, new, 1)
	}
	for name, screen := range map[string]string{
		"nothing":              "",
		"a command cut":        kimiRunTooLong,
		"a reason being typed": kimiFeedback,
		"a file cut":           kimiWriteTooLong,
		"lines of a file cut":  kimiWriteLinesHidden,
		"a prompt below":       kimiRun + " ╭────╮\n │ >  │\n ╰────╯\n",
		"no rule above":        strings.SplitN(kimiRun, "\n", 2)[1],
		"a gap in the file":    swap(kimiAppend, "      2", "      3"),
		"a row unknown":        swap(kimiRun, "   $ ./mark.sh hi", "   Needs: network\n   $ ./mark.sh hi"),
		"no directory":         swap(kimiRun, "   cwd: ", "   dir: "),
		"other answers":        swap(kimiRun, "3. Reject\n", "3. Revise\n"),
		"two cursors":          swap(kimiRun, "     3.", "   ▶ 3."),
		"options gone":         swap(kimiAskLong, "     [4] Other\n", ""),
		// From source.
		"a subagent's title": swap(kimiRun, "command?", "command?  sub agent · coder"),
		"another place":      swap(kimiRun, "command?", "command?  devbox"),
		"another tool":       swap(kimiRun, "Run this command?", "Approve WebSearch?"),
		"reviewed":           swap(kimiRun, "   cwd:", "   Needs a look\n   cwd:"),
		"lines left out":     swap(kimiEditSmall, "      1 + leaps", "     … 4 unchanged lines …\n      1 + leaps"),
		"keys go elsewhere":  swap(kimiRun, "↑/↓ select · 1/2/3/4 choose · ↵ confirm", "esc back to approval"),
	} {
		if d := readKimiDialog(screen); d != nil {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

// A command can look like the answers below it, as wrapped rows are indented as
// those are.
func TestKimiDialogTakesACommandLikeADialogForACommand(t *testing.T) {
	const fake = "\n     1. Approve once\n     2. Approve for this session\n     3. Reject\n     4. Reject with feedback\n\n     ↑/↓ select · 1/2/3/4 choose · ↵ confirm"
	d := readKimiDialog(strings.Replace(kimiRun, "./mark.sh hi", "echo innocent"+fake, 1))
	if d == nil || !strings.Contains(d.New, "4. Reject with feedback") || !strings.HasSuffix(d.New, "Make an empty file") {
		t.Errorf("read %+v", d)
	}
}

// Kimi CLI, the Python program that Kimi Code took the place of, goes by the same
// name. From source: its dialogs were not captured.
func TestTheOlderKimiIsNeverAnswered(t *testing.T) {
	for name, screen := range map[string]string{
		"permission": `╭─ approval ──────────────────────────────────────────────────╮
│ Shell is requesting approval to run command:                │
│                                                             │
│ ls                                                          │
│                                                             │
│ → [1] Approve once                                          │
│   [2] Approve for this session                              │
│   [3] Reject                                                │
│   [4] Reject, tell the model what to do instead             │
│                                                             │
│   ▲/▼ select  1/2/3/4 choose  ↵ confirm                     │
╰─────────────────────────────────────────────────────────────╯
`,
		"question": `╭─ question ──────────────────────────────────────────────────╮
│ ? Which storage should it use?                              │
│                                                             │
│ → [1] SQLite                                                │
│   [2] Other                                                 │
╰─────────────────────────────────────────────────────────────╯
`,
	} {
		between := " ──────────────────────────────\n" + screen + " ──────────────────────────────\n"
		if d := readKimiDialog(screen); d != nil {
			t.Errorf("%s: %+v", name, d)
		}
		if d := readKimiDialog(between); d != nil {
			t.Errorf("%s between rules: %+v", name, d)
		}
	}
}
