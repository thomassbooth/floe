package agentdialog

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func codexShown(command string, rows ...string) domain.Dialog {
	d := domain.Dialog{Action: domain.CallRun, Title: "Run?", Text: "$ " + command, New: command, Cursor: 1}
	for i, r := range rows {
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: r})
	}
	return d
}

const (
	proceed = "Yes, proceed"
	prefix  = "Yes, and don't ask again for commands that start with "
	tell    = "No, and tell Codex what to\ndo differently"
)

func TestCodexsOptionsHaveToBeKnown(t *testing.T) {
	const command = "ls /tmp/one - two\necho b"
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: command}
	for name, tc := range map[string]struct {
		rows []string
		want bool
	}{
		"all":                    {[]string{proceed, prefix + "`ls /tmp/one`", tell}, true},
		"without a prefix":       {[]string{proceed, tell}, true},
		"to go on without it":    {[]string{proceed, "No, continue without running it", tell}, true},
		"the last out of sight":  {[]string{proceed, prefix + "`ls`"}, false},
		"the first out of sight": {[]string{prefix + "`ls`", tell}, false},
		"only one":               {[]string{proceed}, false},
		"a prefix cut short":     {[]string{proceed, prefix + "`ls /tmp", tell}, false},
		"for this session":       {[]string{proceed, "Yes, and allow these permissions for this session", tell}, false},
		"unknown":                {[]string{proceed, "Yes, and everything else", tell}, false},
	} {
		if q, ok := (codex{}).Question(call, codexShown(command, tc.rows...)); ok != tc.want {
			t.Errorf("%s: %+v, %v", name, q, ok)
		}
	}
	if _, ok := (codex{}).Question(domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: "ls"}, codexShown(command, proceed, tell)); ok {
		t.Error("another command passes")
	}
}

// A wrapped row does not say whether there was a space, which can change what
// it allows.
func TestAWrappedPrefixHasTheSpacesOfTheCommand(t *testing.T) {
	const command = "ls /tmp/one- two/three 'a b'"
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: command}
	for shown, want := range map[string]domain.QuestionOption{
		"start with\n`ls /tmp/one-`":        {Label: prefix + "`ls /tmp/one-`"},
		"start with `ls /tmp/one-\ntwo/`":   {Label: prefix + "`ls /tmp/one- two/`"},
		"start with `ls /tmp/one- two/\nt`": {Label: prefix + "`ls /tmp/one- two/t`"},
		// Quoted in another way, it cannot be told.
		"start with `ls /tmp/one- two/three\n\"a b\"`": {Label: prefix + "`ls /tmp/one- two/three \"a b\"`", InWindow: true},
	} {
		q, ok := (codex{}).Question(call, codexShown(command, proceed, "Yes, and don't ask again for commands that "+shown, tell))
		if !ok || q.Items[0].Options[1] != want {
			t.Errorf("%q: %+v, %v", shown, q, ok)
			continue
		}
		d := codexShown(command, proceed, "Yes, and don't ask again for commands that "+shown, tell)
		if err := q.Check([]domain.Answer{{Picks: []int{2}}}); (err != nil) != want.InWindow {
			t.Errorf("%q: picking it: %v", shown, err)
		}
		step, err := codex{}.Plan(q, []domain.Answer{{Picks: []int{3}}}).Next(d)
		if err != nil || step.Key.Text != "3" || !step.Final {
			t.Errorf("%q: types %+v, %v", shown, step, err)
		}
	}
}

// The dialog does not say where, so floe has to.
func TestCodexsQuestionSaysWhereTheCommandRuns(t *testing.T) {
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: "rm -rf build"}
	d := codexShown(call.New, proceed, tell)
	if q, ok := (codex{}).Question(call, d); !ok || q.Items[0].Dir != "/tmp" {
		t.Errorf("%+v, %v", q, ok)
	}
	call.Dir = ""
	if q, ok := (codex{}).Question(call, d); ok {
		t.Errorf("without a directory it asks %+v", q)
	}
}
