package agentdialog

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// qwenWindow takes keys as the question dialog of Qwen Code 0.31.1 was seen to.
type qwenWindow struct {
	items  []domain.QuestionItem
	at     int
	cursor int
	picked [][]int
	texts  []string
	sent   bool
}

func newQwenWindow(items ...domain.QuestionItem) *qwenWindow {
	return &qwenWindow{items: items, cursor: 1, picked: make([][]int, len(items)), texts: make([]string, len(items))}
}

func (w *qwenWindow) review() bool { return w.at == len(w.items) }

func (w *qwenWindow) answer(i int) string {
	var out []string
	for n, o := range w.items[i].Options {
		if slices.Contains(w.picked[i], n+1) {
			out = append(out, o.Label)
		}
	}
	if w.texts[i] != "" && len(w.picked[i]) == 0 || w.items[i].Multi && w.texts[i] != "" {
		out = append(out, w.texts[i])
	}
	return strings.Join(out, ", ")
}

func (w *qwenWindow) dialog() domain.Dialog {
	d := domain.Dialog{Action: domain.CallAsk, Cursor: w.cursor}
	if w.review() {
		d.Review = true
		for i, it := range w.items {
			d.Text += it.Header + ": " + w.answer(i) + "\n"
		}
		d.Rows = []domain.DialogRow{{Number: 1, Text: "Submit answers"}, {Number: 2, Text: "Cancel"}}
		return d
	}
	it := w.items[w.at]
	d.Text, d.Multi = it.Text, it.Multi
	for i, o := range it.Options {
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: o.Label + " " + o.Description, Checked: slices.Contains(w.picked[w.at], i+1)})
	}
	field := len(it.Options) + 1
	text := w.texts[w.at]
	row := domain.DialogRow{Number: field, Text: text, Checked: text != ""}
	if text == "" {
		row.Text = domain.EmptyAnswer
	} else if w.cursor == field && len(text) > 20 {
		row.Text = text[len(text)-20:]
	}
	d.Rows = append(d.Rows, row)
	return d
}

func (w *qwenWindow) next() {
	w.at, w.cursor = w.at+1, 1
	w.sent = len(w.items) == 1
}

func (w *qwenWindow) press(s Step) {
	if s.Text != "" {
		w.texts[w.at] += s.Text
		return
	}
	digit := 0
	if len(s.Key.Text) == 1 && s.Key.Text[0] > '0' && s.Key.Text[0] <= '9' {
		digit = int(s.Key.Text[0] - '0')
	}
	if w.review() {
		switch {
		case digit > 0:
			w.cursor = digit
		case s.Key.Code == domain.KeyLeft:
			w.at, w.cursor = w.at-1, 1
		case s.Key.Code == domain.KeyUp:
			w.cursor = 1
		case s.Key.Code == domain.KeyEnter:
			w.sent = w.cursor == 1
		}
		return
	}
	it := w.items[w.at]
	field := len(it.Options) + 1
	switch {
	case w.cursor == field && digit > 0:
		w.texts[w.at] += s.Key.Text
	case digit > 0:
		w.cursor = digit
		if !it.Multi && digit < field {
			w.picked[w.at] = []int{digit}
			w.next()
		}
	case s.Key.Code == domain.KeyUp:
		w.cursor--
	case s.Key.Code == domain.KeyLeft:
		w.at, w.cursor = w.at-1, 1
	case s.Key.Code == domain.KeySpace:
		if i := slices.Index(w.picked[w.at], w.cursor); i >= 0 {
			w.picked[w.at] = slices.Delete(w.picked[w.at], i, i+1)
		} else {
			w.picked[w.at] = append(w.picked[w.at], w.cursor)
		}
	case s.Key.Code == domain.KeyEnter:
		if !it.Multi {
			w.picked[w.at] = nil
		}
		w.next()
	}
}

func fruit(header string, multi bool) domain.QuestionItem {
	return domain.QuestionItem{Header: header, Text: "Which " + header + "?", Multi: multi, FreeText: true, Options: []domain.QuestionOption{
		{Label: "Apple", Description: "red"}, {Label: "Pear", Description: "green"}, {Label: "Plum", Description: "blue"},
	}}
}

func drive(t *testing.T, w *qwenWindow, answers ...domain.Answer) error {
	t.Helper()
	q, ok := (qwen{}).Question(domain.ToolCall{ID: "c", Action: domain.CallAsk, Items: w.items}, w.dialog())
	if !ok {
		t.Fatalf("no question on %+v", w.dialog())
	}
	p := qwen{}.Plan(q, answers)
	for range 40 {
		step, err := p.Next(w.dialog())
		if err != nil {
			return err
		}
		w.press(step)
		if step.Final != w.sent {
			t.Fatalf("after %+v it is sent: %v", step, w.sent)
		}
		if w.sent {
			return nil
		}
		if step.Done == nil || !step.Done(w.dialog()) {
			t.Fatalf("%+v had no effect: %+v", step, w.dialog())
		}
	}
	t.Fatal("it never ends")
	return nil
}

func TestQwenIsAnsweredKeyByKey(t *testing.T) {
	const long = "a text of 12 words that is too long for the row to show"
	one, many := fruit("One", false), fruit("Many", true)
	for name, tc := range map[string]struct {
		items   []domain.QuestionItem
		answers []domain.Answer
		want    []string
	}{
		"a pick":       {[]domain.QuestionItem{one}, []domain.Answer{{Picks: []int{2}}}, []string{"Pear"}},
		"text":         {[]domain.QuestionItem{one}, []domain.Answer{{Text: long}}, []string{long}},
		"ticks":        {[]domain.QuestionItem{many}, []domain.Answer{{Picks: []int{1, 3}}}, []string{"Apple, Plum"}},
		"text to tick": {[]domain.QuestionItem{many}, []domain.Answer{{Text: long}}, []string{long}},
		"several": {[]domain.QuestionItem{one, many, fruit("Last", false)}, []domain.Answer{{Text: "2"}, {Picks: []int{2}}, {Picks: []int{3}}},
			[]string{"2", "Pear", "Plum"}},
	} {
		w := newQwenWindow(tc.items...)
		if err := drive(t, w, tc.answers...); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for i, want := range tc.want {
			if got := w.answer(i); got != want {
				t.Errorf("%s: answer %d is %q, want %q", name, i+1, got, want)
			}
		}
	}
}

func TestQwensTabsAreTurnedBackToTheFirst(t *testing.T) {
	w := newQwenWindow(fruit("One", false), fruit("Many", true))
	w.picked[0], w.at = []int{1}, 1
	if err := drive(t, w, domain.Answer{Picks: []int{2}}, domain.Answer{Picks: []int{3}}); err != nil {
		t.Fatal(err)
	}
	if w.answer(0) != "Pear" || w.answer(1) != "Plum" {
		t.Errorf("%q and %q", w.answer(0), w.answer(1))
	}
}

func TestWhatSomeoneTypedForQwenIsLeftAlone(t *testing.T) {
	w := newQwenWindow(fruit("One", false))
	w.texts[0], w.cursor = "mine", 4
	if err := drive(t, w, domain.Answer{Text: "other"}); err != ErrBegun || w.texts[0] != "mine" {
		t.Errorf("%v, and it holds %q", err, w.texts[0])
	}
}

func TestQwenOffersOnlyWhatAllowsNoMoreThanItShows(t *testing.T) {
	call := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/src", New: "touch a"}
	shown := func(rows ...string) domain.Dialog { return geminiShown(domain.CallRun, "", "touch a", rows...) }
	q, ok := (qwen{}).Question(call, shown(qwenYes, "Always allow run 'touch *' commands in this project", qwenYesDefault, qwenNo))
	if !ok {
		t.Fatal("no question")
	}
	for i, want := range []bool{false, true, false, false} {
		if got := q.Items[0].Options[i].InWindow; got != want {
			t.Errorf("option %d is in the window: %v", i+1, got)
		}
	}
	for _, rows := range [][]string{{qwenYes}, {"Always allow", qwenNo}, {qwenYes, "Always allow"}} {
		if q, ok := (qwen{}).Question(call, shown(rows...)); ok {
			t.Errorf("%q: %+v", rows, q)
		}
	}
	call.Note = "replace_all: true"
	if q, ok := (qwen{}).Question(call, shown(qwenYes, qwenNo)); !ok || !strings.Contains(q.Items[0].Text, notInWindow+call.Note) {
		t.Errorf("without its note: %+v", q)
	}
}
