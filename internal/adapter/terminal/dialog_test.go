package terminal

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
)

// Screens of Claude Code 2.1.355 in a floe window. The rules across them are
// as floe's emulator draws them, which repeats the wrong character.
const (
	screenChoice = `❯ Ask me something. 1. Yes

─llllllllllllllllllllllllllllllllllllllllllllllllllll─
  Ask  Library x   Features   Other   Submit

  │ Which ` + "`library`" + ` should we *really* use, given
  │ everything that we know?
  ❯ 1. Alpha beta gamma delta epsilon zeta eta
       The first and oldest library
  +2 more options
  ←/→ to switch · enter to select · esc to cancel
`
	screenMulti = `─                                                                            ─
  Ask  Library ✔   Features ✔   Submit

  Which features do you want?
    1. [✔] One
           first
    2. [ ] Two
           second
    3. [ ] Type something else
  ❯    Next

  ↑/↓ to navigate · enter to confirm · esc to cancel
`
	screenMultiClipped = `─llllllllllllllllllllllllllllllllllllllllllllllllllllll─
  Ask  Library x ✔   Features ✔   Other   Submit

  Which features do you want?
  ❯ 4. [✔] a fourth thing that is rather long and has
           to wrap over two lines
       Next
  +3 more options · Option 4 selected
  enter to confirm · ctrl+g to edit in VS Code · esc
  to cancel
`
	screenReview = `  Ask  Library x ✔   Features ✔   Other ✔   Submit

  Library x:  Alpha
  Features:   a fourth thing that is rather long and
              has to wrap over two lines
  Other:      No

  ❯ 1. Submit answers
    2. Cancel
 ↑ 1 more line
  ←/→ to switch · enter to select · esc to cancel
`
	screenBash = `⏺ Bash

─5555555555555555555555555555555555555555555555555555555555555555555555555555─
 Bash command
 Append three numbered lines to long.txt
╌ssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssssss╌
 │ for i in 1 2 3; do
 │   echo "this is a long line of a harmless command that will wrap in the
 │  window: $i" >> long.txt
 │ done
╌5555555555555555555555555555555555555555555555555555555555555555555555555555╌
 A variable in this command can't be checked before it runs

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and switch to accept edits (auto-approve file edits and common
      file commands) for this session (shift+tab)
   3. No

 tab to amend · ctrl+x r to report unwanted prompt · esc to cancel
`
	screenEdit = `─))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))─
 Edit file
 b.txt
╌tttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttttt╌
 1 -hello
 1 +goodbye to all of this and whatever else there may be in the file that ma
   kes it wrap
 2
 3  end
╌                                                                            ╌
 Do you want to make this edit to b.txt?
 ❯ 1. Yes
   2. No

 tab to amend · ctrl+x r to report unwanted prompt · esc to cancel
`
)

func readDialog(t *testing.T, screen string) *domain.Dialog {
	t.Helper()
	return claudeDialog(append(strings.Split(screen, "\n"), "", ""))
}

func TestClaudeDialogReadsQuestions(t *testing.T) {
	for _, tc := range []struct {
		name, screen string
		want         domain.Dialog
	}{
		{"cut short", screenChoice, domain.Dialog{
			Text: "Which `library` should we *really* use, given everything that we know?", Hidden: 2, Cursor: 1,
			Rows: []domain.DialogRow{{Number: 1, Text: "Alpha beta gamma delta epsilon zeta eta The first and oldest library"}},
		}},
		{"several options", screenMulti, domain.Dialog{
			Text: "Which features do you want?", Multi: true, Cursor: domain.DialogSubmit,
			Rows: []domain.DialogRow{{Number: 1, Text: "One first", Checked: true}, {Number: 2, Text: "Two second"}, {Number: 3, Text: "Type something else"}},
		}},
		{"scrolled down", screenMultiClipped, domain.Dialog{
			Text: "Which features do you want?", Multi: true, Hidden: 3, Cursor: 4,
			Rows: []domain.DialogRow{{Number: 4, Text: "a fourth thing that is rather long and has to wrap over two lines", Checked: true}},
		}},
		{"review", screenReview, domain.Dialog{
			Text:   "Library x:  Alpha Features:   a fourth thing that is rather long and has to wrap over two lines Other:      No",
			Review: true, Clipped: true, Cursor: 1,
			Rows: []domain.DialogRow{{Number: 1, Text: "Submit answers"}, {Number: 2, Text: "Cancel"}},
		}},
	} {
		if got := readDialog(t, tc.screen); !got.Equal(&tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

func TestClaudeDialogReadsPermissions(t *testing.T) {
	d := readDialog(t, screenBash)
	if d == nil || d.Action != domain.CallRun || d.Title != "Bash command" || len(d.Rows) != 3 || d.Cursor != 1 ||
		d.Rows[1].Text != "Yes, and switch to accept edits (auto-approve file edits and common file commands) for this session (shift+tab)" ||
		!strings.HasPrefix(d.New, "for i in 1 2 3; do\n") || !strings.Contains(d.Text, "can't be checked") || !strings.HasSuffix(d.Text, "Do you want to proceed?") {
		t.Fatalf("bash: %+v", d)
	}
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, New: "for i in 1 2 3; do\n  echo \"this is a long line of a harmless command that will wrap in the window: $i\" >> long.txt\ndone"}
	driver, _ := agentdialog.For("claude")
	if _, ok := driver.Question(call, *d); !ok {
		t.Error("the dialog should fit its command")
	}
	d = readDialog(t, screenEdit)
	if d == nil || d.Action != domain.CallEdit || d.Path != "b.txt" || d.Old != "hello\n\nend\n" ||
		d.New != "goodbye to all of this and whatever else there may be in the file that ma\n  kes it wrap\n\nend\n" {
		t.Fatalf("edit: %+v", d)
	}
}

func TestClaudeDialogReadsOnlyWhatItKnows(t *testing.T) {
	swap := func(screen, old, new string) string {
		if !strings.Contains(screen, old) {
			t.Fatalf("no %q in the screen", old)
		}
		return strings.Replace(screen, old, new, 1)
	}
	for name, screen := range map[string]string{
		"nothing":                  "",
		"its prompt":               "────\n❯ \n────\n  ⏸ manual mode on",
		"something below":          screenBash + "$ ",
		"a subagent's":             swap(screenBash, " Bash command", " Bash command · from the Explore agent"),
		"another tool's":           swap(screenBash, " Bash command", " Fetch"),
		"a note being added":       swap(screenBash, " tab to amend ·", ""),
		"its title scrolled off":   strings.Join(strings.Split(screenBash, "\n")[4:], "\n"),
		"an unknown row":           swap(screenMulti, "  ❯    Next", "  Continuing in 20s\n  ❯    Next"),
		"no question":              swap(screenMulti, "  Which features do you want?\n", ""),
		"an unknown question page": swap(screenMulti, "  Ask  ", "  Told  "),
	} {
		if d := readDialog(t, screen); d != nil {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if dialogReaders["codex"] != nil {
		t.Error("only Claude Code's dialogs are known")
	}
}
