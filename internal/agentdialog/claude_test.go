package agentdialog

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestTheDriversAreOfKnownHarnesses(t *testing.T) {
	for name := range drivers {
		if _, ok := harness.Named(name); !ok {
			t.Errorf("drivers has %q, which is not in internal/harness", name)
		}
	}
}

func colors() domain.ToolCall {
	return domain.ToolCall{ID: "call", Action: domain.CallAsk, Items: []domain.QuestionItem{{
		Header: "Color", Text: "Which color?", FreeText: true,
		Options: []domain.QuestionOption{{Label: "Red", Description: "warm"}, {Label: "Blue"}},
	}}}
}

func colorsShown() domain.Dialog {
	return domain.Dialog{Action: domain.CallAsk, Text: "Which  color?", Cursor: 1, Rows: []domain.DialogRow{
		{Number: 1, Text: "Red warm"}, {Number: 2, Text: "Blue"}, {Number: 3, Text: "Type something else"},
	}}
}

func TestAQuestionHasToFitWhatTheWindowShows(t *testing.T) {
	if q, ok := (claude{}).Question(colors(), colorsShown()); !ok || q.Kind != domain.QuestionChoice || q.ID == "" {
		t.Fatalf("question: %+v, %v", q, ok)
	}
	for name, change := range map[string]func(*domain.ToolCall, *domain.Dialog){
		"another question":  func(_ *domain.ToolCall, d *domain.Dialog) { d.Text = "Which colour?" },
		"another option":    func(_ *domain.ToolCall, d *domain.Dialog) { d.Rows[1].Text = "Green" },
		"an option less":    func(_ *domain.ToolCall, d *domain.Dialog) { d.Rows = d.Rows[:2] },
		"rows out of sight": func(_ *domain.ToolCall, d *domain.Dialog) { d.Hidden = 1 },
		"ticks":             func(_ *domain.ToolCall, d *domain.Dialog) { d.Multi = true },
		"a permission":      func(_ *domain.ToolCall, d *domain.Dialog) { d.Action = domain.CallRun },
		"the same twice":    func(c *domain.ToolCall, _ *domain.Dialog) { c.Items = append(c.Items, c.Items[0]) },
	} {
		c, d := colors(), colorsShown()
		change(&c, &d)
		if q, ok := (claude{}).Question(c, d); ok {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestAPermissionHasToFitItsCall(t *testing.T) {
	rows := []domain.DialogRow{{Number: 1, Text: "Yes"}, {Number: 2, Text: "No"}}
	run := domain.Dialog{Action: domain.CallRun, Title: "Bash command", Text: "rm a\nProceed?", New: "rm a", Rows: rows}
	edit := domain.Dialog{Action: domain.CallEdit, Path: "b.txt", Text: "b.txt ...", Old: "x\nold\n", New: "x\nnew\n", Rows: rows}
	for _, tc := range []struct {
		name string
		c    domain.ToolCall
		d    domain.Dialog
		want bool
	}{
		{"command", domain.ToolCall{Action: domain.CallRun, New: "rm a"}, run, true},
		{"longer command", domain.ToolCall{Action: domain.CallRun, New: "rm a b"}, run, false},
		{"hidden character", domain.ToolCall{Action: domain.CallRun, New: "rm a\u200b"}, run, false},
		{"no command", domain.ToolCall{Action: domain.CallRun}, run, false},
		{"edit", domain.ToolCall{Action: domain.CallEdit, Path: "/w/b.txt", Old: "old", New: "new"}, edit, true},
		{"another file", domain.ToolCall{Action: domain.CallEdit, Path: "/w/bb.txt", Old: "old", New: "new"}, edit, false},
		{"another change", domain.ToolCall{Action: domain.CallEdit, Path: "/w/b.txt", Old: "old", New: "newer"}, edit, false},
	} {
		if _, ok := (claude{}).Question(tc.c, tc.d); ok != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, ok, tc.want)
		}
	}
	a, _ := (claude{}).Question(domain.ToolCall{ID: "1", Action: domain.CallRun, New: "rm a"}, run)
	run.Text = "rm a\nCareful!\nProceed?"
	b, _ := (claude{}).Question(domain.ToolCall{ID: "1", Action: domain.CallRun, New: "rm a"}, run)
	c, _ := (claude{}).Question(domain.ToolCall{ID: "2", Action: domain.CallRun, New: "rm a"}, run)
	if a.ID == b.ID || b.ID == c.ID {
		t.Errorf("ids %s, %s, %s should differ", a.ID, b.ID, c.ID)
	}
}

// Where only one option fits on the screen, each has to come into view
// before the answer is submitted.
func TestAnAnswerLooksAtOptionsOutOfSight(t *testing.T) {
	it := domain.QuestionItem{Text: "Which?", Multi: true, FreeText: true, Options: []domain.QuestionOption{{Label: "a"}, {Label: "b"}}}
	q := &domain.Question{Kind: domain.QuestionChoice, Items: []domain.QuestionItem{it}}
	boxes := []bool{false, true, false} // someone ticked b
	cursor := 1
	view := func() domain.Dialog {
		row := min(cursor, 3)
		d := domain.Dialog{Text: "Which?", Multi: true, Hidden: 2, Cursor: cursor, Rows: []domain.DialogRow{
			{Number: row, Text: []string{"a", "b", "Type something else"}[row-1], Checked: boxes[row-1]},
		}}
		if cursor == 4 {
			d.Cursor = domain.DialogSubmit
		}
		return d
	}
	plan := claude{}.Plan(q, []domain.Answer{{Picks: []int{1}}})
	var typed []string
	for range 20 {
		step, err := plan.Next(view())
		if err != nil {
			t.Fatal(err)
		}
		typed = append(typed, step.Key.String())
		switch step.Key.Code {
		case domain.KeyUp:
			cursor--
		case domain.KeyDown:
			cursor++
		case '1', '2':
			cursor = int(step.Key.Code - '0')
			boxes[cursor-1] = !boxes[cursor-1]
		}
		if step.Final {
			break
		}
		if !step.Done(view()) {
			t.Fatalf("%v had no effect", typed)
		}
	}
	if got := strings.Join(typed, " "); got != "1 down 2 down down enter" || !boxes[0] || boxes[1] {
		t.Fatalf("typed %s, boxes %v", got, boxes)
	}
}
