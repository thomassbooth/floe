package agentscreen

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	mastraYes    = domain.DialogRow{Key: "y", Text: "yes"}
	mastraAlways = domain.DialogRow{Key: "a", Text: "always allow Execute"}
	mastraNo     = domain.DialogRow{Key: "n", Text: "no"}
)

func TestMastraCodesApprovalTakesOneSmallLetter(t *testing.T) {
	call := domain.ToolCall{ID: "a", Action: domain.CallUse, Dir: "/srv", New: "Allow execute_command?\ncommand: make all"}
	shown := domain.Dialog{Action: domain.CallUse, New: "Allow execute_command?\ncommand: make\nall", Rows: []domain.DialogRow{mastraYes, mastraAlways, mastraNo}}
	q, ok := (mastraCode{}).Question(call, shown)
	if !ok || q.Kind != domain.QuestionPermission || q.Items[0].Dir != "/srv" || q.Items[0].Text != "command: make all" {
		t.Fatalf("%+v, %v", q, ok)
	}
	for pick, key := range map[int]string{1: "y", 3: "n"} {
		step, err := mastraCode{}.Plan(q, []domain.Answer{{Picks: []int{pick}}}).Next(shown)
		if err != nil || step.Key != (domain.Key{Code: rune(key[0]), Text: key}) || !step.Final {
			t.Errorf("%d types %+v, %v", pick, step, err)
		}
	}
	always := []domain.Answer{{Picks: []int{2}}}
	if err := q.Check(always); err == nil {
		t.Error("floe can allow all that comes later")
	}
	if step, err := (mastraCode{}).Plan(q, always).Next(shown); err == nil {
		t.Errorf("to allow all that comes later it types %+v", step)
	}
	// A request for another tool, or another answer to it, may have come since.
	for name, change := range map[string]func(*domain.Dialog){
		"another command": func(d *domain.Dialog) { d.New = "Allow execute_command?\ncommand: make clean" },
		"another tool":    func(d *domain.Dialog) { d.New = "Allow run?\ncommand: make all" },
		"a question":      func(d *domain.Dialog) { d.Action = domain.CallAsk },
		"capital Y":       func(d *domain.Dialog) { d.Rows = []domain.DialogRow{{Key: "Y", Text: "yes"}, mastraAlways, mastraNo} },
		"another order":   func(d *domain.Dialog) { d.Rows = []domain.DialogRow{mastraNo, mastraAlways, mastraYes} },
	} {
		d := shown
		change(&d)
		if step, err := (mastraCode{}).Plan(q, []domain.Answer{{Picks: []int{1}}}).Next(d); !errors.Is(err, ErrOtherScreen) {
			t.Errorf("%s: types %+v, %v", name, step, err)
		}
	}
}

// mastraScreen does with keys as MastraCode's list does. Its first answer takes two rows.
type mastraScreen struct {
	d domain.Dialog
	// sent is what enter gave.
	sent string
}

func mastraQuestion(multi bool) (domain.ToolCall, *mastraScreen) {
	it := domain.QuestionItem{Text: "Which one?", Multi: multi, FreeText: !multi, Options: []domain.QuestionOption{
		{Label: "One that is", Description: "long"}, {Label: "Two"}, {Label: "Three", Description: "(recommended) last"},
	}}
	rows := []domain.DialogRow{{Text: "One that"}, {Text: "is  long"}, {Text: "Two"}, {Text: "Three  (recommended)  last"}, {Text: mastraOwn}}
	if multi {
		rows = []domain.DialogRow{{Text: "One that\nis  long"}, {Text: "Two"}, {Text: "Three  (recommended)  last"}}
	}
	return domain.ToolCall{ID: "a", Action: domain.CallAsk, Items: []domain.QuestionItem{it}},
		&mastraScreen{d: domain.Dialog{Text: "Which\none?", Multi: multi, Rows: rows, Cursor: 1}}
}

func (s *mastraScreen) take(step Step) {
	stops := []int{1, 3, 4, 5}
	if s.d.Multi {
		stops = []int{1, 2, 3}
	}
	at := 0
	for i, stop := range stops {
		if stop == s.d.Cursor {
			at = i
		}
	}
	rows := append([]domain.DialogRow(nil), s.d.Rows...)
	switch {
	case step.Text != "":
		rows[0].Text = step.Text
	case step.Key.Code == domain.KeyDown:
		s.d.Cursor = stops[(at+1)%len(stops)]
	case step.Key.Code == domain.KeyUp:
		s.d.Cursor = stops[(at+len(stops)-1)%len(stops)]
	case step.Key.Code == ' ':
		rows[s.d.Cursor-1].Checked = !rows[s.d.Cursor-1].Checked
	case step.Key.Code == domain.KeyEnter && s.d.Multi:
		for _, r := range rows {
			if r.Checked {
				s.sent += r.Text + ";"
			}
		}
	case step.Key.Code == domain.KeyEnter && s.d.Cursor == 5:
		rows, s.d.Cursor = []domain.DialogRow{{}}, 0
	case step.Key.Code == domain.KeyEnter:
		s.sent = rows[max(s.d.Cursor-1, 0)].Text
	}
	s.d.Rows = rows
}

func TestMastraCodesListIsWalkedARowAtATime(t *testing.T) {
	for name, tc := range map[string]struct {
		multi  bool
		from   int
		ticked []int
		answer domain.Answer
		want   string
	}{
		"the one it is on":       {from: 1, answer: domain.Answer{Picks: []int{1}}, want: "One that"},
		"past one that wraps":    {from: 1, answer: domain.Answer{Picks: []int{2}}, want: "Two"},
		"back up":                {from: 5, answer: domain.Answer{Picks: []int{2}}, want: "Two"},
		"one's own":              {from: 1, answer: domain.Answer{Text: "/four 4"}, want: "/four 4"},
		"several":                {multi: true, from: 1, answer: domain.Answer{Picks: []int{1, 3}}, want: "One that\nis  long;Three  (recommended)  last;"},
		"others than are ticked": {multi: true, from: 3, ticked: []int{1, 2}, answer: domain.Answer{Picks: []int{2, 3}}, want: "Two;Three  (recommended)  last;"},
	} {
		t.Run(name, func(t *testing.T) {
			call, s := mastraQuestion(tc.multi)
			s.d.Cursor = tc.from
			for _, i := range tc.ticked {
				s.d.Rows[i-1].Checked = true
			}
			q, ok := (mastraCode{}).Question(call, s.d)
			if !ok || q.Kind != domain.QuestionChoice {
				t.Fatalf("%+v, %v", q, ok)
			}
			plan := mastraCode{}.Plan(q, []domain.Answer{tc.answer})
			for range 12 {
				step, err := plan.Next(s.d)
				if err != nil {
					t.Fatal(err)
				}
				if !step.Final && step.Done(s.d) {
					t.Fatalf("%+v counts as done before it is", step)
				}
				s.take(step)
				if step.Final {
					break
				}
				if !step.Done(s.d) || !plan.Shows(s.d) {
					t.Fatalf("%+v does not count as done with %+v", step, s.d)
				}
			}
			if s.sent != tc.want {
				t.Errorf("sent %q, want %q", s.sent, tc.want)
			}
		})
	}
}

func TestMastraCodesListHasToBeTheOneThatWasAsked(t *testing.T) {
	call, s := mastraQuestion(false)
	for name, change := range map[string]func(*domain.Dialog){
		"another question":    func(d *domain.Dialog) { d.Text = "Which two?" },
		"cut off":             func(d *domain.Dialog) { d.Clipped = true },
		"an answer less":      func(d *domain.Dialog) { d.Rows = d.Rows[2:]; d.Cursor = 1 },
		"no row of one's own": func(d *domain.Dialog) { d.Rows = d.Rows[:4] },
		"an answer more":      func(d *domain.Dialog) { d.Rows = append(d.Rows[:5:5], domain.DialogRow{Text: "Four"}) },
		"on no answer":        func(d *domain.Dialog) { d.Cursor = 2 },
		"several to pick":     func(d *domain.Dialog) { d.Multi = true },
		"an approval":         func(d *domain.Dialog) { d.Action = domain.CallUse },
	} {
		d := s.d
		change(&d)
		if q, ok := (mastraCode{}).Question(call, d); ok {
			t.Errorf("%s: %+v", name, q)
		}
	}
	// It ticks by the label, so both at once.
	call.Items[0].Options[1].Label = "One that is"
	s.d.Rows[2].Text = "One that is"
	if q, ok := (mastraCode{}).Question(call, s.d); ok {
		t.Errorf("two answers alike: %+v", q)
	}
}

func TestWhatSomeoneTypesIntoMastraCodeIsLeftAlone(t *testing.T) {
	call, s := mastraQuestion(false)
	q, _ := (mastraCode{}).Question(call, s.d)
	typed := domain.Dialog{Text: "Which one?", Rows: []domain.DialogRow{{Text: "mine"}}}
	for name, tc := range map[string]struct {
		text   string
		answer domain.Answer
	}{
		"another answer":           {"mine", domain.Answer{Text: "yours"}},
		"a pick over typed text":   {"mine", domain.Answer{Picks: []int{1}}},
		"a pick over an empty row": {"", domain.Answer{Picks: []int{1}}},
	} {
		typed.Rows = []domain.DialogRow{{Text: tc.text}}
		if step, err := (mastraCode{}).Plan(q, []domain.Answer{tc.answer}).Next(typed); !errors.Is(err, ErrBegun) {
			t.Errorf("%s: %+v, %v", name, step, err)
		}
	}
	if !strings.Contains(q.Items[0].Options[2].Description, "recommended") {
		t.Error("it does not say what is recommended")
	}
}
