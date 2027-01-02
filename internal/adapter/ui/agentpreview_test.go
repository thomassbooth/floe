package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func choice(id, text string, options ...string) domain.Agent {
	item := domain.QuestionItem{Text: text}
	for _, o := range options {
		item.Options = append(item.Options, domain.QuestionOption{Label: o})
	}
	return domain.Agent{
		Kind: "claude", State: domain.AgentBlocked, Message: heard.Outside(text),
		Question: heard.Outside(&domain.Question{ID: id, Kind: domain.QuestionChoice, Items: []domain.QuestionItem{item}}),
	}
}

// asking opens the list with the agents of work:1, work:2 and so on, and has a
// clock that the test moves.
func asking(t *testing.T, w, h int, agents ...domain.Agent) (*client, *time.Time) {
	t.Helper()
	c := newClient(t)
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	for i, a := range agents {
		c.m.agents = append(c.m.agents, agentIn(1, "work", domain.WindowID(i+1), domain.PaneID(i+1), a))
	}
	c.m.openOverlay(newAgentList(&c.m))
	return c, &now
}

func (c *client) text() string {
	c.t.Helper()
	canvas := c.screen()
	var out []string
	for y := range c.m.height {
		out = append(out, strings.TrimRight(row(canvas, y), " "))
	}
	return strings.Join(out, "\n")
}

func (c *client) answers() []domain.AnswerAgent { return sent[domain.AnswerAgent](c.backend) }

func (c *client) typed(s string) {
	c.t.Helper()
	for _, r := range s {
		c.key(tea.Key{Code: r, Text: string(r)})
	}
}

func TestAnOptionForTheWindowAloneIsShownButNotPicked(t *testing.T) {
	t.Parallel()
	agent := choice("q", "Run it?", "Yes", "Yes, always", "No")
	agent.Question.ForUser().Items[0].Options[1].InWindow = true
	c, now := asking(t, 120, 30, agent)
	if text := c.text(); !strings.Contains(text, "2  Yes, always (only in its window)") || !strings.Contains(text, "3  No") {
		t.Fatalf("the list:\n%s", text)
	}
	*now = now.Add(answerPause)
	c.typed("2")
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("answered %+v", got)
	}
	c.typed("3")
	if got := c.answers(); len(got) != 1 || got[0].Answers[0].Picks[0] != 3 {
		t.Fatalf("answered %+v, want the third", got)
	}
}

func TestACommandIsShownWithWhereItRuns(t *testing.T) {
	t.Parallel()
	agent := choice("q", "$ rm -rf build", "Yes", "No")
	agent.Question.ForUser().Items[0].Dir = "/srv/live"
	c, _ := asking(t, 120, 30, agent)
	if text := c.text(); !strings.Contains(text, "Runs in /srv/live") {
		t.Fatalf("the list:\n%s", text)
	}
}

func TestAQuestionIsAnsweredFromTheListOnceItWasRead(t *testing.T) {
	t.Parallel()
	c, now := asking(t, 120, 30, choice("q", "Which first?", "The test", "The docs"))
	c.typed("2")
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("answered %+v before the question was on the screen", got)
	}
	text := c.text()
	for _, want := range []string{"Waiting for you", "Which first?", "1  The test", "2  The docs", "1-2 answer from here"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	// A key right after it came was meant for whatever was there before.
	c.typed("2")
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("answered %+v at once", got)
	}
	*now = now.Add(answerPause)
	c.typed("3") // there is no third
	c.typed("22")
	got := c.answers()
	if len(got) != 1 || got[0].Pane != 1 || got[0].Question != "q" || fmt.Sprint(got[0].Answers) != fmt.Sprint([]domain.Answer{{Picks: []int{2}}}) {
		t.Fatalf("sent %+v, want the second answer once", got)
	}
}

func TestANewQuestionIsNotAnsweredByAKeyMeantForTheLast(t *testing.T) {
	t.Parallel()
	c, now := asking(t, 120, 30, choice("a", "Run the tests?", "Yes", "No"))
	c.text()
	*now = now.Add(time.Second)
	c.m.agents[0].Agent = choice("b", "Delete the branch?", "Yes", "No")
	c.typed("1")
	c.text()
	c.typed("1")
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("sent %+v", got)
	}
	*now = now.Add(time.Second)
	c.typed("1")
	if got := c.answers(); len(got) != 1 || got[0].Question != "b" {
		t.Fatalf("sent %+v", got)
	}
}

func TestALongQuestionHasToBeReadToItsEnd(t *testing.T) {
	t.Parallel()
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("line %d.", i+1))
	}
	c, now := asking(t, 120, 30, choice("q", strings.Join(lines, "\n"), "Yes", "No"))
	for range 20 {
		text := c.text()
		// The answers are always there, so nobody has to look for them.
		if !strings.Contains(text, "1  Yes") || !strings.Contains(text, "2  No") {
			t.Fatalf("no answers:\n%s", text)
		}
		*now = now.Add(time.Second)
		if strings.Contains(text, "line 60.") {
			break
		}
		if !strings.Contains(text, "more lines") || !strings.Contains(text, "space read the rest to answer") {
			t.Fatalf("it does not say that there is more:\n%s", text)
		}
		c.typed("1")
		if got := c.answers(); len(got) != 0 {
			t.Fatalf("sent %+v with more to read:\n%s", got, text)
		}
		c.typed(" ")
	}
	c.typed("1")
	if got := c.answers(); len(got) != 1 {
		t.Fatalf("sent %+v after the end:\n%s", got, c.text())
	}
}

func TestOnlyWhatTheListShowsInFullIsAnsweredThere(t *testing.T) {
	t.Parallel()
	several := choice("q", "First?", "Yes")
	several.Question.ForUser().Items = append(several.Question.ForUser().Items, domain.QuestionItem{Text: "Second?", Options: []domain.QuestionOption{{Label: "Yes"}}})
	multi := choice("q", "Which?", "One", "Two")
	multi.Question.ForUser().Items[0].Multi = true
	for name, tc := range map[string]struct {
		w, h  int
		agent domain.Agent
	}{
		"several questions":     {120, 30, several},
		"several answers":       {120, 30, multi},
		"no room for a preview": {80, 30, choice("q", "Which?", "One", "Two")},
		"a low screen":          {120, 12, choice("q", "Which?", "One", "Two")},
	} {
		c, now := asking(t, tc.w, tc.h, tc.agent)
		text := c.text()
		*now = now.Add(time.Second)
		c.typed("1")
		if got := c.answers(); len(got) != 0 || strings.Contains(text, "answer from here") {
			t.Errorf("%s: sent %+v:\n%s", name, got, text)
		}
	}
}

func TestAnAnswerThatFailsCanBeTriedAgain(t *testing.T) {
	t.Parallel()
	c, now := asking(t, 120, 30, choice("q", "Which first?", "The test"))
	c.text()
	*now = now.Add(time.Second)
	c.typed("1")
	o := c.m.overlay.(*agentList)
	c.send(answeredMsg{by: &o.reading, of: o.of, result: domain.Result{Err: errors.New("the question is gone")}})
	if !strings.Contains(c.m.notice, "the question is gone") {
		t.Errorf("notice %q", c.m.notice)
	}
	c.typed("1")
	if got := c.answers(); len(got) != 2 {
		t.Errorf("sent %+v", got)
	}
}

func TestTheListGoesByWhatIsSelected(t *testing.T) {
	t.Parallel()
	c, now := asking(t, 120, 30, choice("a", "Which first?", "The test"), choice("a", "Which last?", "The docs"))
	c.text()
	*now = now.Add(time.Second)
	c.typed("j1") // the other has the same id, but was not on the screen
	if got := c.answers(); len(got) != 0 {
		t.Fatalf("sent %+v", got)
	}
	text, _, _ := strings.Cut(c.text(), " need you ") // the status bar has the first
	if !strings.Contains(text, "Which last?") || strings.Contains(text, "Which first?") {
		t.Fatalf("the preview is of another:\n%s", text)
	}
	*now = now.Add(time.Second)
	c.typed("1")
	if got := c.answers(); len(got) != 1 || got[0].Pane != 2 {
		t.Fatalf("sent %+v", got)
	}
}

func TestAPreviewHidesNothingThatIsThere(t *testing.T) {
	t.Parallel()
	c, _ := asking(t, 120, 30, choice("q", "rm\u202e -rf\x1b[8m /", "Yes"))
	if text := c.text(); !strings.Contains(text, "rm\uFFFD -rf\uFFFD[8m /") {
		t.Errorf("shown as:\n%s", text)
	}
}

func TestAPermissionShowsWhatItIsFor(t *testing.T) {
	t.Parallel()
	a := choice("q", "rm -rf build\nRemove the build\nDo you want to proceed?", "Yes", "No")
	a.Message = heard.Outside("Claude needs your permission to use Bash")
	a.Question.ForUser().Kind, a.Question.ForUser().Items[0].Header = domain.QuestionPermission, "Bash command"
	c, now := asking(t, 120, 30, a)
	text := c.text()
	for _, want := range []string{"Bash command", "rm -rf build", "Do you want to proceed?", "2  No"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	*now = now.Add(time.Second)
	c.typed("2")
	if got := c.answers(); len(got) != 1 || got[0].Answers[0].Picks[0] != 2 {
		t.Errorf("sent %+v", got)
	}
}

func TestTheListSaysWhatAnAgentThatAsksNothingIsDoing(t *testing.T) {
	t.Parallel()
	const about = "Moving the parser to its own package"
	busy := domain.Agent{Kind: "claude", State: domain.AgentWorking, About: heard.Outside(about), Subagents: []domain.Subagent{{Description: heard.Outside("find the callers"), State: domain.AgentWorking}}}
	for _, w := range []int{120, 70} { // with room for a preview, and without
		c, _ := asking(t, w, 30, busy)
		if text := c.text(); !strings.Contains(text, about) {
			t.Errorf("%d columns:\n%s", w, text)
		}
	}
	c, _ := asking(t, 120, 30, busy)
	if text := c.text(); !strings.Contains(text, "• find the callers") {
		t.Errorf("without its subagent:\n%s", text)
	}
	// What it was asked stands in for a sentence of its own.
	busy.Prompt = heard.Outside("tidy up the parser")
	c, _ = asking(t, 120, 30, busy)
	if text := c.text(); !strings.Contains(text, about) || strings.Contains(text, busy.Prompt.ForUser()) {
		t.Errorf("with both:\n%s", text)
	}
	busy.About = heard.Outside("")
	c, _ = asking(t, 120, 30, busy)
	if text := c.text(); !strings.Contains(text, "› "+busy.Prompt.ForUser()) {
		t.Errorf("with only a prompt:\n%s", text)
	}
	c, _ = asking(t, 120, 30, domain.Agent{Kind: "claude"})
	if text := c.text(); !strings.Contains(text, "It has not said what it is working on.") {
		t.Errorf("one that said nothing:\n%s", text)
	}
	asks := choice("q", "Which first?", "The test")
	asks.About = heard.Outside(about)
	c, _ = asking(t, 120, 30, asks)
	if text := c.text(); strings.Contains(text, about) {
		t.Errorf("it hides what it asks:\n%s", text)
	}
}
