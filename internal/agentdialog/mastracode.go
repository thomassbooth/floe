package agentdialog

import (
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// mastraCode knows the dialogs of MastraCode. A letter answers a request to
// approve a tool, at once and whatever then asks. Questions have a list without
// numbers, where only the arrows and enter pick.
type mastraCode struct{}

// mastraOwn is the last row of a list where one answer can be picked. It leads to
// a field to type another one in.
const mastraOwn = "✎ Custom response..."

func (mastraCode) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	q := &domain.Question{ID: questionID(c.ID), Kind: domain.QuestionPermission, Items: c.Items}
	switch c.Action {
	case domain.CallUse:
		title, about, _ := strings.Cut(c.New, "\n")
		it := domain.QuestionItem{Header: title, Text: about, Dir: c.Dir}
		for _, r := range d.Rows {
			it.Options = append(it.Options, domain.QuestionOption{Label: r.Text, InWindow: !mastraOnce(r)})
		}
		q.Items = []domain.QuestionItem{it}
		return q, mastraAllows(it, d)
	case domain.CallAsk:
		if len(c.Items) != 1 {
			return nil, false
		}
		it := c.Items[0]
		if it.FreeText || it.Multi {
			q.Kind = domain.QuestionChoice
		}
		for i, o := range it.Options {
			if slices.ContainsFunc(it.Options[:i], func(p domain.QuestionOption) bool { return squash(p.Label) == squash(o.Label) }) {
				return nil, false
			}
		}
		return q, mastraAsks(it, d)
	}
	return nil, false
}

func (mastraCode) Plan(q *domain.Question, answers []domain.Answer) Plan {
	return mastraPlan{item: q.Items[0], answer: answers[0], allows: q.Items[0].Header != ""}
}

// mastraPlan answers the one question that a dialog has. It keeps no count of
// the keys, as the screen shows what each one did.
type mastraPlan struct {
	item   domain.QuestionItem
	answer domain.Answer
	// allows is set for a request to approve a tool.
	allows bool
}

func (p mastraPlan) Shows(d domain.Dialog) bool {
	if p.allows {
		return mastraAllows(p.item, d)
	}
	return mastraAsks(p.item, d)
}

func (p mastraPlan) Next(d domain.Dialog) (Step, error) {
	enter := domain.Key{Code: domain.KeyEnter}
	switch {
	case !p.Shows(d):
		return Step{}, ErrOtherScreen
	case p.allows:
		r := d.Rows[p.answer.Picks[0]-1]
		if !mastraOnce(r) {
			return Step{}, ErrOtherScreen
		}
		return Step{Key: domain.Key{Code: rune(r.Key[0]), Text: r.Key}, Final: true}, nil
	case mastraTypes(d):
		switch squash(d.Rows[0].Text) {
		case "":
			if p.answer.Text == "" {
				return Step{}, ErrBegun
			}
			return Step{Text: p.answer.Text, Done: func(d domain.Dialog) bool {
				return p.Shows(d) && mastraTypes(d) && squash(d.Rows[0].Text) == squash(p.answer.Text)
			}}, nil
		case squash(p.answer.Text):
			return Step{Key: enter, Final: true}, nil
		}
		return Step{}, ErrBegun
	}

	starts, _ := mastraList(p.item, d)
	at := slices.Index(starts, d.Cursor-1)
	to := len(p.item.Options)
	if p.answer.Text == "" {
		to = p.answer.Picks[len(p.answer.Picks)-1] - 1
	}
	if p.item.Multi {
		for i := range p.item.Options {
			want := slices.Contains(p.answer.Picks, i+1)
			if d.Rows[starts[i]].Checked == want {
				continue
			}
			if at == i {
				return Step{Key: domain.Key{Code: ' ', Text: " "}, Done: func(d domain.Dialog) bool {
					starts, ok := mastraList(p.item, d)
					return ok && p.Shows(d) && d.Rows[starts[i]].Checked == want
				}}, nil
			}
			to = i
			break
		}
	}
	switch {
	case at < to:
		return p.move(domain.KeyDown, at+1), nil
	case at > to:
		return p.move(domain.KeyUp, at-1), nil
	case p.answer.Text != "":
		return Step{Key: enter, Done: func(d domain.Dialog) bool { return p.Shows(d) && mastraTypes(d) }}, nil
	}
	return Step{Key: enter, Final: true}, nil
}

func (p mastraPlan) move(key rune, to int) Step {
	return Step{Key: domain.Key{Code: key}, Done: func(d domain.Dialog) bool {
		starts, ok := mastraList(p.item, d)
		return ok && p.Shows(d) && d.Cursor-1 == starts[to]
	}}
}

// mastraOnce reports whether a row allows or refuses what is shown and nothing
// else. The others allow all that comes later as well.
func mastraOnce(r domain.DialogRow) bool {
	return r.Key == "y" && r.Text == "yes" || r.Key == "n" && r.Text == "no"
}

func mastraAllows(it domain.QuestionItem, d domain.Dialog) bool {
	return d.Action == domain.CallUse && squash(d.New) == squash(it.Header+it.Text) && slices.ContainsFunc(d.Rows, mastraOnce) &&
		slices.EqualFunc(d.Rows, it.Options, func(r domain.DialogRow, o domain.QuestionOption) bool { return r.Text == o.Label })
}

func mastraAsks(it domain.QuestionItem, d domain.Dialog) bool {
	if d.Action != domain.CallAsk || d.Clipped || d.Multi != it.Multi || squash(it.Text) == "" || squash(d.Text) != squash(it.Text) {
		return false
	}
	if mastraTypes(d) {
		return !it.Multi
	}
	starts, ok := mastraList(it, d)
	return ok && slices.Contains(starts, d.Cursor-1)
}

// mastraTypes reports whether d has a field to type in and no list.
func mastraTypes(d domain.Dialog) bool { return d.Cursor == 0 && len(d.Rows) == 1 }

// mastraList returns the place in d's rows at which each answer of the list
// begins. An answer that wraps goes on in rows that look like others, so only
// what it says shows where it ends.
func mastraList(it domain.QuestionItem, d domain.Dialog) (starts []int, ok bool) {
	var want []string
	for _, o := range it.Options {
		want = append(want, squash(o.Label+o.Description))
	}
	if len(want) == 0 || mastraTypes(d) {
		return nil, false
	}
	if !it.Multi {
		want = append(want, squash(mastraOwn))
	}
	at := 0
	for _, w := range want {
		starts = append(starts, at)
		for left := w; left != "" || at == starts[len(starts)-1]; at++ {
			if at == len(d.Rows) {
				return nil, false
			}
			line := squash(d.Rows[at].Text)
			if left, ok = strings.CutPrefix(left, line); !ok || line == "" {
				return nil, false
			}
		}
	}
	return starts, at == len(d.Rows)
}
