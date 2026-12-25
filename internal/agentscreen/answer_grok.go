package agentscreen

import (
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// grok knows the cards of xAI's Grok Build that ask to run a command or for one
// of several answers. A digit picks an option and submits it, or goes on to the
// next question. The last question submits them all, those left open too.
type grok struct{}

const (
	grokAlways = "Yes, and don't ask again for anything (always-approve mode)"
	grokYes    = "Yes, proceed"
	grokNo     = "No, reject (type to add feedback)"
	// grokEmpty is all of the row to type in while nothing is typed there.
	grokEmpty = "Type your answer here"
)

func (grok) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if c.Action != d.Action {
		return nil, false
	}
	if c.Action == domain.CallAsk {
		if !distinct(c.Items) || slices.ContainsFunc(c.Items, func(it domain.QuestionItem) bool { return it.Multi }) {
			// In some versions a digit ticks one of several, in others it submits
			// that one alone, and the screen does not tell which.
			return nil, false
		}
		q := &domain.Question{ID: questionID(c.ID), Kind: domain.QuestionChoice, Items: typedOver(grokEmpty, c.Items)}
		return q, grokItem(q, d) >= 0
	}
	options, ok := grokOptions(d)
	if !ok || c.Action != domain.CallRun || c.Dir == "" || !matches(c, d) {
		return nil, false
	}
	// The screen may lack a tab that the command has.
	text, found := strings.CutSuffix(d.Text, d.New)
	if !found {
		return nil, false
	}
	id := []string{c.ID, squash(d.Text)}
	for i := range options {
		id = append(id, options[i].Label)
		if options[i].Label == grokYes {
			options[i].Description = c.Note
		}
	}
	it := domain.QuestionItem{Header: d.Title, Text: text + c.New, Dir: c.Dir, Options: options}
	return &domain.Question{ID: questionID(id...), Kind: domain.QuestionPermission, Items: []domain.QuestionItem{it}}, true
}

func (grok) Plan(q *domain.Question, answers []domain.Answer) Plan {
	if q.Kind == domain.QuestionPermission {
		return grokRunPlan{question: q, pick: answers[0].Picks[0]}
	}
	return &grokAskPlan{question: q, answers: answers}
}

// grokOptions returns the rows of a permission by their number. Which row has
// which number changes between versions and commands, so only the labels say what
// a row does. In 1.0.116 the one that approves everything from then on has no
// number, and the others leave its number out. The list can be cut without a
// sign, so every number has to be accounted for.
func grokOptions(d domain.Dialog) ([]domain.QuestionOption, bool) {
	if len(d.Rows) == 0 || len(d.Rows) > 9 {
		return nil, false
	}
	options := make([]domain.QuestionOption, len(d.Rows))
	unnumbered := domain.QuestionOption{}
	yes, no, always := 0, 0, 0
	for _, r := range d.Rows {
		o := domain.QuestionOption{Label: r.Text}
		switch {
		case r.Text == grokAlways:
			o.InWindow = true
			always++
		case r.Text == grokYes:
			yes++
		case r.Text == grokNo:
			o.Label, o.Description = "No, reject", "Rejecting it also ends Grok's turn."
			no++
		case strings.HasPrefix(r.Text, "Always allow: "), strings.HasPrefix(r.Text, "Never allow: "):
			// Grok remembers it, for commands that only start like this too.
			o.InWindow = true
		default:
			return nil, false
		}
		switch {
		case r.Number == 0 && r.Text == grokAlways:
			unnumbered = o
		case r.Number < 1 || r.Number > len(options) || options[r.Number-1].Label != "":
			return nil, false
		default:
			options[r.Number-1] = o
		}
	}
	if yes != 1 || no != 1 || always != 1 {
		return nil, false
	}
	for i := range options {
		if options[i].Label == "" {
			options[i] = unnumbered // there is one gap, as no number comes twice
		}
	}
	return options, true
}

type grokRunPlan struct {
	question *domain.Question
	pick     int
}

func (p grokRunPlan) Shows(d domain.Dialog) bool {
	it := p.question.Items[0]
	options, ok := grokOptions(d)
	return ok && d.Action == domain.CallRun && squash(d.Text) == squash(it.Text) &&
		slices.EqualFunc(options, it.Options, func(a, b domain.QuestionOption) bool { return a.Label == b.Label })
}

func (p grokRunPlan) Next(d domain.Dialog) (Step, error) {
	if !p.Shows(d) {
		return Step{}, ErrOtherScreen
	}
	return Step{Key: digit(p.pick), Final: true}, nil
}

// grokItem returns which question of q shows, or -1.
func grokItem(q *domain.Question, d domain.Dialog) int {
	return slices.IndexFunc(q.Items, func(it domain.QuestionItem) bool { return grokShows(it, d) })
}

func grokShows(it domain.QuestionItem, d domain.Dialog) bool {
	if d.Action != domain.CallAsk || d.Multi || len(d.Rows) == 0 || squash(d.Text) != squash(it.Text) {
		return false
	}
	options := d.Rows[:len(d.Rows)-1]
	// What someone types can take the room of the options.
	if len(options) != len(it.Options) && !grokTyping(d) {
		return false
	}
	for _, r := range options {
		if r.Number > len(it.Options) || !grokShowsOption(it.Options[r.Number-1], r.Text) {
			return false
		}
	}
	return true
}

// grokShowsOption asks for the whole label. Grok draws a description as Markdown
// and may cut it.
func grokShowsOption(o domain.QuestionOption, row string) bool {
	about, ok := strings.CutPrefix(squash(row), squash(o.Label))
	if !ok {
		return false
	}
	about, want := unmarked(about), unmarked(squash(o.Description))
	if cut, ok := strings.CutSuffix(about, "…"); ok && strings.HasPrefix(want, cut) {
		return true
	}
	return about == want
}

func unmarked(s string) string { return strings.NewReplacer("`", "", "*", "", "_", "").Replace(s) }

// grokTyping reports whether keys go to the row to type in.
func grokTyping(d domain.Dialog) bool { return d.Rows[len(d.Rows)-1].Key == "" }

// grokAskPlan answers from the first question on, as the last one submits
// whatever there is.
type grokAskPlan struct {
	question *domain.Question
	answers  []domain.Answer
	// item is the question being answered.
	item    int
	started bool
}

func (p *grokAskPlan) Shows(d domain.Dialog) bool { return grokItem(p.question, d) >= 0 }

func (p *grokAskPlan) Next(d domain.Dialog) (Step, error) {
	shown := grokItem(p.question, d)
	if shown < 0 {
		return Step{}, ErrOtherScreen
	}
	field, typing := d.Rows[len(d.Rows)-1], grokTyping(d)
	if !p.started && shown > 0 {
		if typing {
			// The arrow would move within the text.
			return Step{}, ErrBegun
		}
		before := p.question.Items[shown-1]
		return Step{Key: domain.Key{Code: domain.KeyLeft}, Done: func(d domain.Dialog) bool { return grokShows(before, d) }}, nil
	}
	p.started = true
	if shown != p.item {
		return Step{}, ErrOtherScreen
	}
	it, a := p.question.Items[p.item], p.answers[p.item]
	switch {
	case typing && a.Text != "" && field.Text == "":
		return Step{Text: a.Text, Done: func(d domain.Dialog) bool {
			return grokShows(it, d) && grokTyping(d) && squash(d.Rows[len(d.Rows)-1].Text) == squash(a.Text)
		}}, nil
	case typing && a.Text != "" && squash(field.Text) == squash(a.Text):
		return p.leave(domain.Key{Code: domain.KeyEnter}), nil
	case typing || field.Text != grokEmpty:
		return Step{}, ErrBegun
	case d.Cursor == field.Number:
		// Any key would be typed there.
		return Step{Key: domain.Key{Code: domain.KeyUp}, Done: func(d domain.Dialog) bool { return grokShows(it, d) && d.Cursor == 0 }}, nil
	case a.Text != "":
		return Step{Key: domain.Key{Code: 'z', Text: "z"}, Done: func(d domain.Dialog) bool {
			return grokShows(it, d) && grokTyping(d) && d.Rows[len(d.Rows)-1].Text == ""
		}}, nil
	}
	return p.leave(digit(a.Picks[0])), nil
}

// leave ends the current question with key.
func (p *grokAskPlan) leave(key domain.Key) Step {
	next := p.item + 1
	if next == len(p.question.Items) {
		return Step{Key: key, Final: true}
	}
	return Step{Key: key, Done: func(d domain.Dialog) bool {
		there := grokShows(p.question.Items[next], d)
		if there {
			p.item = next
		}
		return there
	}}
}
