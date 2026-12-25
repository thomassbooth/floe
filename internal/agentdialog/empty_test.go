package agentdialog

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Only an agent whose row to type in shows words of its own while it is empty
// has an answer that could pass for them, and only for those words.
func TestOnlyWhatAnEmptyRowShowsCannotBeTyped(t *testing.T) {
	typed := func(s string) []domain.Answer { return []domain.Answer{{Text: s}} }
	grokShown := domain.Dialog{Action: domain.CallAsk, Text: "Which color?", Rows: []domain.DialogRow{
		{Number: 1, Text: "Red warm"}, {Number: 2, Text: "Blue"}, {Number: 3, Key: "z", Text: "Type your answer here"},
	}}
	for name, tc := range map[string]struct {
		driver Driver
		shown  domain.Dialog
		empty  string
	}{
		"claude": {claude{}, colorsShown(), "Type something"},
		"qwen":   {qwen{}, newQwenWindow(colors().Items...).dialog(), "Type something"},
		"grok":   {grok{}, grokShown, "Type your answer here"},
		"kimi":   {kimi{}, newFakeKimi(colors().Items).dialog(), ""},
	} {
		c := colors()
		q, ok := tc.driver.Question(c, tc.shown)
		if !ok {
			t.Fatalf("%s: does not fit %+v", name, tc.shown)
		}
		for _, s := range []string{"mauve", "Type something else", "Type your answer here, please"} {
			refused := tc.empty != "" && strings.HasPrefix(s, tc.empty)
			if err := q.Check(typed(s)); (err != nil) != refused {
				t.Errorf("%s: %q: %v", name, s, err)
			}
		}
		if c.Items[0].EmptyText != "" {
			t.Errorf("%s: the call's own items were changed", name)
		}
	}
}
