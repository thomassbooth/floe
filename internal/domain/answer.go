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

// EmptyAnswer starts a dialog's row to type in while nothing is typed there, so
// no typed answer may start with it: the two could not be told apart.
const EmptyAnswer = "Type something"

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
		if it.Options[p-1].InWindow {
			return fmt.Errorf("option %d can only be picked in the agent's window", p)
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
	case strings.HasPrefix(s, EmptyAnswer):
		return fmt.Errorf("a typed answer cannot start with %q, as the empty field does", EmptyAnswer)
	}
	return nil
}

// ErrQuestionGone ends an answer to a question that is no longer asked.
var ErrQuestionGone = errors.New("the agent no longer asks that question")
