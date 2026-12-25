package agentdialog

import (
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// claude knows the dialogs of Claude Code.
type claude struct{}

// claudeEmpty starts the row to type in while nothing is typed there.
const claudeEmpty = "Type something"

// claudePlan goes by how the dialogs take keys: a digit picks an option and
// moves on to the next question or, where several can be picked, ticks or
// unticks it; there, a last row below the options moves on. Several questions
// end with a review, which has to be submitted.
type claudePlan struct {
	question *domain.Question
	answers  []domain.Answer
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

func (claude) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if c.Action != domain.CallAsk {
		return permission(c, d)
	}
	if d.Action != domain.CallAsk || !distinct(c.Items) {
		return nil, false
	}
	q := &domain.Question{ID: questionID(c.ID), Kind: domain.QuestionChoice, Items: typedOver(claudeEmpty, c.Items)}
	return q, shownIn(q, d)
}

func (claude) Plan(q *domain.Question, answers []domain.Answer) Plan {
	if q.Kind == domain.QuestionPermission {
		return permissionPlan{question: q, pick: answers[0].Picks[0]}
	}
	return &claudePlan{question: q, answers: answers, boxes: make(map[int]bool)}
}

func (p *claudePlan) Shows(d domain.Dialog) bool { return shownIn(p.question, d) }

func (p *claudePlan) Next(d domain.Dialog) (Step, error) {
	if !shownIn(p.question, d) {
		return Step{}, ErrOtherScreen
	}
	if !p.started {
		if step, back, err := p.goBack(d); back || err != nil {
			return step, err
		}
		p.started = true
	}
	if p.item == len(p.answers) {
		if !d.Review || !reviewed(p.question, d, p.answers) {
			return Step{}, ErrOtherScreen
		}
		return Step{Key: digit(1), Final: true}, nil
	}
	it, a := p.question.Items[p.item], p.answers[p.item]
	switch {
	case !itemShownIn(it, d) || d.Cursor == 0:
		return Step{}, ErrOtherScreen
	case begunIn(it, a, d):
		return Step{}, ErrBegun
	case it.Multi:
		return p.tick(it, a, d)
	case a.Text == "" && d.Cursor > len(it.Options):
		// A digit would be typed as text here.
		return press(domain.KeyUp, d.Cursor-1), nil
	case a.Text == "":
		return p.leave(digit(a.Picks[0])), nil
	case d.Cursor <= len(it.Options):
		return press(domain.KeyDown, d.Cursor+1), nil
	case !typedIn(it, a, d):
		return Step{Text: a.Text, Done: func(d domain.Dialog) bool { return typedIn(it, a, d) }}, nil
	}
	return p.leave(domain.Key{Code: domain.KeyEnter}), nil
}

// goBack turns to the first question when a later one shows.
func (p *claudePlan) goBack(d domain.Dialog) (Step, bool, error) {
	i := len(p.question.Items)
	if !d.Review {
		i = slices.IndexFunc(p.question.Items, func(it domain.QuestionItem) bool { return itemShownIn(it, d) })
	}
	if i == 0 {
		return Step{}, false, nil
	}
	if !d.Review && d.Cursor > len(p.question.Items[i].Options) {
		// The arrow would move within the text.
		return Step{}, false, ErrBegun
	}
	before := p.question.Items[i-1]
	return Step{Key: domain.Key{Code: domain.KeyLeft}, Done: func(d domain.Dialog) bool { return itemShownIn(before, d) }}, true, nil
}

// tick answers a question where several options can be picked. The cursor
// passes every row on the way down, so all are known before it moves on.
func (p *claudePlan) tick(it domain.QuestionItem, a domain.Answer, d domain.Dialog) (Step, error) {
	for _, r := range d.Rows {
		p.boxes[r.Number] = r.Checked
	}
	cursor, last := d.Cursor, rowCount(it)+1
	if cursor == domain.DialogSubmit {
		cursor = last
	}
	if !p.rewound {
		if cursor > 1 {
			return press(domain.KeyUp, cursor-1), nil
		}
		p.rewound = true
	}
	for n := 1; n <= len(it.Options) && cursor <= len(it.Options); n++ {
		on, seen := p.boxes[n]
		if want := slices.Contains(a.Picks, n); seen && on != want {
			return Step{Key: digit(n), Done: func(d domain.Dialog) bool {
				r, ok := rowOf(d, n)
				return itemShownIn(it, d) && ok && r.Checked == want
			}}, nil
		}
	}
	next := cursor + 1
	if next == last {
		next = domain.DialogSubmit
	}
	switch {
	case cursor == last:
		for n := 1; n <= rowCount(it); n++ {
			want := slices.Contains(a.Picks, n) || n > len(it.Options) && a.Text != ""
			if on, seen := p.boxes[n]; !seen || on != want {
				return Step{}, ErrOtherScreen
			}
		}
		return p.leave(domain.Key{Code: domain.KeyEnter}), nil
	case cursor <= len(it.Options) || a.Text == "":
		return press(domain.KeyDown, next), nil
	case !typedIn(it, a, d):
		return Step{Text: a.Text, Done: func(d domain.Dialog) bool { return typedIn(it, a, d) }}, nil
	}
	// The down arrow could move within the text.
	return press(domain.KeyEnter, next), nil
}

// leave ends the current question with key.
func (p *claudePlan) leave(key domain.Key) Step {
	if len(p.question.Items) == 1 {
		return Step{Key: key, Final: true}
	}
	next := p.item + 1
	return Step{Key: key, Done: func(d domain.Dialog) bool {
		there := d.Review && shownIn(p.question, d)
		if next < len(p.question.Items) {
			there = itemShownIn(p.question.Items[next], d)
		}
		if there {
			p.item, p.rewound, p.boxes = next, false, make(map[int]bool)
		}
		return there
	}}
}

// press moves the cursor.
func press(key rune, cursor int) Step {
	return Step{Key: domain.Key{Code: key}, Done: func(d domain.Dialog) bool { return d.Cursor == cursor }}
}

func digit(n int) domain.Key {
	r := rune('0' + n)
	return domain.Key{Code: r, Text: string(r)}
}

// typedIn reports whether the row to type in holds exactly the answer.
func typedIn(it domain.QuestionItem, a domain.Answer, d domain.Dialog) bool {
	r, ok := rowOf(d, rowCount(it))
	return itemShownIn(it, d) && ok && d.Cursor == r.Number && squash(r.Text) == squash(a.Text)
}

// begunIn reports whether that row holds anything else.
func begunIn(it domain.QuestionItem, a domain.Answer, d domain.Dialog) bool {
	r, ok := rowOf(d, len(it.Options)+1)
	if !ok || !it.FreeText || strings.HasPrefix(r.Text, claudeEmpty) && !r.Checked {
		return false
	}
	return a.Text == "" || squash(r.Text) != squash(a.Text)
}

func answerText(a domain.Answer, it domain.QuestionItem) string {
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
