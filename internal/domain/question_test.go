package domain

import (
	"strings"
	"testing"
)

// No agent's words are the domain's: what an empty row shows comes with the question.
func TestATypedAnswerCannotStartAsTheEmptyRowDoes(t *testing.T) {
	q := &Question{Items: []QuestionItem{{Text: "Which color?", FreeText: true, EmptyText: "Say which"}}}
	for text, ok := range map[string]bool{"mauve": true, "say which": true, "I Say which": true, "Say which": false, "Say which one": false} {
		if err := q.Check([]Answer{{Text: text}}); (err == nil) != ok {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestCheckAnswers(t *testing.T) {
	q := &Question{Items: []QuestionItem{
		{Text: "Which color?", FreeText: true, Options: []QuestionOption{{Label: "Red"}, {Label: "Blue"}}},
		{Text: "Several?", Multi: true, Options: []QuestionOption{{Label: "a"}, {Label: "b"}, {Label: "c", InWindow: true}}},
	}}
	pick := func(n ...int) Answer { return Answer{Picks: n} }
	for _, tc := range []struct {
		answers []Answer
		ok      bool
	}{
		{[]Answer{pick(1), pick(2, 1)}, true},
		{[]Answer{{Text: "mauve"}, pick(1)}, true},
		{[]Answer{pick(1), pick(3)}, false},
		{[]Answer{pick(1)}, false},
		{[]Answer{pick(1, 2), pick(1)}, false},
		{[]Answer{pick(3), pick(1)}, false},
		{[]Answer{pick(1), pick(1, 1)}, false},
		{[]Answer{pick(1), {}}, false},
		{[]Answer{pick(1), {Text: "typed"}}, false},
		{[]Answer{{Text: "a\nb"}, pick(1)}, false},
		{[]Answer{{Text: "Type something else"}, pick(1)}, true},
		{[]Answer{{Text: strings.Repeat("a", maxAnswerText+1)}, pick(1)}, false},
	} {
		if err := q.Check(tc.answers); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.answers, err)
		}
	}
}
