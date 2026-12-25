package agentscreen

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// maki knows Maki's prompt for permission, which may show only a part of the
// call, and its question tool, which takes arrows but no numbers.
type maki struct{}

const (
	makiAllow = "Allow"
	makiDeny  = "Deny"
	// makiGuide is what the prompt tells the agent about a No, unless someone
	// types something else there.
	makiGuide     = "Do not retry. Try a different approach or ask the user for guidance."
	makiOwnAnswer = "Type your own answer"
	makiReview    = "→"
)

// errMakiBackslash is there as Maki takes one before enter for a line break.
var errMakiBackslash = errors.New("a typed answer to Maki cannot end with a backslash")

// Question offers only what holds for this one call. What it shows is the whole
// call, from the plugin.
func (maki) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if d.Clipped || d.Action != c.Action {
		return nil, false
	}
	if c.Action == domain.CallAsk {
		if !makiCanAsk(c.Items) {
			return nil, false
		}
		id := []string{c.ID}
		for _, it := range c.Items {
			id = append(id, it.Text)
		}
		q := &domain.Question{ID: questionID(id...), Kind: domain.QuestionChoice, Items: c.Items}
		return q, makiShown(q, d) >= 0
	}
	item := domain.QuestionItem{
		Text: c.New, Dir: c.Dir, Parts: makiParts(d),
		Options: []domain.QuestionOption{{Label: makiAllow}, {Label: makiDeny}},
	}
	switch {
	case c.Action == domain.CallRun && c.Dir != "":
		item.Header = "Run a command"
	case c.Action == domain.CallCreate && c.Path != "":
		item.Header = "Write a file"
		item.Text = c.Path + "\n\n" + c.New
	default:
		return nil, false
	}
	if len(c.Parts) == 0 || c.New == "" || !slices.EqualFunc(c.Parts, d.Parts, func(a, b string) bool { return squash(a) == squash(b) }) ||
		!d.Typing && !(makiHas(d, "y", makiAllow) && makiHas(d, "n", makiDeny)) {
		return nil, false
	}
	id := append([]string{c.ID, c.Dir, item.Text}, item.Parts...)
	return &domain.Question{ID: questionID(id...), Kind: domain.QuestionPermission, Items: []domain.QuestionItem{item}}, true
}

func (maki) Plan(q *domain.Question, answers []domain.Answer) Plan {
	if q.Kind == domain.QuestionPermission {
		return makiPermissionPlan{question: q, allow: answers[0].Picks[0] == 1}
	}
	return &makiPlan{question: q, answers: answers}
}

func makiHas(d domain.Dialog, key, text string) bool {
	return slices.ContainsFunc(d.Rows, func(r domain.DialogRow) bool { return r.Key == key && r.Text == text })
}

func makiParts(d domain.Dialog) []string {
	out := []string{d.Title}
	for _, p := range d.Parts {
		out = append(out, squash(p))
	}
	return out
}

type makiPermissionPlan struct {
	question *domain.Question
	allow    bool
}

func (p makiPermissionPlan) Shows(d domain.Dialog) bool {
	return !d.Clipped && d.Action != domain.CallAsk && slices.Equal(makiParts(d), p.question.Items[0].Parts)
}

// Next lets a No go without a word to the agent of the user's own, which Maki
// asks for in a step of its own.
func (p makiPermissionPlan) Next(d domain.Dialog) (Step, error) {
	switch {
	case !p.Shows(d):
		return Step{}, ErrOtherScreen
	case d.Typing && (p.allow || squash(d.Text) != squash(makiGuide)):
		return Step{}, ErrBegun
	case d.Typing:
		return Step{Key: domain.Key{Code: domain.KeyEnter}, Final: true}, nil
	case p.allow:
		return Step{Key: letter('y'), Final: true}, nil
	}
	return Step{Key: letter('n'), Done: func(d domain.Dialog) bool { return p.Shows(d) && d.Typing }}, nil
}

func letter(r rune) domain.Key { return domain.Key{Code: r, Text: string(r)} }

// makiPlan answers one question after the other, from the first with nothing
// picked in any. Several, or one where several can be picked, end with a review.
type makiPlan struct {
	question *domain.Question
	answers  []domain.Answer
	item     int
	// begun is set once the plan has seen the item as nobody had touched it.
	begun bool
}

func makiCanAsk(items []domain.QuestionItem) bool {
	for i, it := range items {
		labels := map[string]bool{makiOwnAnswer: true}
		for _, o := range it.Options {
			// Maki tells options apart by their label alone.
			if squash(o.Label) == "" || labels[o.Label] {
				return false
			}
			labels[o.Label] = true
		}
		if squash(it.Text) == "" || len(it.Options) == 0 ||
			slices.ContainsFunc(items[:i], func(o domain.QuestionItem) bool { return squash(o.Text) == squash(it.Text) }) {
			return false
		}
	}
	return len(items) > 0
}

// makiShown says which item d shows, len(q.Items) for the review, or -1.
func makiShown(q *domain.Question, d domain.Dialog) int {
	switch {
	case d.Action != domain.CallAsk || d.Clipped:
		return -1
	case d.Review:
		text := squash(d.Text)
		for i, it := range q.Items {
			_, after, ok := strings.Cut(text, makiReviewOf(i, it))
			if !ok {
				return -1
			}
			text = after
		}
		return len(q.Items)
	}
	return slices.IndexFunc(q.Items, func(it domain.QuestionItem) bool { return makiItemShown(it, d) })
}

func makiReviewOf(i int, it domain.QuestionItem) string {
	return strconv.Itoa(i+1) + "." + squash(it.Text) + makiReview
}

func makiItemShown(it domain.QuestionItem, d domain.Dialog) bool {
	if d.Multi != it.Multi || squash(d.Text) != squash(it.Text) || len(d.Rows) != len(it.Options)+1 {
		return false
	}
	for i, o := range it.Options {
		want := o.Label
		if o.Description != "" {
			want += "-" + o.Description
		}
		if squash(d.Rows[i].Text) != squash(want) {
			return false
		}
	}
	return true
}

func (p *makiPlan) Shows(d domain.Dialog) bool { return makiShown(p.question, d) >= 0 }

func (p *makiPlan) Next(d domain.Dialog) (Step, error) {
	shown := makiShown(p.question, d)
	if shown < 0 {
		return Step{}, ErrOtherScreen
	}
	if p.item == len(p.answers) {
		if shown != p.item || !p.reviewed(d) {
			return Step{}, ErrOtherScreen
		}
		return Step{Key: domain.Key{Code: domain.KeyEnter}, Final: true}, nil
	}
	it, a := p.question.Items[p.item], p.answers[p.item]
	own := len(it.Options) + 1
	if !p.begun {
		if strings.HasSuffix(a.Text, `\`) {
			return Step{}, errMakiBackslash
		}
		if shown != p.item || d.Typing || slices.ContainsFunc(d.Rows, func(r domain.DialogRow) bool { return r.Checked }) {
			return Step{}, ErrBegun
		}
		p.begun = true
	}
	if shown != p.item {
		return Step{}, ErrOtherScreen
	}
	if a.Text != "" {
		return p.write(it, a.Text, d)
	}
	if d.Typing || d.Rows[own-1].Checked {
		return Step{}, ErrBegun
	}
	if !it.Multi {
		if step, there := moveTo(a.Picks[0], d); !there {
			return step, nil
		}
		return p.leave(domain.KeyEnter), nil
	}
	for i := range it.Options {
		want := slices.Contains(a.Picks, i+1)
		if d.Rows[i].Checked == want {
			continue
		}
		if !want {
			return Step{}, ErrBegun
		}
		if step, there := moveTo(i+1, d); !there {
			return step, nil
		}
		return Step{Key: domain.Key{Code: domain.KeyEnter}, Done: func(d domain.Dialog) bool {
			return makiItemShown(it, d) && d.Rows[i].Checked
		}}, nil
	}
	return p.leave(domain.KeyTab), nil
}

// write types an answer in the last row, which enter opens and closes again.
func (p *makiPlan) write(it domain.QuestionItem, text string, d domain.Dialog) (Step, error) {
	last := len(it.Options)
	enter := domain.Key{Code: domain.KeyEnter}
	written := func(d domain.Dialog) bool {
		return makiItemShown(it, d) && !d.Typing && d.Rows[last].Checked && squash(d.Rows[last].Text) == squash(makiOwnAnswer+" - "+text)
	}
	switch {
	case slices.ContainsFunc(d.Rows[:last], func(r domain.DialogRow) bool { return r.Checked }):
		return Step{}, ErrBegun
	case !d.Typing && it.Multi && written(d):
		return p.leave(domain.KeyTab), nil
	case !d.Typing && d.Rows[last].Checked:
		return Step{}, ErrBegun
	case !d.Typing:
		if step, there := moveTo(last+1, d); !there {
			return step, nil
		}
		return Step{Key: enter, Done: func(d domain.Dialog) bool { return makiItemShown(it, d) && d.Typing }}, nil
	case d.Rows[last].Text == "":
		return Step{Text: text, Done: func(d domain.Dialog) bool {
			return makiItemShown(it, d) && d.Typing && squash(d.Rows[last].Text) == squash(text)
		}}, nil
	case squash(d.Rows[last].Text) != squash(text):
		return Step{}, ErrBegun
	case it.Multi:
		return Step{Key: enter, Done: written}, nil
	}
	return p.leave(domain.KeyEnter), nil
}

// leave ends the current item with key.
func (p *makiPlan) leave(key rune) Step {
	step := Step{Key: domain.Key{Code: key}}
	if len(p.question.Items) == 1 && !p.question.Items[0].Multi {
		step.Final = true
		return step
	}
	next := p.item + 1
	step.Done = func(d domain.Dialog) bool {
		if makiShown(p.question, d) != next {
			return false
		}
		p.item, p.begun = next, false
		return true
	}
	return step
}

// moveTo moves the cursor one row towards the one numbered row.
func moveTo(row int, d domain.Dialog) (step Step, there bool) {
	switch {
	case d.Cursor < row:
		return press(domain.KeyDown, d.Cursor+1), false
	case d.Cursor > row:
		return press(domain.KeyUp, d.Cursor-1), false
	}
	return Step{}, true
}

// reviewed reports whether d sums up exactly these answers.
func (p *makiPlan) reviewed(d domain.Dialog) bool {
	want := ""
	for i, it := range p.question.Items {
		want += makiReviewOf(i, it) + squash(answerText(p.answers[i], it))
	}
	return squash(d.Text) == want
}
