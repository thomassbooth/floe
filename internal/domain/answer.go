package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Answer answers one QuestionItem: with Text when set, else with the options
// in Picks, counted from 1.
type Answer struct {
	Picks []int
	Text  string
}

func (a Answer) in(it QuestionItem) string {
	if a.Text != "" {
		return a.Text
	}
	var labels []string
	for i, o := range it.Options {
		if slices.Contains(a.Picks, i+1) {
			labels = append(labels, o.Label)
		}
	}
	return strings.Join(labels, ", ")
}

// typeHere starts the row to type in while nothing is typed there.
const typeHere = "Type something"

// maxAnswerText is about what fits in a window along with the question. floe
// submits an answer only once it can read it back.
const maxAnswerText = 1000

// Check reports whether answers fit the question: one for each item, picking
// options it has or typing where it can be.
func (q *Question) Check(answers []Answer) error {
	if len(answers) != len(q.Items) {
		return fmt.Errorf("the question wants %d answers, one for each item, not %d", len(q.Items), len(answers))
	}
	for i, a := range answers {
		if err := q.Items[i].check(a); err != nil {
			return fmt.Errorf("answer %d: %w", i+1, err)
		}
	}
	return nil
}

func (it QuestionItem) check(a Answer) error {
	switch {
	case a.Text != "" && !it.FreeText:
		return errors.New("the question takes no typed answer")
	case a.Text != "" && len(a.Picks) > 0:
		return errors.New("an answer either picks options or is typed")
	case a.Text != "":
		return CheckAnswerText(a.Text)
	case len(a.Picks) == 0:
		return errors.New("it is empty")
	case len(a.Picks) > 1 && !it.Multi:
		return errors.New("the question takes only one option")
	}
	for i, p := range a.Picks {
		if p < 1 || p > len(it.Options) {
			return fmt.Errorf("there is no option %d, only 1 to %d", p, len(it.Options))
		}
		if slices.Contains(a.Picks[:i], p) {
			return fmt.Errorf("option %d is picked twice", p)
		}
	}
	return nil
}

// CheckAnswerText refuses a typed answer that could do more than fill in a
// line, such as submit it early or press keys, or that floe could not
// recognise once typed.
func CheckAnswerText(s string) error {
	switch {
	case strings.TrimSpace(s) == "":
		return errors.New("it is empty")
	case strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }):
		return errors.New("a typed answer is one line, without control or invisible characters")
	case utf8.RuneCountInString(s) > maxAnswerText:
		return fmt.Errorf("a typed answer has at most %d characters", maxAnswerText)
	case strings.HasPrefix(s, typeHere):
		return fmt.Errorf("a typed answer cannot start with %q, as the empty field does", typeHere)
	}
	return nil
}

// Errors that end an answer.
var (
	ErrQuestionGone = errors.New("the agent no longer asks that question")
	ErrOtherScreen  = errors.New("the window does not show the question as expected")
	ErrBegun        = errors.New("someone has begun to type an answer in the window")
)

// AnswerPlan works out, from what the window shows, how to answer a question
// one key at a time. It goes by Claude Code's dialogs: a digit picks an option
// and moves on to the next question or, where several can be picked, ticks or
// unticks it; there, a last row below the options moves on. Several questions
// end with a review, which has to be submitted.
type AnswerPlan struct {
	question *Question
	answers  []Answer
	// item is the question being answered, len(answers) for the review.
	item int
	// started is set once the plan is on its first question.
	started bool
	// rewound is set once the cursor has been on the first row of a Multi
	// item, and boxes holds which of its rows are ticked, as last seen, since
	// they need not all fit on the screen at once.
	rewound bool
	boxes   map[int]bool
}

// AnswerStep is one thing to type: Text if set, else Key.
type AnswerStep struct {
	Key  Key
	Text string
	// Final submits the answer: after it the question should go.
	Final bool
	// Done says whether a dialog shows that a step that is not Final worked.
	Done func(Dialog) bool
}

// NewAnswerPlan plans answers that pass Check.
func NewAnswerPlan(q *Question, answers []Answer) *AnswerPlan {
	return &AnswerPlan{question: q, answers: answers, boxes: make(map[int]bool)}
}

// Shows reports whether d still asks the question.
func (p *AnswerPlan) Shows(d Dialog) bool { return p.question.shownIn(d) }

// Next returns what to type next. Until it is typed, the same dialog gets the
// same step.
func (p *AnswerPlan) Next(d Dialog) (AnswerStep, error) {
	if !p.question.shownIn(d) {
		return AnswerStep{}, ErrOtherScreen
	}
	if p.question.Kind == QuestionPermission {
		return AnswerStep{Key: digit(p.answers[0].Picks[0]), Final: true}, nil
	}
	if !p.started {
		if step, back, err := p.goBack(d); back || err != nil {
			return step, err
		}
		p.started = true
	}
	if p.item == len(p.answers) {
		if !d.Review || !p.question.reviewed(d, p.answers) {
			return AnswerStep{}, ErrOtherScreen
		}
		return AnswerStep{Key: digit(1), Final: true}, nil
	}
	it, a := p.question.Items[p.item], p.answers[p.item]
	switch {
	case !it.shownIn(d) || d.Cursor == 0:
		return AnswerStep{}, ErrOtherScreen
	case it.begun(a, d):
		return AnswerStep{}, ErrBegun
	case it.Multi:
		return p.tick(it, a, d)
	case a.Text == "" && d.Cursor > len(it.Options):
		// A digit would be typed as text here.
		return press(KeyUp, d.Cursor-1), nil
	case a.Text == "":
		return p.leave(digit(a.Picks[0])), nil
	case d.Cursor <= len(it.Options):
		return press(KeyDown, d.Cursor+1), nil
	case !it.typed(a, d):
		return AnswerStep{Text: a.Text, Done: func(d Dialog) bool { return it.typed(a, d) }}, nil
	}
	return p.leave(Key{Code: KeyEnter}), nil
}

// goBack turns to the first question when a later one shows.
func (p *AnswerPlan) goBack(d Dialog) (AnswerStep, bool, error) {
	i := len(p.question.Items)
	if !d.Review {
		i = slices.IndexFunc(p.question.Items, func(it QuestionItem) bool { return it.shownIn(d) })
	}
	if i == 0 {
		return AnswerStep{}, false, nil
	}
	if !d.Review && d.Cursor > len(p.question.Items[i].Options) {
		// The arrow would move within the text.
		return AnswerStep{}, false, ErrBegun
	}
	return AnswerStep{Key: Key{Code: KeyLeft}, Done: p.question.Items[i-1].shownIn}, true, nil
}

// tick answers a question where several options can be picked. The cursor
// passes every row on the way down, so all are known before it moves on.
func (p *AnswerPlan) tick(it QuestionItem, a Answer, d Dialog) (AnswerStep, error) {
	for _, r := range d.Rows {
		p.boxes[r.Number] = r.Checked
	}
	cursor, last := d.Cursor, it.rows()+1
	if cursor == DialogSubmit {
		cursor = last
	}
	if !p.rewound {
		if cursor > 1 {
			return press(KeyUp, cursor-1), nil
		}
		p.rewound = true
	}
	for n := 1; n <= len(it.Options) && cursor <= len(it.Options); n++ {
		on, seen := p.boxes[n]
		if want := slices.Contains(a.Picks, n); seen && on != want {
			return AnswerStep{Key: digit(n), Done: func(d Dialog) bool {
				r, ok := d.row(n)
				return it.shownIn(d) && ok && r.Checked == want
			}}, nil
		}
	}
	next := cursor + 1
	if next == last {
		next = DialogSubmit
	}
	switch {
	case cursor == last:
		for n := 1; n <= it.rows(); n++ {
			want := slices.Contains(a.Picks, n) || n > len(it.Options) && a.Text != ""
			if on, seen := p.boxes[n]; !seen || on != want {
				return AnswerStep{}, ErrOtherScreen
			}
		}
		return p.leave(Key{Code: KeyEnter}), nil
	case cursor <= len(it.Options) || a.Text == "":
		return press(KeyDown, next), nil
	case !it.typed(a, d):
		return AnswerStep{Text: a.Text, Done: func(d Dialog) bool { return it.typed(a, d) }}, nil
	}
	// The down arrow could move within the text.
	return press(KeyEnter, next), nil
}

// leave ends the current question with key.
func (p *AnswerPlan) leave(key Key) AnswerStep {
	if len(p.question.Items) == 1 {
		return AnswerStep{Key: key, Final: true}
	}
	next := p.item + 1
	return AnswerStep{Key: key, Done: func(d Dialog) bool {
		there := d.Review && p.question.shownIn(d)
		if next < len(p.question.Items) {
			there = p.question.Items[next].shownIn(d)
		}
		if there {
			p.item, p.rewound, p.boxes = next, false, make(map[int]bool)
		}
		return there
	}}
}

// press moves the cursor.
func press(key rune, cursor int) AnswerStep {
	return AnswerStep{Key: Key{Code: key}, Done: func(d Dialog) bool { return d.Cursor == cursor }}
}

func digit(n int) Key {
	r := rune('0' + n)
	return Key{Code: r, Text: string(r)}
}

// typed reports whether the row to type in holds exactly the answer.
func (it QuestionItem) typed(a Answer, d Dialog) bool {
	r, ok := d.row(it.rows())
	return it.shownIn(d) && ok && d.Cursor == r.Number && squash(r.Text) == squash(a.Text)
}

// begun reports whether that row holds anything else.
func (it QuestionItem) begun(a Answer, d Dialog) bool {
	r, ok := d.row(len(it.Options) + 1)
	if !ok || !it.FreeText || strings.HasPrefix(r.Text, typeHere) && !r.Checked {
		return false
	}
	return a.Text == "" || squash(r.Text) != squash(a.Text)
}
