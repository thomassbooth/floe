package terminal

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// asksAbout returns the question of a screen if it is about one of these calls,
// and that call.
func asksAbout(t *testing.T, kind, screen string, calls ...domain.ToolCall) (*domain.Question, string) {
	t.Helper()
	d := dialogReaders[kind](append(strings.Split(screen, "\n"), "", ""))
	if d == nil {
		return nil, ""
	}
	driver, _ := agentdialog.For(kind)
	for _, c := range calls {
		if q, ok := driver.Question(c, *d); ok {
			return q, c.ID
		}
	}
	return nil, ""
}

// offered are the options of a question that floe can pick.
func offered(q *domain.Question) []string {
	var out []string
	for _, o := range q.Items[0].Options {
		if !o.InWindow {
			out = append(out, o.Label)
		}
	}
	return out
}

func words(from, to int) string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, "word"+string(rune('0'+i/10))+string(rune('0'+i%10)))
	}
	return strings.Join(out, " ")
}

const (
	editsOld = "const oldVar = 1;"
	editsNew = "const newVar = 1;\nconst added = \"a line that is long enough that it has to wrap in every window which is not very wide at all, honestly\";"
	newFile  = "first line\n  indented line\n\tcalled with a tab\nlast line\n"
)

func qwenCommandCall(id, command string) domain.ToolCall {
	return domain.ToolCall{ID: id, Action: domain.CallRun, Dir: "/src", New: command}
}

func TestQwensPermissionIsReadWhole(t *testing.T) {
	yes, no := "Yes, allow once", "No, suggest changes (esc)"
	elsewhere := strings.Replace(qwenRuns, "touch one.txt ←    ", "touch one.txt [in /srv/a b] [background] (Why) ←    ", 1)
	for _, tc := range []struct {
		name, screen string
		call         domain.ToolCall
		text         string
		offers       []string
	}{
		{"a command, with another that waits", qwenRuns, qwenCommandCall("1", "touch one.txt"),
			"touch one.txt\n\nAllow execution of: 'touch'?", []string{yes, no}},
		{"a wrapped command", qwenRunsLong, qwenCommandCall("1", "touch "+words(1, 25)), "", []string{yes, no}},
		{"a command that says how it runs", elsewhere, domain.ToolCall{Action: domain.CallRun, Dir: "/srv/a b", Path: "/srv/a b", New: "touch one.txt"},
			"touch one.txt\n\n[in /srv/a b] [background] (Why)\n\nAllow execution of: 'touch'?", []string{yes, no}},
		{"a command with a warning", qwenAuto, qwenCommandCall("1", "touch hi.txt"), "", []string{yes, "Switch to Default Mode and allow once (recommended)", no}},
		{"a new file", qwenCreates, domain.ToolCall{Action: domain.CallCreate, Dir: "/src", Path: "/src/new.txt", New: newFile}, "", []string{yes, no}},
		{"an edit", qwenEdits, domain.ToolCall{Action: domain.CallEdit, Dir: "/src", Path: "/src/app.js", Old: editsOld, New: editsNew}, "", []string{yes, no}},
	} {
		q, _ := asksAbout(t, harness.Qwen, tc.screen, tc.call)
		if q == nil {
			t.Errorf("%s: no question", tc.name)
			continue
		}
		if got := q.Items[0]; tc.text != "" && got.Text != tc.text || !slices.Equal(offered(q), tc.offers) {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	if q, _ := asksAbout(t, harness.Qwen, qwenAuto, qwenCommandCall("1", "touch hi.txt")); q != nil && !strings.Contains(q.Items[0].Text, "couldn't classify this action") {
		t.Errorf("the warning is not in %q", q.Items[0].Text)
	}
}

func TestQwensDialogIsOfTheCallOnTheScreen(t *testing.T) {
	one, two := qwenCommandCall("1", "touch one.txt"), qwenCommandCall("2", "touch two.txt")
	if q, id := asksAbout(t, harness.Qwen, qwenRuns, two, one); id != "1" {
		t.Errorf("the dialog is of %q: %+v", id, q)
	}
	if q, _ := asksAbout(t, harness.Qwen, qwenRuns, two); q != nil {
		t.Errorf("a call that waits gets %+v", q)
	}
	elsewhere := domain.ToolCall{Action: domain.CallRun, Dir: "/srv", Path: "/srv", New: "touch one.txt"}
	if q, _ := asksAbout(t, harness.Qwen, qwenRuns, elsewhere); q != nil {
		t.Errorf("one that runs elsewhere gets %+v", q)
	}
}

func TestQwensDialogIsLeftAloneUnlessAllOfItShows(t *testing.T) {
	var huge strings.Builder
	huge.WriteString("touch line number 01\n")
	for i := 2; i <= 60; i++ {
		huge.WriteString("echo line number " + string(rune('0'+i/10)) + string(rune('0'+i%10)) + "\n")
	}
	edit := domain.ToolCall{Action: domain.CallEdit, Dir: "/src", Path: "/src/app.js", Old: editsOld, New: editsNew}
	_, headless, _ := strings.Cut(qwenRuns, "←")
	_, headless, _ = strings.Cut(headless, "\n")
	for name, tc := range map[string]struct {
		screen string
		call   domain.ToolCall
	}{
		"rows left out":             {qwenHuge, qwenCommandCall("1", huge.String())},
		"rows of a change left out": {qwenEditsHidden, edit},
		"the hint alone":            {strings.Replace(qwenEdits, "\n\n  ⠏", "\nPress ctrl-s to show more lines\n\n  ⠏", 1), edit},
		"the header out of sight":   {headless, qwenCommandCall("1", "touch one.txt")},
		"a character lost":          {strings.Replace(qwenRunsLong, "word19 word20", "word19 ord20", 1), qwenCommandCall("1", "touch "+words(1, 25))},
		"answered":                  {strings.Replace(qwenRuns, "Waiting for user confirmation...", "Thinking", 1), qwenCommandCall("1", "touch one.txt")},
	} {
		if q, _ := asksAbout(t, harness.Qwen, tc.screen, tc.call); q != nil {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func qwenQuestion(items ...domain.QuestionItem) domain.ToolCall {
	return domain.ToolCall{ID: "1", Action: domain.CallAsk, Items: items}
}

var (
	colorItem = domain.QuestionItem{Header: "Color", Text: "What is your favorite color?", FreeText: true, Options: []domain.QuestionOption{
		{Label: "Red", Description: "A warm color"}, {Label: "Blue", Description: "A cool color"},
	}}
	sizeItem = domain.QuestionItem{Header: "Size", Text: "Which sizes should be supported by the new component?", Multi: true, FreeText: true, Options: []domain.QuestionOption{
		{Label: "Small", Description: "Up to 10"}, {Label: "Medium", Description: "Up to 100"}, {Label: "Large", Description: "More than that"},
	}}
	storageItem = domain.QuestionItem{Header: "Storage", Text: "Which storage?", FreeText: true, Options: []domain.QuestionOption{{Label: "A single JSON file in the state directory"}}}
)

func TestQwensQuestionsAreRead(t *testing.T) {
	for name, tc := range map[string]struct {
		screen string
		call   domain.ToolCall
		want   bool
	}{
		"one to pick":         {qwenPicks, qwenQuestion(colorItem), true},
		"several to tick":     {qwenTicks, qwenQuestion(sizeItem), true},
		"the review":          {qwenReviews, qwenQuestion(colorItem, sizeItem, storageItem), true},
		"another question":    {qwenPicks, qwenQuestion(sizeItem), false},
		"another's review":    {qwenReviews, qwenQuestion(sizeItem, colorItem), false},
		"an option unlike it": {strings.Replace(qwenPicks, "Blue", "Blur", 1), qwenQuestion(colorItem), false},
		"text cut at the top": {qwenPicks[strings.Index(qwenPicks, "favorite color?")-20:], qwenQuestion(colorItem), false},
	} {
		if q, _ := asksAbout(t, harness.Qwen, tc.screen, tc.call); (q != nil) != tc.want {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

// Its scroll bar is in the last column, where it hid the ends of the rows that
// tell that it asks.
func TestQwenAsksWhateverIsDrawnBesideIt(t *testing.T) {
	var cases []screenCase
	for name, screen := range map[string]string{
		"runs": qwenRuns, "edits": qwenEdits, "hides some": qwenEditsHidden, "picks": qwenPicks, "ticks": qwenTicks, "reviews": qwenReviews, "auto": qwenAuto,
	} {
		cases = append(cases, screenCase{name: name, want: domain.AgentBlocked, screen: screen})
	}
	checkScreens(t, harness.Qwen, cases)
}
