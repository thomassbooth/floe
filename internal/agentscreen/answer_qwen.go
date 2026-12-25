package agentscreen

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// qwen knows the dialogs of Qwen Code. In one for permission, a digit picks an
// option and submits it.
type qwen struct{}

const (
	qwenYes = "Yes, allow once"
	qwenNo  = "No, suggest changes (esc)"
	// qwenYesDefault is there when auto mode could not decide. It has Qwen Code
	// ask more often from then on.
	qwenYesDefault = "Switch to Default Mode and allow once (recommended)"
	// qwenEmpty starts the row to type in while nothing is typed there.
	qwenEmpty = "Type something"
)

// Question offers only the options that allow nothing but what is shown. The
// others also allow what comes later, and calls that wait already.
func (qwen) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if c.Action == domain.CallAsk {
		d = wholly(c.Items, d)
		if d.Action != domain.CallAsk || d.Clipped && !d.Review || !distinct(c.Items) {
			return nil, false
		}
		q := &domain.Question{ID: questionID(c.ID), Kind: domain.QuestionChoice, Items: typedOver(qwenEmpty, c.Items)}
		return q, shownIn(q, d)
	}
	if c.Dir == "" {
		return nil, false
	}
	if c.Action != domain.CallRun {
		c.Path = qwenPath(c)
	}
	if squash(c.Path) != squash(d.Path) {
		return nil, false
	}
	if c.Action == domain.CallRun {
		// Once wrapped, there is no telling where its spaces are.
		d.Text = strings.Replace(d.Text, "[in "+d.Path+"]", "[in "+c.Path+"]", 1)
	}
	d.Text = noted(d.Text, c.Note)
	q, ok := permission(c, d)
	if !ok {
		return nil, false
	}
	if c.Action == domain.CallRun {
		q.Items[0].Dir = c.Dir
	}
	options := q.Items[0].Options
	if len(options) < 2 || options[0].Label != qwenYes || options[len(options)-1].Label != qwenNo {
		return nil, false
	}
	for i := range options[:len(options)-1] {
		options[i].InWindow = i > 0 && options[i].Label != qwenYesDefault
	}
	return q, true
}

// qwenPath is how a dialog shows the path of a file: from where Qwen Code works,
// if it is below that.
func qwenPath(c domain.ToolCall) string {
	path, err := filepath.Rel(c.Dir, c.Path)
	if err != nil || path == ".." || strings.HasPrefix(path, "../") {
		return filepath.Clean(c.Path)
	}
	return path
}

func (qwen) Plan(q *domain.Question, answers []domain.Answer) Plan {
	if q.Kind == domain.QuestionPermission {
		return permissionPlan{question: q, pick: answers[0].Picks[0]}
	}
	return &qwenPlan{question: q, answers: answers}
}

// wholly returns d as not clipped if all that is out of sight is the name of the
// call, which leaves the header and the text of the question.
func wholly(items []domain.QuestionItem, d domain.Dialog) domain.Dialog {
	if d.Clipped && !d.Review && slices.ContainsFunc(items, func(it domain.QuestionItem) bool {
		text := squash(d.Text)
		return text == squash(it.Text) || text == squash(it.Header+it.Text)
	}) {
		d.Clipped = false
		if len(items) == 1 {
			d.Text = items[0].Text
		}
	}
	return d
}

// qwenPlan goes by how the dialogs take keys. Where one option can be picked, a
// digit picks it and moves on. Where several can, it only moves the cursor, a
// space ticks, and enter moves on. The row to type in is the last, shows only the
// end of a long text while the cursor is there, and takes digits as text. Several
// questions end with a review, where a digit only moves too.
type qwenPlan struct {
	question *domain.Question
	answers  []domain.Answer
	// item is the question being answered, len(answers) for the review.
	item int
	// started is set once the plan is on its first question.
	started bool
	// typed is set once floe typed the answer, and written once all of that was
	// seen to be right.
	typed, written bool
}

func (p *qwenPlan) Shows(d domain.Dialog) bool {
	return shownIn(p.question, wholly(p.question.Items, d))
}

// at reports whether d shows a question by its number. All of its text can be out
// of sight, and then only its options tell.
func (p *qwenPlan) at(item int, d domain.Dialog) bool {
	for i, it := range p.question.Items {
		if i != item && d.Text == "" && itemShownIn(it, d) {
			return false
		}
	}
	return itemShownIn(p.question.Items[item], d)
}

func (p *qwenPlan) Next(d domain.Dialog) (Step, error) {
	d = wholly(p.question.Items, d)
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
		switch {
		case !d.Review || !reviewed(p.question, d, p.answers):
			return Step{}, ErrOtherScreen
		case d.Cursor != 1:
			return press(domain.KeyUp, 1), nil
		}
		return Step{Key: domain.Key{Code: domain.KeyEnter}, Final: true}, nil
	}
	it, a := p.question.Items[p.item], p.answers[p.item]
	field := rowCount(it)
	switch {
	case !p.at(p.item, d):
		return Step{}, ErrOtherScreen
	case a.Text != "" && d.Cursor == field:
		return p.write(it, a, d)
	case begunIn(it, a, d):
		return Step{}, ErrBegun
	case d.Cursor == field:
		// A digit would be typed as text here.
		return press(domain.KeyUp, field-1), nil
	case !it.Multi && a.Text == "":
		return p.leave(digit(a.Picks[0])), nil
	}
	if it.Multi {
		for n := 1; n < field; n++ {
			r, want := d.Rows[n-1], slices.Contains(a.Picks, n)
			if r.Checked == want {
				continue
			}
			if d.Cursor != n {
				return jumpTo(n), nil
			}
			return Step{Key: domain.Key{Code: domain.KeySpace, Text: " "}, Done: func(d domain.Dialog) bool {
				d = wholly(p.question.Items, d)
				return p.at(p.item, d) && d.Rows[n-1].Checked == want
			}}, nil
		}
	}
	if a.Text != "" {
		p.written = typedAt(d, a)
		if !p.written || !it.Multi {
			return jumpTo(field), nil
		}
	}
	if d.Rows[field-1].Checked != (a.Text != "") {
		return Step{}, ErrOtherScreen
	}
	return p.leave(domain.Key{Code: domain.KeyEnter}), nil
}

// write types an answer in the row the cursor is on, and goes to look at all of
// it from the row above before it is submitted.
func (p *qwenPlan) write(it domain.QuestionItem, a domain.Answer, d domain.Dialog) (Step, error) {
	end := func(d domain.Dialog) bool {
		d = wholly(p.question.Items, d)
		if !p.at(p.item, d) || d.Cursor != rowCount(it) {
			return false
		}
		shown := d.Rows[d.Cursor-1].Text
		return shown != "" && !strings.HasPrefix(shown, qwenEmpty) && strings.HasSuffix(squash(a.Text), squash(shown))
	}
	switch {
	case strings.HasPrefix(d.Rows[d.Cursor-1].Text, qwenEmpty) && !d.Rows[d.Cursor-1].Checked:
		p.typed = true
		return Step{Text: a.Text, Done: end}, nil
	case !end(d) && p.typed:
		// For a moment it can show the start of a long text.
		return Step{}, ErrOtherScreen
	case !end(d):
		return Step{}, ErrBegun
	case p.written:
		return p.leave(domain.Key{Code: domain.KeyEnter}), nil
	}
	return press(domain.KeyUp, d.Cursor-1), nil
}

// typedAt reports whether the row to type in holds exactly the answer.
func typedAt(d domain.Dialog, a domain.Answer) bool {
	return squash(d.Rows[len(d.Rows)-1].Text) == squash(a.Text)
}

func jumpTo(row int) Step {
	return Step{Key: digit(row), Done: func(d domain.Dialog) bool { return d.Cursor == row }}
}

// goBack turns to the first question when a later one shows.
func (p *qwenPlan) goBack(d domain.Dialog) (Step, bool, error) {
	items := p.question.Items
	i := 0
	for i < len(items) && !p.at(i, d) {
		i++
	}
	switch {
	case i == 0:
		return Step{}, false, nil
	case i == len(items) && !d.Review:
		return Step{}, false, ErrOtherScreen
	}
	if !d.Review && d.Cursor > len(items[i].Options) {
		// The arrow would move within the text.
		return Step{}, false, ErrBegun
	}
	return Step{Key: domain.Key{Code: domain.KeyLeft}, Done: func(d domain.Dialog) bool { return p.at(i-1, d) }}, true, nil
}

// leave ends the current question with key.
func (p *qwenPlan) leave(key domain.Key) Step {
	if len(p.question.Items) == 1 {
		return Step{Key: key, Final: true}
	}
	next := p.item + 1
	return Step{Key: key, Done: func(d domain.Dialog) bool {
		there := d.Review && shownIn(p.question, d)
		if next < len(p.question.Items) {
			there = p.at(next, d)
		}
		if there {
			p.item, p.typed, p.written = next, false, false
		}
		return there
	}}
}
