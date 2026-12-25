package agentscreen

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func makiPrompt(tool string, parts ...string) domain.Dialog {
	action := domain.CallRun
	if tool == "write" {
		action = domain.CallCreate
	}
	return domain.Dialog{Action: action, Title: tool, Parts: parts, Rows: []domain.DialogRow{
		{Key: "y", Text: "Allow"}, {Key: "A", Text: "Always (all projects)"}, {Key: "n", Text: "Deny"},
	}}
}

func TestMakisQuestionIsAboutTheWholeCall(t *testing.T) {
	run := domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/srv", New: "ls && rm -rf build", Parts: []string{"rm -rf build"}}
	write := domain.ToolCall{ID: "a", Action: domain.CallCreate, Path: "/srv/a.txt", New: "one\n", Parts: []string{"/srv/a.txt"}}
	with := func(c domain.ToolCall, change func(*domain.ToolCall)) domain.ToolCall {
		change(&c)
		return c
	}
	cut := makiPrompt("bash", "rm -rf build")
	cut.Clipped = true
	keyless := makiPrompt("bash", "rm -rf build")
	keyless.Rows = keyless.Rows[1:]
	for name, tc := range map[string]struct {
		call  domain.ToolCall
		shown domain.Dialog
		text  string
	}{
		"a command":           {run, makiPrompt("bash", "rm -rf\nbuild"), "ls && rm -rf build"},
		"a file":              {write, makiPrompt("write", "/srv/a.txt"), "/srv/a.txt\n\none\n"},
		"another part":        {run, makiPrompt("bash", "rm -rf bui"), ""},
		"one part more":       {run, makiPrompt("bash", "rm -rf build", "ls"), ""},
		"another tool":        {run, makiPrompt("write", "rm -rf build"), ""},
		"no word of where":    {with(run, func(c *domain.ToolCall) { c.Dir = "" }), makiPrompt("bash", "rm -rf build"), ""},
		"no parts":            {with(run, func(c *domain.ToolCall) { c.Parts = nil }), makiPrompt("bash"), ""},
		"not read in full":    {run, cut, ""},
		"no key to allow it":  {run, keyless, ""},
		"no word of the text": {with(write, func(c *domain.ToolCall) { c.New = "" }), makiPrompt("write", "/srv/a.txt"), ""},
	} {
		q, ok := maki{}.Question(tc.call, tc.shown)
		if ok != (tc.text != "") {
			t.Errorf("%s: %+v, %v", name, q, ok)
			continue
		}
		if ok && (q.Items[0].Text != tc.text || q.Items[0].Dir != tc.call.Dir || len(q.Items[0].Options) != 2) {
			t.Errorf("%s: %+v", name, q)
		}
	}
	// Two that show alike are not the same question.
	one, _ := maki{}.Question(run, makiPrompt("bash", "rm -rf build"))
	two, _ := maki{}.Question(with(run, func(c *domain.ToolCall) { c.New = "make && rm -rf build" }), makiPrompt("bash", "rm -rf build"))
	if one.Same(two) {
		t.Error("another command makes the same question")
	}
}

func TestMakisPromptTakesALetter(t *testing.T) {
	prompt := makiPrompt("bash", "ls")
	guide := prompt
	guide.Typing, guide.Text, guide.Rows = true, makiGuide, []domain.DialogRow{{Key: "Enter", Text: "Deny"}}
	q, ok := maki{}.Question(domain.ToolCall{ID: "a", Action: domain.CallRun, Dir: "/", New: "ls", Parts: []string{"ls"}}, prompt)
	if !ok {
		t.Fatal("no question")
	}
	allow := maki{}.Plan(q, []domain.Answer{{Picks: []int{1}}})
	if step, err := allow.Next(prompt); err != nil || step.Key.Text != "y" || !step.Final {
		t.Errorf("to allow it: %+v, %v", step, err)
	}
	if _, err := allow.Next(guide); !errors.Is(err, ErrBegun) {
		t.Errorf("to allow it while someone denies it: %v", err)
	}
	deny := maki{}.Plan(q, []domain.Answer{{Picks: []int{2}}})
	step, err := deny.Next(prompt)
	if err != nil || step.Key.Text != "n" || step.Final || step.Done(prompt) || !step.Done(guide) {
		t.Errorf("to deny it: %+v, %v", step, err)
	}
	if step, err := deny.Next(guide); err != nil || step.Key.Code != domain.KeyEnter || !step.Final {
		t.Errorf("to deny it without a guide: %+v, %v", step, err)
	}
	guide.Text = "use make"
	if _, err := deny.Next(guide); !errors.Is(err, ErrBegun) {
		t.Errorf("with a guide of the user's own: %v", err)
	}
	if _, err := deny.Next(makiPrompt("bash", "rm")); !errors.Is(err, ErrOtherScreen) {
		t.Errorf("on another prompt: %v", err)
	}
}

// makiForm takes keys as Maki's question tool does.
type makiForm struct {
	items   []domain.QuestionItem
	tab     int
	cursor  int
	typing  bool
	text    string
	answers [][]string
	sent    bool
}

func (f *makiForm) picked(label string) bool {
	for _, a := range f.answers[f.tab] {
		if a == label {
			return true
		}
	}
	return false
}

func (f *makiForm) own() string {
	for _, a := range f.answers[f.tab] {
		known := false
		for _, o := range f.items[f.tab].Options {
			known = known || o.Label == a
		}
		if !known {
			return a
		}
	}
	return ""
}

func (f *makiForm) shows() domain.Dialog {
	d := domain.Dialog{Action: domain.CallAsk, Title: "Question"}
	if f.tab == len(f.items) {
		d.Review = true
		for i, it := range f.items {
			d.Text += string(rune('1'+i)) + ". " + it.Text + "\n → " + strings.Join(f.answers[i], ", ") + "\n"
		}
		return d
	}
	it := f.items[f.tab]
	d.Text, d.Multi, d.Cursor, d.Typing = it.Text, it.Multi, f.cursor, f.typing
	for _, o := range it.Options {
		d.Rows = append(d.Rows, domain.DialogRow{Text: o.Label + " - " + o.Description, Checked: f.picked(o.Label)})
	}
	last := domain.DialogRow{Text: makiOwnAnswer}
	if own := f.own(); own != "" {
		last = domain.DialogRow{Text: makiOwnAnswer + " - " + own, Checked: true}
	}
	if f.typing {
		last = domain.DialogRow{Text: f.text}
	}
	d.Rows = append(d.Rows, last)
	return d
}

func (f *makiForm) next() {
	if len(f.items) == 1 && !f.items[0].Multi {
		f.sent = true
		return
	}
	f.tab, f.cursor = f.tab+1, 1
}

func (f *makiForm) take(s Step) {
	if s.Text != "" {
		f.text += s.Text
		return
	}
	if f.tab == len(f.items) {
		f.sent = s.Key.Code == domain.KeyEnter
		return
	}
	it := f.items[f.tab]
	switch s.Key.Code {
	case domain.KeyDown:
		f.cursor = min(f.cursor+1, len(it.Options)+1)
	case domain.KeyUp:
		f.cursor = max(f.cursor-1, 1)
	case domain.KeyTab:
		f.next()
	case domain.KeyEnter:
		switch {
		case f.typing:
			f.typing = false
			f.answers[f.tab] = append(f.answers[f.tab], f.text)
			f.text = ""
			if !it.Multi {
				f.next()
			}
		case f.cursor > len(it.Options):
			f.typing = true
		default:
			f.answers[f.tab] = append(f.answers[f.tab], it.Options[f.cursor-1].Label)
			if !it.Multi {
				f.next()
			}
		}
	}
}

func makiAsks() domain.ToolCall {
	options := []domain.QuestionOption{{Label: "Red", Description: "Like fire"}, {Label: "Blue", Description: "Like the sea"}, {Label: "Green", Description: "Like grass"}}
	return domain.ToolCall{ID: "a", Action: domain.CallAsk, Items: []domain.QuestionItem{
		{Header: "One", Text: "Which one?", FreeText: true, Options: options},
		{Header: "Some", Text: "Which ones?", FreeText: true, Multi: true, Options: options},
	}}
}

func TestMakisQuestionsAreAnswered(t *testing.T) {
	both := makiAsks()
	one, some := both, both
	one.Items, some.Items = both.Items[:1], both.Items[1:]
	for name, tc := range map[string]struct {
		call    domain.ToolCall
		answers []domain.Answer
		want    string
	}{
		"one":            {one, []domain.Answer{{Picks: []int{2}}}, "Blue"},
		"one typed":      {one, []domain.Answer{{Text: "Dark red"}}, "Dark red"},
		"some":           {some, []domain.Answer{{Picks: []int{3, 1}}}, "Red,Green"},
		"some typed":     {some, []domain.Answer{{Text: "Pink"}}, "Pink"},
		"both":           {both, []domain.Answer{{Picks: []int{3}}, {Picks: []int{2}}}, "Green|Blue"},
		"both and typed": {both, []domain.Answer{{Text: "Pink"}, {Picks: []int{1, 2}}}, "Pink|Red,Blue"},
	} {
		f := &makiForm{items: tc.call.Items, cursor: 1, answers: make([][]string, len(tc.call.Items))}
		q, ok := maki{}.Question(tc.call, f.shows())
		if !ok {
			t.Errorf("%s: no question", name)
			continue
		}
		plan := maki{}.Plan(q, tc.answers)
		for i := 0; !f.sent; i++ {
			step, err := plan.Next(f.shows())
			if err != nil || i > 30 {
				t.Fatalf("%s: after %d steps at %+v: %v", name, i, f.shows(), err)
			}
			f.take(step)
			if step.Final != f.sent || !step.Final && !step.Done(f.shows()) {
				t.Fatalf("%s: %+v led to %+v", name, step, f.shows())
			}
		}
		var got []string
		for _, a := range f.answers {
			got = append(got, strings.Join(a, ","))
		}
		if strings.Join(got, "|") != tc.want {
			t.Errorf("%s: answered %q, want %q", name, got, tc.want)
		}
	}
}

func TestAnAnswerInMakiIsNotMixedWithAnother(t *testing.T) {
	call := makiAsks()
	fresh := func() *makiForm {
		return &makiForm{items: call.Items, cursor: 1, answers: make([][]string, len(call.Items))}
	}
	q, ok := maki{}.Question(call, fresh().shows())
	if !ok {
		t.Fatal("no question")
	}
	picks := []domain.Answer{{Picks: []int{1}}, {Picks: []int{1}}}
	for name, tc := range map[string]struct {
		change  func(*makiForm)
		answers []domain.Answer
		want    error
	}{
		"further on":     {func(f *makiForm) { f.tab = 1 }, picks, ErrBegun},
		"typing":         {func(f *makiForm) { f.cursor, f.typing = 4, true }, picks, ErrBegun},
		"picked already": {func(f *makiForm) { f.answers[0] = []string{"Blue"} }, picks, ErrBegun},
		"a backslash":    {func(*makiForm) {}, []domain.Answer{{Text: `C:\`}, {Picks: []int{1}}}, errMakiBackslash},
	} {
		f := fresh()
		tc.change(f)
		if step, err := (maki{}).Plan(q, tc.answers).Next(f.shows()); !errors.Is(err, tc.want) {
			t.Errorf("%s: %+v, %v", name, step, err)
		}
	}
	// The review has to say what floe answered.
	f := fresh()
	plan := maki{}.Plan(q, picks)
	for f.tab < len(f.items) {
		step, err := plan.Next(f.shows())
		if err != nil {
			t.Fatal(err)
		}
		f.take(step)
		step.Done(f.shows())
	}
	f.answers[1] = []string{"Green"}
	if step, err := plan.Next(f.shows()); !errors.Is(err, ErrOtherScreen) {
		t.Errorf("a review of other answers: %+v, %v", step, err)
	}
}

func TestAQuestionMakiCannotBeTrustedToShowIsNotAsked(t *testing.T) {
	for name, change := range map[string]func(*domain.QuestionItem){
		"two options alike": func(it *domain.QuestionItem) { it.Options[1].Label = "Red" },
		"as its own answer": func(it *domain.QuestionItem) { it.Options[1].Label = makiOwnAnswer },
		"no options":        func(it *domain.QuestionItem) { it.Options = nil },
		"no question":       func(it *domain.QuestionItem) { it.Text = " " },
	} {
		call := makiAsks()
		call.Items = call.Items[:1]
		change(&call.Items[0])
		f := &makiForm{items: call.Items, cursor: 1, answers: make([][]string, 1)}
		if q, ok := (maki{}).Question(call, f.shows()); ok {
			t.Errorf("%s: %+v", name, q)
		}
	}
	// Maki draws its text as markdown, so this one looks otherwise.
	call := makiAsks()
	f := &makiForm{items: call.Items, cursor: 1, answers: make([][]string, 2)}
	shown := f.shows()
	call.Items[0].Text = "Which **one**?"
	if q, ok := (maki{}).Question(call, shown); ok {
		t.Errorf("markdown: %+v", q)
	}
}
