package domain

import (
	"strings"
	"testing"
)

func colors() ToolCall {
	return ToolCall{ID: "call", Action: CallAsk, Items: []QuestionItem{{
		Header: "Color", Text: "Which color?", FreeText: true,
		Options: []QuestionOption{{Label: "Red", Description: "warm"}, {Label: "Blue"}},
	}}}
}

func colorsShown() Dialog {
	return Dialog{Action: CallAsk, Text: "Which  color?", Cursor: 1, Rows: []DialogRow{
		{Number: 1, Text: "Red warm"}, {Number: 2, Text: "Blue"}, {Number: 3, Text: "Type something else"},
	}}
}

func TestAQuestionHasToFitWhatTheWindowShows(t *testing.T) {
	if q, ok := colors().Question(colorsShown()); !ok || q.Kind != QuestionChoice || q.ID == "" {
		t.Fatalf("question: %+v, %v", q, ok)
	}
	for name, change := range map[string]func(*ToolCall, *Dialog){
		"another question":  func(_ *ToolCall, d *Dialog) { d.Text = "Which colour?" },
		"another option":    func(_ *ToolCall, d *Dialog) { d.Rows[1].Text = "Green" },
		"an option less":    func(_ *ToolCall, d *Dialog) { d.Rows = d.Rows[:2] },
		"rows out of sight": func(_ *ToolCall, d *Dialog) { d.Hidden = 1 },
		"ticks":             func(_ *ToolCall, d *Dialog) { d.Multi = true },
		"a permission":      func(_ *ToolCall, d *Dialog) { d.Action = CallRun },
		"the same twice":    func(c *ToolCall, _ *Dialog) { c.Items = append(c.Items, c.Items[0]) },
	} {
		c, d := colors(), colorsShown()
		change(&c, &d)
		if q, ok := c.Question(d); ok {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestAPermissionHasToFitItsCall(t *testing.T) {
	rows := []DialogRow{{Number: 1, Text: "Yes"}, {Number: 2, Text: "No"}}
	run := Dialog{Action: CallRun, Title: "Bash command", Text: "rm a\nProceed?", New: "rm a", Rows: rows}
	edit := Dialog{Action: CallEdit, Path: "b.txt", Text: "b.txt ...", Old: "x\nold\n", New: "x\nnew\n", Rows: rows}
	for _, tc := range []struct {
		name string
		c    ToolCall
		d    Dialog
		want bool
	}{
		{"command", ToolCall{Action: CallRun, New: "rm a"}, run, true},
		{"longer command", ToolCall{Action: CallRun, New: "rm a b"}, run, false},
		{"hidden character", ToolCall{Action: CallRun, New: "rm a\u200b"}, run, false},
		{"no command", ToolCall{Action: CallRun}, run, false},
		{"edit", ToolCall{Action: CallEdit, Path: "/w/b.txt", Old: "old", New: "new"}, edit, true},
		{"another file", ToolCall{Action: CallEdit, Path: "/w/bb.txt", Old: "old", New: "new"}, edit, false},
		{"another change", ToolCall{Action: CallEdit, Path: "/w/b.txt", Old: "old", New: "newer"}, edit, false},
	} {
		if _, ok := tc.c.Question(tc.d); ok != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, ok, tc.want)
		}
	}
	a, _ := ToolCall{ID: "1", Action: CallRun, New: "rm a"}.Question(run)
	run.Text = "rm a\nCareful!\nProceed?"
	b, _ := ToolCall{ID: "1", Action: CallRun, New: "rm a"}.Question(run)
	c, _ := ToolCall{ID: "2", Action: CallRun, New: "rm a"}.Question(run)
	if a.ID == b.ID || b.ID == c.ID {
		t.Errorf("ids %s, %s, %s should differ", a.ID, b.ID, c.ID)
	}
}

func TestCheckAnswers(t *testing.T) {
	q := &Question{Items: append(colors().Items, QuestionItem{Text: "Several?", Multi: true, Options: []QuestionOption{{Label: "a"}, {Label: "b"}}})}
	pick := func(n ...int) Answer { return Answer{Picks: n} }
	for _, tc := range []struct {
		answers []Answer
		ok      bool
	}{
		{[]Answer{pick(1), pick(2, 1)}, true},
		{[]Answer{{Text: "mauve"}, pick(1)}, true},
		{[]Answer{pick(1)}, false},
		{[]Answer{pick(1, 2), pick(1)}, false},
		{[]Answer{pick(3), pick(1)}, false},
		{[]Answer{pick(1), pick(1, 1)}, false},
		{[]Answer{pick(1), {}}, false},
		{[]Answer{pick(1), {Text: "typed"}}, false},
		{[]Answer{{Text: "a\nb"}, pick(1)}, false},
		{[]Answer{{Text: "Type something else"}, pick(1)}, false},
		{[]Answer{{Text: strings.Repeat("a", maxAnswerText+1)}, pick(1)}, false},
	} {
		if err := q.Check(tc.answers); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.answers, err)
		}
	}
}

// Where only one option fits on the screen, each has to come into view
// before the answer is submitted.
func TestAnAnswerLooksAtOptionsOutOfSight(t *testing.T) {
	it := QuestionItem{Text: "Which?", Multi: true, FreeText: true, Options: []QuestionOption{{Label: "a"}, {Label: "b"}}}
	q := &Question{Kind: QuestionChoice, Items: []QuestionItem{it}}
	boxes := []bool{false, true, false} // someone ticked b
	cursor := 1
	view := func() Dialog {
		row := min(cursor, 3)
		d := Dialog{Text: "Which?", Multi: true, Hidden: 2, Cursor: cursor, Rows: []DialogRow{
			{Number: row, Text: []string{"a", "b", "Type something else"}[row-1], Checked: boxes[row-1]},
		}}
		if cursor == 4 {
			d.Cursor = DialogSubmit
		}
		return d
	}
	plan := NewAnswerPlan(q, []Answer{{Picks: []int{1}}})
	var typed []string
	for range 20 {
		step, err := plan.Next(view())
		if err != nil {
			t.Fatal(err)
		}
		typed = append(typed, step.Key.String())
		switch step.Key.Code {
		case KeyUp:
			cursor--
		case KeyDown:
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
