package agentscreen

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func kimiShown(action domain.CallAction, title, path, text string) domain.Dialog {
	d := domain.Dialog{Action: action, Title: title, Path: path, Text: text, New: text, Cursor: 1}
	for i, r := range []string{"Approve once", "Approve for this session", "Reject", "Reject with feedback"} {
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: r})
	}
	return d
}

func kimiCommandShown(command, about string) domain.Dialog {
	d := kimiShown(domain.CallRun, "Run this command?", "/srv/a", "$ "+command+"\n"+about)
	d.New = command + "\n" + about
	return d
}

func TestKimisPermissionFitsItsCall(t *testing.T) {
	run := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/srv/a", New: "rm -rf build", About: "Clean up"}
	write := domain.ToolCall{ID: "a", Action: domain.CallCreate, Path: "/srv/a/b.go", New: "a\n\tb\n"}
	edit := domain.ToolCall{ID: "a", Action: domain.CallEdit, Path: "/srv/a/b.go", Old: "a\nb", New: "a"}
	shownRun, shownEdit := kimiCommandShown("rm -rf\nbuild", "Clean up"), kimiShown(domain.CallEdit, "Apply these edits?", "/srv/...", "  a\n- b")
	shownWrite := kimiShown(domain.CallCreate, "Write this file?", "/srv/a/b.go", "a\n   b\n")
	shownEdit.Old, shownEdit.New = "a\nb", "a"
	for name, tc := range map[string]struct {
		call   domain.ToolCall
		shown  domain.Dialog
		change func(*domain.ToolCall, *domain.Dialog)
		want   bool
	}{
		"command":             {run, shownRun, nil, true},
		"another command":     {run, shownRun, func(c *domain.ToolCall, _ *domain.Dialog) { c.New = "rm -rf" }, false},
		"more of a command":   {run, shownRun, func(c *domain.ToolCall, _ *domain.Dialog) { c.About = "" }, false},
		"another directory":   {run, shownRun, func(c *domain.ToolCall, _ *domain.Dialog) { c.Dir = "/srv/ab" }, false},
		"no directory":        {run, shownRun, func(c *domain.ToolCall, d *domain.Dialog) { c.Dir, d.Path = "", "" }, false},
		"directory cut":       {run, shownRun, func(_ *domain.ToolCall, d *domain.Dialog) { d.Path = "/sr..." }, true},
		"another one cut":     {run, shownRun, func(_ *domain.ToolCall, d *domain.Dialog) { d.Path = "/opt..." }, false},
		"none of it left":     {run, shownRun, func(_ *domain.ToolCall, d *domain.Dialog) { d.Path = "..." }, false},
		"another kind":        {run, shownWrite, nil, false},
		"write":               {write, shownWrite, nil, true},
		"another file":        {write, shownWrite, func(c *domain.ToolCall, _ *domain.Dialog) { c.Path = "/srv/c.go" }, false},
		"more in the file":    {write, shownWrite, func(c *domain.ToolCall, _ *domain.Dialog) { c.New += "c\n" }, false},
		"space in the file":   {write, shownWrite, func(c *domain.ToolCall, _ *domain.Dialog) { c.New = "a\nb\n" }, false},
		"unseen space":        {write, shownWrite, func(c *domain.ToolCall, _ *domain.Dialog) { c.New = "a \n\tb\n" }, false},
		"edit":                {edit, shownEdit, nil, true},
		"another edit":        {edit, shownEdit, func(c *domain.ToolCall, _ *domain.Dialog) { c.Old = "a\nc" }, false},
		"an edit with more":   {edit, shownEdit, func(c *domain.ToolCall, _ *domain.Dialog) { c.New = "a\n" }, false},
		"an edit of nothing":  {domain.ToolCall{ID: "a", Action: domain.CallEdit, Path: "/srv/a"}, kimiShown(domain.CallEdit, "Apply these edits?", "/srv/a", ""), nil, false},
		"a call that settled": {domain.ToolCall{ID: "a"}, shownRun, nil, false},
	} {
		c, d := tc.call, tc.shown
		if tc.change != nil {
			tc.change(&c, &d)
		}
		q, ok := kimi{}.Question(c, d)
		if ok != tc.want {
			t.Errorf("%s: %+v, %v", name, q, ok)
			continue
		}
		if !ok {
			continue
		}
		for pick, allowed := range map[int]bool{1: true, 2: false, 3: true, 4: false} {
			answers := []domain.Answer{{Picks: []int{pick}}}
			if err := q.Check(answers); (err == nil) != allowed {
				t.Errorf("%s: picking %d: %v", name, pick, err)
			}
			step, err := kimi{}.Plan(q, answers).Next(d)
			if err != nil || step.Key != digit(pick) || !step.Final {
				t.Errorf("%s: %d types %+v, %v", name, pick, step, err)
			}
		}
	}
}

// What the dialog leaves out makes it another question.
func TestKimisQuestionSaysWhatItsDialogLeavesOut(t *testing.T) {
	d := kimiCommandShown("make", "")
	c := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/srv/a", New: "make"}
	plain, _ := kimi{}.Question(c, d)
	c.Note = "It runs in the background."
	noted, ok := kimi{}.Question(c, d)
	if !ok || noted.Items[0].Header != "Run this command? It runs in the background." || noted.ID == plain.ID {
		t.Errorf("%+v, %v", noted, ok)
	}
}

// fakeKimi takes keys as Kimi Code 2.11.0 was seen to.
type fakeKimi struct {
	items []domain.QuestionItem
	page  int
	// picked are the ticks of each question, by the number of the row, the one
	// to type in included.
	picked []map[int]bool
	other  []string
	typing bool
	keys   []string
	sent   string
}

func newFakeKimi(items []domain.QuestionItem) *fakeKimi {
	k := &fakeKimi{items: items, other: make([]string, len(items))}
	for range items {
		k.picked = append(k.picked, map[int]bool{})
	}
	return k
}

func (k *fakeKimi) answer(i int) string {
	var out []string
	for n := 1; n <= rowCount(k.items[i]); n++ {
		switch {
		case !k.picked[i][n]:
		case n > len(k.items[i].Options):
			out = append(out, k.other[i])
		default:
			out = append(out, k.items[i].Options[n-1].Label)
		}
	}
	if len(out) == 0 {
		return "Not answered"
	}
	return strings.Join(out, ", ")
}

func (k *fakeKimi) dialog() domain.Dialog {
	d := domain.Dialog{Action: domain.CallAsk}
	if k.page == len(k.items) {
		d.Review, d.Cursor, d.Rows = true, 1, []domain.DialogRow{{Number: 1, Text: "Submit"}, {Number: 2, Text: "Cancel"}}
		for i, it := range k.items {
			d.Text += " Q " + it.Text + " → " + k.answer(i)
		}
		return d
	}
	it := k.items[k.page]
	d.Text, d.Multi, d.Typing = it.Text, it.Multi, k.typing
	for i, o := range it.Options {
		d.Rows = append(d.Rows, domain.DialogRow{Number: i + 1, Text: o.Label + " " + o.Description, Checked: it.Multi && k.picked[k.page][i+1]})
	}
	last, other := rowCount(it), "Other"
	if k.typing || k.other[k.page] != "" {
		other += ": " + k.other[k.page]
	}
	d.Rows = append(d.Rows, domain.DialogRow{Number: last, Text: other, Checked: it.Multi && k.picked[k.page][last]})
	return d
}

func (k *fakeKimi) next() {
	for k.page++; k.page < len(k.items) && len(k.picked[k.page]) > 0; k.page++ {
	}
}

func (k *fakeKimi) press(s Step) {
	pages := len(k.items) + 1
	switch {
	case s.Text != "" || k.typing && s.Key.Text != "":
		k.keys = append(k.keys, "text")
		if !k.typing {
			panic("text typed at a list")
		}
		k.other[k.page] += s.Text + s.Key.Text
	case s.Key.Code == domain.KeyRight:
		k.keys = append(k.keys, "right")
		k.page = (k.page + 1) % pages
	case s.Key.Code == domain.KeyLeft:
		k.keys = append(k.keys, "left")
		k.page = (k.page + pages - 1) % pages
	case s.Key.Code == domain.KeyEnter && k.typing:
		k.keys = append(k.keys, "enter")
		k.typing = false
		if !k.items[k.page].Multi {
			clear(k.picked[k.page])
		}
		k.picked[k.page][rowCount(k.items[k.page])] = true
		if !k.items[k.page].Multi {
			k.next()
		}
	case s.Key.Text != "":
		k.keys = append(k.keys, s.Key.Text)
		n := int(s.Key.Text[0] - '0')
		if k.page == len(k.items) {
			if n == 1 {
				for i := range k.items {
					k.sent += fmt.Sprintf("[%s]", k.answer(i))
				}
			}
			return
		}
		it, picked := k.items[k.page], k.picked[k.page]
		switch {
		case n == rowCount(it) && !picked[n]:
			k.typing = true
		case it.Multi && picked[n]:
			delete(picked, n)
		case it.Multi:
			picked[n] = true
		default:
			clear(picked)
			picked[n] = true
			k.next()
		}
	default:
		panic(fmt.Sprintf("a key for nothing: %+v", s))
	}
}

var kimiItems = []domain.QuestionItem{
	{Header: "Storage", Text: "Which storage?", FreeText: true, Options: []domain.QuestionOption{{Label: "SQLite", Description: "One file"}, {Label: "Postgres", Description: "A server"}}},
	{Header: "Tests", Text: "Which tests?", Multi: true, FreeText: true, Options: []domain.QuestionOption{{Label: "Unit", Description: "Fast"}, {Label: "All", Description: "Slow"}, {Label: "Bench"}}},
	{Header: "License", Text: "Which license?", FreeText: true, Options: []domain.QuestionOption{{Label: "MIT", Description: "Short"}, {Label: "Apache", Description: "Long"}}},
}

func TestKimisQuestionsAreAnsweredOneKeyAtATime(t *testing.T) {
	pick := func(n ...int) domain.Answer { return domain.Answer{Picks: n} }
	text := func(s string) domain.Answer { return domain.Answer{Text: s} }
	for _, tc := range []struct {
		name    string
		items   []domain.QuestionItem
		before  func(*fakeKimi)
		answers []domain.Answer
		keys    string
		sent    string
		err     error
	}{
		{"one", kimiItems[:1], nil, []domain.Answer{pick(2)}, "2 1", "[Postgres]", nil},
		{"typed", kimiItems[:1], nil, []domain.Answer{text("1: my own")}, "3 text enter 1", "[1: my own]", nil},
		{"several of one", kimiItems[1:2], nil, []domain.Answer{pick(1, 3)}, "1 3 right 1", "[Unit, Bench]", nil},
		{"typed where several go", kimiItems[1:2], nil, []domain.Answer{text("mine")}, "4 text enter right 1", "[mine]", nil},
		{"all", kimiItems, nil, []domain.Answer{pick(1), pick(2), pick(2)}, "1 2 right 2 1", "[SQLite][All][Apache]", nil},
		{"begun", kimiItems, func(k *fakeKimi) {
			// Someone answered the last two and went to look at the first of them.
			k.picked[1][1], k.picked[2][1], k.page = true, true, 1
		}, []domain.Answer{pick(1), pick(2), pick(2)}, "left 1 left left 1 2 right 2 1", "[SQLite][All][Apache]", nil},
		{"at the end", kimiItems[:1], func(k *fakeKimi) { k.picked[0][1], k.page = true, 1 }, []domain.Answer{pick(2)}, "left 2 1", "[Postgres]", nil},
		{"someone types", kimiItems[:1], func(k *fakeKimi) { k.typing = true }, []domain.Answer{pick(2)}, "", "", ErrBegun},
		{"someone typed", kimiItems[:1], func(k *fakeKimi) { k.other[0] = "theirs" }, []domain.Answer{text("mine")}, "", "", ErrBegun},
		{"someone typed one of several", kimiItems[1:2], func(k *fakeKimi) { k.other[0], k.picked[0][4] = "theirs", true }, []domain.Answer{pick(1)}, "", "", ErrBegun},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newFakeKimi(tc.items)
			if tc.before != nil {
				tc.before(k)
			}
			q, ok := kimi{}.Question(domain.ToolCall{ID: "a", Action: domain.CallAsk, Items: tc.items}, k.dialog())
			if !ok {
				t.Fatalf("does not fit %+v", k.dialog())
			}
			p := kimi{}.Plan(q, tc.answers)
			for range 30 {
				step, err := p.Next(k.dialog())
				if err != nil {
					if !errors.Is(err, tc.err) {
						t.Fatalf("after %q: %v", k.keys, err)
					}
					break
				}
				k.press(step)
				if step.Final {
					break
				}
				if !step.Done(k.dialog()) {
					t.Fatalf("after %q it shows %+v", k.keys, k.dialog())
				}
			}
			if got := strings.Join(k.keys, " "); got != tc.keys || k.sent != tc.sent {
				t.Errorf("typed %q and sent %q, want %q and %q", got, k.sent, tc.keys, tc.sent)
			}
		})
	}
}

func TestKimisAnswersAreSubmittedOnlyAsMeant(t *testing.T) {
	q := &domain.Question{Kind: domain.QuestionChoice, Items: kimiItems[:1]}
	k := newFakeKimi(kimiItems[:1])
	p := kimi{}.Plan(q, []domain.Answer{{Picks: []int{2}}})
	step, _ := p.Next(k.dialog())
	k.press(step)
	if !step.Done(k.dialog()) {
		t.Fatal("it did not move on")
	}
	k.picked[0] = map[int]bool{1: true}
	if step, err := p.Next(k.dialog()); err == nil {
		t.Errorf("types %+v at %+v", step, k.dialog())
	}
}

func TestKimisQuestionHasToShowInFull(t *testing.T) {
	c := domain.ToolCall{ID: "a", Action: domain.CallAsk, Items: kimiItems[1:2]}
	k := newFakeKimi(c.Items)
	cut := k.dialog()
	cut.Rows, cut.Hidden = cut.Rows[:2], 2
	other := k.dialog()
	other.Rows = slices.Clone(other.Rows)
	other.Rows[1].Text = "Some Slow"
	for name, d := range map[string]domain.Dialog{"cut": cut, "another option": other} {
		if q, ok := (kimi{}).Question(c, d); ok {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

// The row to type in shows only the end of a long text.
func TestALongAnswerIsKnownByItsEnd(t *testing.T) {
	const text = "a long answer that does not fit in the row"
	for shown, want := range map[string]bool{
		text: true, "does not fit in the row": true, "row": false, "": false, "a long answer that": false, "and then does not fit in the row": false,
	} {
		if got := holdsEnd(shown, text); got != want {
			t.Errorf("%q: %v", shown, got)
		}
	}
}
