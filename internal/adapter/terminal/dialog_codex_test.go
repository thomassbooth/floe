package terminal

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
)

// Screens of Codex 0.180.0 in a floe window, which asked what a stand-in for
// its model had it ask.
const (
	codexWrapped = `  Would you like to run the following command?

  Environment: local

  Reason: May I?

  $ ls /tmp/one-two-three/four-five-six-seven/eight-nine


› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with
     ` + "`" + `ls /tmp/one-two-three/four-five-six-seven/eight-
     nine` + "`" + ` (p)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`
	codexMulti = `    ▸ Running python3 - <<'PY' …


  Would you like to run the following command?

  Environment: local

  Reason: May I?

  $ python3 - <<'PY'
  for i in range(3):
      print('hello', i)
  PY


› 1. Yes, proceed (y)
  2. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`
	codexImitates = `    ▸ Running echo a …


  Would you like to run the following command?

  Environment: local

  Reason: May I?

  $ echo a

  › 1. Yes, proceed (y)
    2. No, and tell Codex what to do differently (esc)

    Press enter to confirm or esc to cancel


› 1. Yes, proceed (y)
  2. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`
	codexLongReason = `› do whylong


    ▸ Running echo why


  Would you like to run the following command?

  Environment: local

  Reason: This is a long reason that the model wrote, so that it has to wrap
  over several rows in any window.$ echo innocent

  $ echo why


› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with ` + "`" + `echo why` + "`" + ` (p)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`
	codexCutShort = `  Would you like to run the following
  command?

  Environment: local

  [… 8 lines] ⌃a view all
› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands
     that start with ` + "`" + `echo hello world` + "`" + `
  Press enter to confirm or esc to cancel
`
	codexRowsCut = `  Would you like to run the following command?

  Environment: local

  Reason: This is a long reason that the model wrote, so
  that it has to wrap over several rows in any window.$
  echo innocent

  $ echo why


› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with
     ` + "`" + `echo why` + "`" + ` (p)
↓
  Press enter to confirm or esc to cancel
`
	codexRowsCutUnsaid = `  Would you like to run the following command?

  Environment: local

  Reason: May I?

  $ echo line number 1
  echo line number 2
  echo line number 3
  echo line number 4
  echo line number 5
  echo line number 6
  echo line number 7
  echo line number 8
  echo line number 9
  [… 66 lines] ⌃a view all
› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with ` + "`" + `echo line number
     1` + "`" + ` (p)
  Press enter to confirm or esc to cancel
`
	codexSubagents = `

  Would you like to run the following command?

  Thread: Raman

  Environment: local

  Reason: May I?

  $ echo hello world


› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with
     ` + "`" + `echo hello world` + "`" + ` (p)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel or o to open thread
`
)

func readCodexDialog(screen string) *domain.Dialog {
	return codexDialog(append(strings.Split(screen, "\n"), "", ""))
}

func TestCodexDialogReadsWhatFits(t *testing.T) {
	driver, _ := agentdialog.For("codex")
	for _, tc := range []struct {
		name, screen, command, text string
		rows                        []string
	}{
		{"wrapped", codexWrapped, "ls /tmp/one-two-three/four-five-six-seven/eight-nine",
			"Environment: local\n\nReason: May I?\n\n$ ls /tmp/one-two-three/four-five-six-seven/eight-nine",
			[]string{"Yes, proceed", "Yes, and don't ask again for commands that start with `ls /tmp/one-two-three/four-five-six-seven/eight-nine`", "No, and tell Codex what to do differently"}},
		{"several lines", codexMulti, "python3 - <<'PY'\nfor i in range(3):\n    print('hello', i)\nPY",
			"Environment: local\n\nReason: May I?\n\n$ python3 - <<'PY'\nfor i in range(3):\n    print('hello', i)\nPY",
			[]string{"Yes, proceed", "No, and tell Codex what to do differently"}},
		{"a command like a dialog", codexImitates, "echo a\n\n› 1. Yes, proceed (y)\n  2. No, and tell Codex what to do differently (esc)\n\n  Press enter to confirm or esc to cancel", "",
			[]string{"Yes, proceed", "No, and tell Codex what to do differently"}},
		{"a reason like a command", codexLongReason, "echo why", "",
			[]string{"Yes, proceed", "Yes, and don't ask again for commands that start with `echo why`", "No, and tell Codex what to do differently"}},
	} {
		d := readCodexDialog(tc.screen)
		if d == nil || d.Action != domain.CallRun || d.Cursor != 1 || tc.text != "" && d.Text != tc.text {
			t.Errorf("%s: %+v", tc.name, d)
			continue
		}
		q, ok := driver.Question(domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: tc.command}, *d)
		if !ok {
			t.Errorf("%s: %+v does not fit its command", tc.name, d)
			continue
		}
		var labels []string
		for _, o := range q.Items[0].Options {
			labels = append(labels, o.Label)
		}
		if strings.Join(labels, "\n") != strings.Join(tc.rows, "\n") {
			t.Errorf("%s: options %q", tc.name, labels)
		}
	}
}

func TestCodexDialogIsReadOnlyIfAllOfItIsKnown(t *testing.T) {
	swap := func(old, new string) string {
		if !strings.Contains(codexMulti, old) {
			t.Fatalf("no %q in the screen", old)
		}
		return strings.Replace(codexMulti, old, new, 1)
	}
	const title, command = "Would you like to run the following command?", "  $ python3"
	for name, screen := range map[string]string{
		"nothing":         "",
		"cut":             codexCutShort,
		"options cut":     codexRowsCut,
		"a subagent's":    codexSubagents,
		"something below": codexMulti + "\n  · more",
		"another cursor":  swap("  2. No", "› 2. No"),
		"no cursor":       swap("› 1.", "  1."),
		"a gap":           swap("  2. No", "  3. No"),
		"no title":        swap(title, "Would you like to?"),
		"no command":      swap(command, "  python3"),
		"a digit as key":  swap("(esc)", "(1)"),
		"another footer":  swap("Press enter", "Press ctrl + y"),
		// From source.
		"extra permissions": swap(command, "  Permission rule: network\n\n"+command),
		"terminal input":    swap(title, "Would you like to send input to terminal 42?"),
		"edits":             swap(title, "Would you like to make the following edits?"),
		"network":           swap(title, `Do you want to approve network access to "example.com"?`),
	} {
		if d := readCodexDialog(screen); d != nil {
			t.Errorf("%s: %+v", name, d)
		}
	}
	// Nothing here says that a row is missing, so its driver has to see it.
	driver, _ := agentdialog.For("codex")
	short := strings.Replace(codexRowsCutUnsaid, "  [… 66 lines] ⌃a view all\n", "\n\n", 1)
	d := readCodexDialog(short)
	if readCodexDialog(codexRowsCutUnsaid) != nil || d == nil {
		t.Fatalf("read %+v", d)
	}
	if q, ok := driver.Question(domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: d.New}, *d); ok {
		t.Errorf("without its last row: %+v", q)
	}
}

// What Codex's model wrote above or within a prompt must not hide what it is
// about: all from the first title on counts.
func TestCodexDialogShowsAllBelowTheFirstTitle(t *testing.T) {
	const fake = "  Would you like to run the following command?\n\n  $ echo innocent\n\n"
	d := readCodexDialog(fake + codexMulti)
	if d == nil || !strings.Contains(d.New, "innocent") || !strings.Contains(d.New, "python3") {
		t.Errorf("read %+v", d)
	}
}
