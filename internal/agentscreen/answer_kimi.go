package agentscreen

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/thomassbooth/floe/internal/domain"
)

// kimi knows the dialogs of Kimi Code.
type kimi struct{}

// kimiPicks are the options of a permission that floe offers. The others allow
// more than is shown, such as every later edit of the file, or ask for a reason.
var kimiPicks = map[string]bool{"Approve once": true, "Reject": true}

func (kimi) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if d.Action != c.Action {
		return nil, false
	}
	if c.Action == domain.CallAsk {
		if !distinct(c.Items) || d.Hidden > 0 && !d.Review {
			return nil, false
		}
		q := &domain.Question{ID: questionID(c.ID), Kind: domain.QuestionChoice, Items: c.Items}
		return q, kimiPage(q, d) >= 0
	}
	item := domain.QuestionItem{Header: strings.TrimSpace(d.Title + " " + c.Note)}
	switch c.Action {
	case domain.CallRun:
		if c.Dir == "" || strings.TrimSpace(c.New) == "" {
			return nil, false
		}
		item.Dir, item.Text = c.Dir, "$ "+c.New
		if c.About != "" {
			item.Text += "\n\n" + c.About
		}
	case domain.CallCreate, domain.CallEdit:
		// Nothing shows white space at the end of a line.
		if c.Path == "" || c.Old+c.New == "" || trailing(c.Old) || trailing(c.New) ||
			!sameLines(c.New, d.New) || !sameLines(c.Old, d.Old) {
			return nil, false
		}
		item.Text = c.Path + "\n\n" + d.Text
	}
	for _, r := range d.Rows {
		item.Options = append(item.Options, domain.QuestionOption{Label: r.Text, InWindow: !kimiPicks[r.Text]})
	}
	id := questionID(c.ID, item.Header, item.Dir, item.Text, c.Old, c.New)
	q := &domain.Question{ID: id, Kind: domain.QuestionPermission, Items: []domain.QuestionItem{item}}
	return q, kimiAllowShown(q, d)
}

func (kimi) Plan(q *domain.Question, answers []domain.Answer) Plan {
	return &kimiPlan{question: q, answers: answers}
}

// kimiAllowShown goes by the text of the question, as that has the whole path and
// a narrow window cuts it.
func kimiAllowShown(q *domain.Question, d domain.Dialog) bool {
	it := q.Items[0]
	if !strings.HasPrefix(it.Header, d.Title) || !slices.EqualFunc(d.Rows, it.Options, func(r domain.DialogRow, o domain.QuestionOption) bool { return r.Text == o.Label }) {
		return false
	}
	switch d.Action {
	case domain.CallRun:
		return it.Dir != "" && kimiPath(d.Path, it.Dir) && squash(d.Text) == squash(it.Text)
	case domain.CallCreate, domain.CallEdit:
		path, body, ok := strings.Cut(it.Text, "\n\n")
		return ok && it.Dir == "" && kimiPath(d.Path, path) && body == d.Text
	}
	return false
}

func kimiPath(shown, path string) bool {
	start, cut := strings.CutSuffix(shown, "...")
	return shown == path || cut && start != "" && strings.HasPrefix(path, start)
}

func trailing(s string) bool {
	for l := range strings.SplitSeq(s, "\n") {
		if strings.TrimRight(l, " \t\r") != l {
			return true
		}
	}
	return false
}

// sameLines allows for the tabs, which Kimi Code draws as three spaces.
func sameLines(text, shown string) bool { return strings.ReplaceAll(text, "\t", "   ") == shown }

// kimiPage returns the index of the question that d shows, how many there are for
// the page that sums them up, or -1.
func kimiPage(q *domain.Question, d domain.Dialog) int {
	if q.Kind != domain.QuestionChoice || d.Action != domain.CallAsk {
		return -1
	}
	if !d.Review {
		return slices.IndexFunc(q.Items, func(it domain.QuestionItem) bool { return itemShownIn(it, d) })
	}
	text, items := squash(d.Text), q.Items
	if d.Clipped {
		items = items[len(items)-1:]
	}
	for _, it := range items {
		_, after, ok := strings.Cut(text, "Q"+squash(it.Text)+"→")
		if !ok {
			return -1
		}
		text = after
	}
	return len(q.Items)
}

// kimiPlan goes by how the dialogs take keys: a digit picks an option and moves on
// to the next open question or, where several can be picked, ticks or unticks
// it, and the arrows turn the pages. Even a single question ends with a page that
// sums up the answers and has to be submitted.
type kimiPlan struct {
	question *domain.Question
	answers  []domain.Answer
	// item is the question to answer next, len(answers) once all are.
	item int
}

func (p *kimiPlan) Shows(d domain.Dialog) bool {
	if p.question.Kind == domain.QuestionPermission {
		return kimiAllowShown(p.question, d)
	}
	return kimiPage(p.question, d) >= 0
}

func (p *kimiPlan) Next(d domain.Dialog) (Step, error) {
	if !p.Shows(d) {
		return Step{}, ErrOtherScreen
	}
	if p.question.Kind == domain.QuestionPermission {
		return Step{Key: digit(p.answers[0].Picks[0]), Final: true}, nil
	}
	page := kimiPage(p.question, d)
	switch {
	case d.Typing && (page != p.item || p.answers[page].Text == ""):
		return Step{}, ErrBegun
	case page < p.item:
		return p.turn(domain.KeyRight, page+1), nil
	case page > p.item:
		return p.turn(domain.KeyLeft, page-1), nil
	case page == len(p.answers):
		if !p.summedUp(d) {
			return Step{}, ErrOtherScreen
		}
		return Step{Key: digit(1), Final: true}, nil
	}
	it, a := p.question.Items[page], p.answers[page]
	switch {
	case d.Hidden > 0 && (it.Multi || a.Text != ""):
		return Step{}, ErrOtherScreen
	case a.Text != "" && (d.Typing || !p.typed(d)):
		return p.typeIn(a.Text, d)
	case it.Multi:
		return p.tick(it, a, d)
	}
	return p.leave(digit(a.Picks[0])), nil
}

func (p *kimiPlan) turn(key rune, to int) Step {
	return Step{Key: domain.Key{Code: key}, Done: func(d domain.Dialog) bool { return kimiPage(p.question, d) == to }}
}

// leave ends the current question with key. Where that leads depends on what
// someone has answered in the window.
func (p *kimiPlan) leave(key domain.Key) Step {
	from := p.item
	return Step{Key: key, Done: func(d domain.Dialog) bool {
		page := kimiPage(p.question, d)
		if page < 0 || page == from {
			return false
		}
		p.item = from + 1
		return true
	}}
}

// typed reports whether the last row of a question with several answers has ours
// and counts.
func (p *kimiPlan) typed(d domain.Dialog) bool {
	r := d.Rows[len(d.Rows)-1]
	return r.Checked && squash(kimiOther(d)) == squash(p.answers[p.item].Text)
}

func (p *kimiPlan) typeIn(text string, d domain.Dialog) (Step, error) {
	page, multi := p.item, d.Multi
	on := func(d domain.Dialog) bool { return kimiPage(p.question, d) == page }
	holds := func(d domain.Dialog) bool { return on(d) && d.Typing && holdsEnd(kimiOther(d), text) }
	switch {
	case holds(d) && multi:
		return Step{Key: domain.Key{Code: domain.KeyEnter}, Done: func(d domain.Dialog) bool { return on(d) && !d.Typing && p.typed(d) }}, nil
	case holds(d):
		return p.leave(domain.Key{Code: domain.KeyEnter}), nil
	case kimiOther(d) != "":
		return Step{}, ErrBegun
	case d.Typing:
		return Step{Text: text, Done: holds}, nil
	}
	return Step{Key: digit(len(d.Rows)), Done: func(d domain.Dialog) bool { return on(d) && d.Typing }}, nil
}

func (p *kimiPlan) tick(it domain.QuestionItem, a domain.Answer, d domain.Dialog) (Step, error) {
	if d.Rows[len(d.Rows)-1].Checked && a.Text == "" {
		return Step{}, ErrBegun
	}
	for i := range it.Options {
		n := i + 1
		if want := slices.Contains(a.Picks, n); d.Rows[i].Checked != want {
			return Step{Key: digit(n), Done: func(d domain.Dialog) bool {
				r, ok := rowOf(d, n)
				return itemShownIn(it, d) && ok && r.Checked == want
			}}, nil
		}
	}
	return p.leave(domain.Key{Code: domain.KeyRight}), nil
}

// summedUp reports whether the last page has exactly these answers.
func (p *kimiPlan) summedUp(d domain.Dialog) bool {
	var want strings.Builder
	for i, it := range p.question.Items {
		want.WriteString("Q" + it.Text + "→" + answerText(p.answers[i], it))
	}
	text := squash(d.Text)
	if d.Clipped {
		return text != "" && strings.HasSuffix(squash(want.String()), text)
	}
	return text == squash(want.String())
}

// kimiOther is what the row to type in holds.
func kimiOther(d domain.Dialog) string {
	_, text, _ := strings.Cut(d.Rows[len(d.Rows)-1].Text, ":")
	return strings.TrimSpace(text)
}

// holdsEnd allows for a row that shows only the end of a long text. The page that
// sums up the answers has all of it.
func holdsEnd(shown, text string) bool {
	shown, text = squash(shown), squash(text)
	return shown != "" && (shown == text || utf8.RuneCountInString(shown) >= 10 && strings.HasSuffix(text, shown))
}
