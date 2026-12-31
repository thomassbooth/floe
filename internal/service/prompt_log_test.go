package service

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

func TestAPromptIsKnownByItsText(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("all of it ", 200)
	for name, tc := range map[string]struct {
		asked, typed string
		drafted      bool
		want         bool
	}{
		"as typed":                        {"which port?", "which port?", false, true},
		"on one line":                     {"In a.go: which port?", "In a.go:\n\n\twhich port?\n", false, true},
		"cut":                             {long[:1000], long, false, true},
		"cut and marked":                  {long[:998] + "…", long, false, true},
		"another":                         {"which user?", "which port?", false, false},
		"part of what the user asked":     {"so which port?", "which port?", false, false},
		"after a draft":                   {"so which port?", "which port?", true, true},
		"on a line among others":          {"hi\nwhich port?\nbye", "which port?", false, true},
		"of several lines, among others":  {"hi\nin a.go\nwhich port?", "in a.go\nwhich port?", false, true},
		"of several lines, one is missed": {"hi\nin a.go\nbye", "in a.go\nwhich port?", false, false},
		"the start of a short one":        {"which", "which port?", false, false},
	} {
		at := time.Unix(1, 0)
		turn := &promptTurn{began: at}
		p := &typedPrompt{at: at, text: tc.typed, drafted: tc.drafted}
		l := &promptLog{typed: []*typedPrompt{p}, turns: []*promptTurn{turn}}
		l.match([]lifecycle.Taken{{At: at, Text: tc.asked, Number: 1}}, true)
		if got := p.turn == turn; got != tc.want {
			t.Errorf("%s: taken for its prompt: %v", name, got)
		}
	}
}

// Floe has the agent of a task go on after a failure that passes, and shows no failure
// meanwhile, so whoever waits for the prompt is not told of one either.
func TestAPromptGoesOnWithTheTurnThatFloeRetriesItIn(t *testing.T) {
	t.Parallel()
	at := func(s int64) time.Time { return time.Unix(s, 0) }
	failed := &promptTurn{id: agent.TurnID{Number: 1}, began: at(1), over: true, ended: at(2), failed: true}
	again := &promptTurn{id: agent.TurnID{Number: 2}, began: at(4), over: true, ended: at(5), completed: true, said: "On port 8080."}
	p := &typedPrompt{at: at(1), text: "which port?"}
	l := &promptLog{typed: []*typedPrompt{p, {at: at(3), text: "Go on.", byFloe: true}}, turns: []*promptTurn{failed, again}}
	l.match([]lifecycle.Taken{{At: at(1), Text: "which port?", Number: 1}, {At: at(4), Text: "Go on.", Number: 2}}, true)
	if got := l.outcome(p, at(6)); !got.over || got.later || got.last != again || got.said != "On port 8080." {
		t.Errorf("got %+v", got)
	}
}
