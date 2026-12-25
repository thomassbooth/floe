package agentdialog

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func geminiShown(action domain.CallAction, path, body string, rows ...string) domain.Dialog {
	d := domain.Dialog{Action: action, Title: "Shell", Path: path, Text: body + "\n\nAllow?", New: body, Cursor: 1}
	if len(rows) == 0 {
		rows = []string{geminiYes, "Allow for this session", geminiNo}
	}
	for i, r := range rows {
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: r})
	}
	return d
}

func TestGeminisQuestionSaysWhatTheDialogLeavesOut(t *testing.T) {
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: "touch a", Note: "is_background: true"}
	d := geminiShown(domain.CallRun, "", "touch a")
	q, ok := (gemini{}).Question(call, d)
	if !ok || q.Items[0].Dir != "/tmp" || q.Items[0].Text != "touch a\n\nNot in the window: is_background: true\n\nAllow?" {
		t.Fatalf("%+v, %v", q, ok)
	}
	for i, want := range []bool{false, true, false} {
		if got := q.Items[0].Options[i].InWindow; got != want {
			t.Errorf("option %d is in the window: %v", i+1, got)
		}
	}
	p := gemini{}.Plan(q, []domain.Answer{{Picks: []int{3}}})
	if step, err := p.Next(d); err != nil || step.Key.Text != "3" || !step.Final {
		t.Errorf("types %+v, %v", step, err)
	}
	if step, err := p.Next(geminiShown(domain.CallRun, "", "touch b")); err != ErrOtherScreen {
		t.Errorf("for another command it types %+v, %v", step, err)
	}
	call.Dir = ""
	if q, ok := (gemini{}).Question(call, d); ok {
		t.Errorf("without a directory it asks %+v", q)
	}
}

func TestGeminisOptionsHaveToBeKnown(t *testing.T) {
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/tmp", New: "touch a"}
	for name, rows := range map[string][]string{
		"the last out of sight":  {geminiYes, "Allow for this session"},
		"the first out of sight": {"Allow for this session", geminiNo},
		"only one":               {geminiYes},
	} {
		if q, ok := (gemini{}).Question(call, geminiShown(domain.CallRun, "", "touch a", rows...)); ok {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

// Gemini CLI shortens a path of more than 35 characters, so floe shows all of it.
func TestGeminisQuestionHasTheWholePath(t *testing.T) {
	for _, tc := range []struct {
		action       domain.CallAction
		file, header string
		want         string
	}{
		{domain.CallCreate, "/src/a.txt", "a.txt", "a.txt"},
		{domain.CallCreate, "a.txt", "a.txt", "a.txt"},
		{domain.CallCreate, "/etc/a.txt", "/etc/a.txt", "/etc/a.txt"},
		{domain.CallCreate, "/src/sub/some/very/long/name/with/deep.txt", "sub/.../name/with/deep.txt", "sub/some/very/long/name/with/deep.txt"},
		{domain.CallCreate, "/src/sub/some/very/long/name/with/deep.txt", "sub/.../name/with/other.txt", ""},
		{domain.CallCreate, "/src/sub/a.txt", "a.txt", ""},
		{domain.CallCreate, "/src/a.txt", "a.t…", ""},
		{domain.CallEdit, "/src/a.js", "a.js: x => y", "a.js"},
		{domain.CallEdit, "/src/sub/one/two/a.js", "sub/.../a.js: x... => y", "sub/one/two/a.js"},
		{domain.CallEdit, "/src/b.js", "a.js: b.js: => y", ""},
	} {
		call := domain.ToolCall{ID: "a", Action: tc.action, Dir: "/src", Path: tc.file, New: "x"}
		d := geminiShown(tc.action, tc.header, "x")
		q, ok := (gemini{}).Question(call, d)
		if ok != (tc.want != "") || ok && q.Items[0].Text != tc.want+"\n\nx\n\nAllow?" {
			t.Errorf("%s as %q: %+v, %v", tc.file, tc.header, q, ok)
			continue
		}
		if ok && !(gemini{}).Plan(q, []domain.Answer{{Picks: []int{1}}}).Shows(d) {
			t.Errorf("%s as %q does not show its own question", tc.file, tc.header)
		}
	}
}
