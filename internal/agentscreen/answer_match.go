package agentscreen

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode"

	"github.com/thomassbooth/floe/internal/domain"
)

// permission returns what d asks if it asks to allow c, with every row of d as
// an option.
func permission(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if d.Action != c.Action || len(d.Rows) == 0 || len(d.Rows) > 9 || !matches(c, d) {
		return nil, false
	}
	item := domain.QuestionItem{Header: d.Title, Text: d.Text}
	id := []string{c.ID, squash(d.Text)}
	for i, r := range d.Rows {
		if r.Number != i+1 {
			return nil, false
		}
		item.Options = append(item.Options, domain.QuestionOption{Label: r.Text})
		id = append(id, squash(r.Text))
	}
	return &domain.Question{ID: questionID(id...), Kind: domain.QuestionPermission, Items: []domain.QuestionItem{item}}, true
}

// permissionPlan answers where a digit picks an option and submits it.
type permissionPlan struct {
	question *domain.Question
	pick     int
}

func (p permissionPlan) Shows(d domain.Dialog) bool { return shownIn(p.question, d) }

func (p permissionPlan) Next(d domain.Dialog) (Step, error) {
	if !p.Shows(d) {
		return Step{}, ErrOtherScreen
	}
	return Step{Key: digit(p.pick), Final: true}, nil
}

func matches(c domain.ToolCall, d domain.Dialog) bool {
	path, shown := squash(c.Path), squash(d.Path)
	if path != shown && (shown == "" || !strings.HasSuffix(path, "/"+shown)) {
		return false
	}
	before, after := squash(c.Old), squash(c.New)
	if c.Action == domain.CallEdit {
		// The dialog may show the lines around the change too.
		return before+after != "" && strings.Contains(squash(d.Old), before) && strings.Contains(squash(d.New), after)
	}
	return after != "" && squash(d.New) == after
}

// distinct reports whether the screen can tell the questions apart, even
// with the start of one scrolled off.
func distinct(items []domain.QuestionItem) bool {
	texts := make([]string, len(items))
	for i, it := range items {
		texts[i] = squash(it.Text)
	}
	for i, it := range items {
		text := texts[i]
		if text == "" || len(it.Options) == 0 || len(it.Options) > 8 {
			return false
		}
		for j, other := range texts {
			if i != j && strings.HasSuffix(other, text) {
				return false
			}
		}
	}
	return len(items) > 0
}

// typedOver returns items whose row to type in starts with empty while nothing
// is typed there, so that no answer may. The call keeps its own.
func typedOver(empty string, items []domain.QuestionItem) []domain.QuestionItem {
	items = slices.Clone(items)
	for i := range items {
		if items[i].FreeText {
			items[i].EmptyText = empty
		}
	}
	return items
}

func questionID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func shownIn(q *domain.Question, d domain.Dialog) bool {
	switch {
	case q.Kind == domain.QuestionPermission:
		it := q.Items[0]
		return d.Action != domain.CallAsk && squash(d.Text) == squash(unnoted(it.Text)) &&
			slices.EqualFunc(d.Rows, it.Options, func(r domain.DialogRow, o domain.QuestionOption) bool {
				return squash(r.Text) == squash(o.Label)
			})
	case d.Review:
		return len(q.Items) > 1 && d.Action == domain.CallAsk && reviewShows(q, d)
	}
	return slices.ContainsFunc(q.Items, func(it domain.QuestionItem) bool { return itemShownIn(it, d) })
}

// notInWindow starts the paragraph that floe adds to the text of a permission
// for a call with a Note, above the question that the text ends with.
const notInWindow = "Not in the window: "

func noted(text, note string) string {
	at := strings.LastIndex(text, "\n\n")
	if note == "" || at < 0 {
		return text
	}
	return text[:at] + "\n\n" + notInWindow + note + text[at:]
}

// unnoted undoes noted.
func unnoted(text string) string {
	end := strings.LastIndex(text, "\n\n")
	if end < 0 {
		return text
	}
	at := strings.LastIndex(text[:end], "\n\n")
	if at < 0 || !strings.HasPrefix(text[at+2:], notInWindow) {
		return text
	}
	return text[:at] + text[end:]
}

// itemShownIn allows for rows that do not fit, as long as the dialog accounts
// for them, and for the row to type in, whatever it holds.
func itemShownIn(it domain.QuestionItem, d domain.Dialog) bool {
	text, want := squash(d.Text), squash(it.Text)
	if d.Action != domain.CallAsk || d.Review || d.Multi != it.Multi || text != want && !(d.Clipped && strings.HasSuffix(want, text)) ||
		len(d.Rows) == 0 || len(d.Rows)+d.Hidden != rowCount(it) {
		return false
	}
	for i, r := range d.Rows {
		if r.Number != d.Rows[0].Number+i || r.Number > rowCount(it) {
			return false
		}
		if r.Number > len(it.Options) {
			continue
		}
		if o := it.Options[r.Number-1]; squash(r.Text) != squash(o.Label+o.Description) {
			return false
		}
	}
	return true
}

func rowCount(it domain.QuestionItem) int {
	if it.FreeText {
		return len(it.Options) + 1
	}
	return len(it.Options)
}

// reviewShows reports whether d sums up this question, whatever the answers.
func reviewShows(q *domain.Question, d domain.Dialog) bool {
	text := squash(d.Text)
	if d.Clipped {
		// The headers that scrolled off cannot be checked.
		last := q.Items[len(q.Items)-1]
		return strings.Contains(text, squash(last.Header)+":")
	}
	for _, it := range q.Items {
		_, after, ok := strings.Cut(text, squash(it.Header)+":")
		if !ok {
			return false
		}
		text = after
	}
	return true
}

// reviewed reports whether d sums up exactly these answers.
func reviewed(q *domain.Question, d domain.Dialog, answers []domain.Answer) bool {
	var want strings.Builder
	for i, it := range q.Items {
		want.WriteString(it.Header + ":" + answerText(answers[i], it))
	}
	text := squash(d.Text)
	if d.Clipped {
		return text != "" && strings.HasSuffix(squash(want.String()), text)
	}
	return text == squash(want.String())
}

func rowOf(d domain.Dialog, number int) (domain.DialogRow, bool) {
	i := slices.IndexFunc(d.Rows, func(r domain.DialogRow) bool { return r.Number == number })
	if i < 0 {
		return domain.DialogRow{}, false
	}
	return d.Rows[i], true
}

// squash drops all white space, since a dialog wraps text wherever it has to.
func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
