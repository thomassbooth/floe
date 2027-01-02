package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func TestParseAnswer(t *testing.T) {
	for arg, want := range map[string]domain.Answer{
		"2":                {Picks: []int{2}},
		"1,3":              {Picks: []int{1, 3}},
		"text:--help":      {Text: "--help"},
		"text: - a, b  c ": {Text: "- a, b  c"},
		"text:text:1":      {Text: "text:1"},
	} {
		if got, err := parseAnswer(arg); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, %v; want %+v", arg, got, err, want)
		}
	}
	for _, arg := range []string{"", "0", "-1", "+1", "1,", "1, 2", "yes", "text:", "text:\n", "text:a\n", "text:a\rb", "text:\x1b[A", "text:a\x7f"} {
		if got, err := parseAnswer(arg); err == nil {
			t.Errorf("%q: %+v, want an error", arg, got)
		}
	}
}

func TestAQuestionChangeIsAnEventOnlyInJSON(t *testing.T) {
	ask := func(id string) []domain.WindowInfo {
		a := domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: heard.Outside("Allow?")}
		if id != "" {
			a.Question = heard.Outside(&domain.Question{ID: id})
		}
		return []domain.WindowInfo{{Pane: 1, Agent: a}}
	}
	for _, details := range []bool{true, false} {
		tr := agentTracker{details: details}
		tr.update(ask(""))
		want := 0
		if details {
			want = 1
		}
		for _, id := range []string{"a", "b", ""} {
			if got := tr.update(ask(id)); len(got) != want {
				t.Errorf("details %v, question %q: %d changes, want %d", details, id, len(got), want)
			}
			if got := tr.update(ask(id)); len(got) != 0 {
				t.Errorf("details %v, question %q again: %+v", details, id, got)
			}
		}
	}
}

func TestQuestionJSON(t *testing.T) {
	w := domain.WindowInfo{Agent: domain.Agent{State: domain.AgentBlocked}}
	if out, _ := json.Marshal(toJSON(w)); strings.Contains(string(out), "question") {
		t.Errorf("no question should be left out: %s", out)
	}
	w.Agent.Question = heard.Outside(&domain.Question{ID: "q", Kind: domain.QuestionPermission, Items: []domain.QuestionItem{{Text: "Run?", Options: []domain.QuestionOption{{Label: "Yes"}}}}})
	out, err := json.Marshal(toJSON(w))
	if want := `"question":{"id":"q","kind":"permission","items":[{"text":"Run?","multi":false,"free_text":false,"options":[{"label":"Yes"}]}]}`; err != nil || !strings.Contains(string(out), want) {
		t.Errorf("%s, want %s", out, want)
	}
}
