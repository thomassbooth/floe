package observe

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observed"
)

func seen(who observed.Origin, turn string, what observed.Claim) observed.Observation {
	return observed.Observation{Who: who, Turn: turn, What: what}
}

func TestWhatEachEventClaims(t *testing.T) {
	c1 := observed.Origin{Conversation: "c1"}
	k1 := observed.Origin{Conversation: "c1", Child: "k1"}
	k2 := observed.Origin{Conversation: "c1", Child: "k2", Parent: "k1"}
	runs := seen(c1, "", observed.Began{})
	for in, want := range map[string][]observed.Observation{
		`{"event":"started"}`: {runs},
		`{"event":"ended"}`:   {seen(c1, "", observed.Ended{Reason: agent.Finished})},

		`{"event":"prompted","text":"Fix\nthe login"}`:                      {runs, seen(c1, "", observed.Prompted{Text: "Fix the login"})},
		`{"event":"turn_started","turn":"t1"}`:                              {runs, seen(c1, "t1", observed.PromptTaken{})},
		`{"event":"turn_started","end_unsaid":true}`:                        {runs, seen(c1, "", observed.PromptTaken{EndUnsaid: true})},
		`{"event":"turn_ended"}`:                                            {seen(c1, "", observed.TurnEnded{How: agent.EndUnknown})},
		`{"event":"turn_ended","turn":"t1","how":"completed"}`:              {seen(c1, "t1", observed.TurnEnded{How: agent.Completed})},
		`{"event":"turn_ended","how":"failed","why":"over\nloaded\u001b["}`: {seen(c1, "", observed.TurnEnded{How: agent.Failed, Why: "over loaded ["})},
		`{"event":"turn_ended","how":"completed","said":"Two.\nLines."}`:    {seen(c1, "", observed.TurnEnded{How: agent.Completed, Said: "Two.\nLines."})},
		`{"event":"turn_ended","how":"completed","waits":true}`:             {seen(c1, "", observed.TurnEnded{How: agent.Completed, Waits: true})},
		`{"event":"turn_ended","how":"failed","failure":"passing"}`:         {seen(c1, "", observed.TurnEnded{How: agent.Failed, Kind: agent.Passing})},
		`{"event":"turn_ended","how":"failed","failure":"limited"}`:         {seen(c1, "", observed.TurnEnded{How: agent.Failed, Kind: agent.Limited})},
		`{"event":"turn_ended","how":"failed","failure":"needs_person"}`:    {seen(c1, "", observed.TurnEnded{How: agent.Failed, Kind: agent.NeedsPerson})},
		`{"event":"turn_ended","how":"failed","failure":"limited","resets":"2026-01-31T09:30:00Z"}`: {seen(c1, "", observed.TurnEnded{
			How: agent.Failed, Kind: agent.Limited, Resets: time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)})},
		`{"event":"turn_ended","how":"interrupted"}`: {seen(c1, "", observed.TurnEnded{How: agent.Interrupted})},

		`{"event":"tool_started","call":"x1","tool":"bash"}`: {runs, seen(c1, "", observed.ToolBegan{Call: "x1", Tool: "bash"})},
		`{"event":"tool_started","tool":"bash"}`:             {runs, seen(c1, "", observed.ToolBegan{Call: "bash", Tool: "bash"})},
		`{"event":"tool_ended","call":"x1","tool":"bash"}`:   {seen(c1, "", observed.ToolEnded{Call: "x1"})},
		`{"event":"tool_ended","tool":"bash"}`:               {seen(c1, "", observed.ToolEnded{Call: "bash"})},

		`{"event":"asked"}`: {runs, seen(c1, "", observed.Asked{Kind: agent.KindUnknown})},
		`{"event":"asked","request":"r1","kind":"permission","text":"Run make?","call":"x1"}`: {runs,
			seen(c1, "", observed.Asked{Request: "r1", Kind: agent.Permission, Text: "Run make?", Call: "x1"})},
		`{"event":"asked","kind":"input","child":"k1"}`:            {runs, seen(k1, "", observed.Asked{Kind: agent.Input})},
		`{"event":"settled"}`:                                      {seen(c1, "", observed.Settled{})},
		`{"event":"settled","call":"x1"}`:                          {seen(c1, "", observed.Settled{Call: "x1"})},
		`{"event":"settled","request":"r1","call":"x1"}`:           {seen(c1, "", observed.Settled{Request: "r1"})},
		`{"event":"settled","request":"r1","how":"withdrawn"}`:     {seen(c1, "", observed.Settled{Request: "r1", Withdrawn: true})},
		`{"event":"child_announced","call":"x1","about":"Map it"}`: {runs, seen(c1, "", observed.ChildAnnounced{Details: observed.Details{Call: "x1", About: "Map it"}})},
		`{"event":"child_announced","parent":"k1","kind":"plan"}`:  {runs, seen(k1, "", observed.ChildAnnounced{Details: observed.Details{Kind: "plan"}})},

		`{"event":"child_started","child":"k1","kind":"plan","call":"x1"}`: {runs, seen(k1, "", observed.Began{Kind: "plan", Call: "x1"})},
		`{"event":"child_started","child":"k2","parent":"k1","about":"Map it","background":true}`: {runs,
			seen(k1, "", observed.ChildDescribed{Child: "k2", Details: observed.Details{About: "Map it", Background: true}}),
			seen(k2, "", observed.Began{})},
		`{"event":"child_described","child":"k1","parent":"c1","about":"Map it"}`: {
			seen(c1, "", observed.ChildDescribed{Child: "k1", Details: observed.Details{About: "Map it"}})},
		`{"event":"child_ended","child":"k1"}`: {seen(k1, "", observed.Ended{Reason: agent.ExitUnknown})},
		`{"event":"child_ended","child":"k1","how":"completed"}`: {
			seen(k1, "", observed.TurnEnded{How: agent.Completed}), seen(k1, "", observed.Ended{Reason: agent.Finished})},
		`{"event":"child_ended","child":"k1","how":"failed","why":"lost"}`: {
			seen(k1, "", observed.TurnEnded{How: agent.Failed, Why: "lost"}), seen(k1, "", observed.Ended{Reason: agent.Finished})},
		`{"event":"child_ended","child":"k1","how":"interrupted"}`: {
			seen(k1, "", observed.TurnEnded{How: agent.Interrupted}), seen(k1, "", observed.Ended{Reason: agent.Stopped})},
		`{"event":"children_left","running":["k1"]}`: {seen(c1, "", observed.ChildrenLeft{Running: []string{"k1"}})},
		`{"event":"children_left","running":[]}`:     {seen(c1, "", observed.ChildrenLeft{Running: []string{}})},

		`{"event":"state","state":"idle"}`:    {runs, seen(c1, "", observed.NowIs{Status: agent.StatusIdle})},
		`{"event":"state","state":"working"}`: {runs, seen(c1, "", observed.NowIs{Status: agent.StatusWorking})},
		`{"event":"state","state":"blocked"}`: {runs, seen(c1, "", observed.NowIs{Status: agent.StatusNeedsSomeone})},
		`{"event":"state","state":"blocked","kind":"input","text":"Which?"}`: {runs,
			seen(c1, "", observed.NowIs{Status: agent.StatusNeedsInput, Text: "Which?"})},
		`{"event":"started","conversation":"c2","of a later floe":[1]}`: {seen(observed.Origin{Conversation: "c2"}, "", observed.Began{})},
	} {
		got, err := Read([]byte(in), "c1")
		if err != nil || !reflect.DeepEqual(got.Observations, want) {
			t.Errorf("%s:\n got %+v, %v\nwant %+v", in, got.Observations, err, want)
		}
	}
}

func TestWhatALineSaysBesides(t *testing.T) {
	got, err := Read([]byte(`{"event":"started","at":"2026-01-31T09:30:00.123+02:00","pane":3,"dir":"/src"}`), "")
	if err != nil || !got.At.Equal(time.Date(2026, 1, 31, 7, 30, 0, 123e6, time.UTC)) || got.Pane != 3 || got.Dir != "/src" {
		t.Errorf("got %+v, %v", got, err)
	}
	long, err := Read([]byte(`{"event":"asked","text":"`+strings.Repeat("é", maxText+1)+`"}`), "")
	if err != nil {
		t.Fatal(err)
	}
	if text := []rune(long.Observations[1].What.(observed.Asked).Text); len(text) != maxText || text[maxText-1] != '…' {
		t.Errorf("a long text was cut to %d", len(text))
	}
}

func TestAnAnswerableRequestSaysAllThatIsAsked(t *testing.T) {
	const asked = `{"event":"asked","conversation":"c1","request":"r1","kind":"permission",`
	const items = `"items":[{"header":"Shell","text":"make\n  all","options":[{"label":"Yes","description":"Once"},{"label":"No"}]},{"text":"Why?","multi":true,"free_text":true}]}`
	got, err := Read([]byte(asked+`"answerable":true,`+items), "")
	want := &domain.Question{Kind: domain.QuestionPermission, Items: []domain.QuestionItem{
		{Header: "Shell", Text: "make\n  all", Options: []domain.QuestionOption{{Label: "Yes", Description: "Once"}, {Label: "No"}}},
		{Text: "Why?", Multi: true, FreeText: true},
	}}
	if err != nil || !reflect.DeepEqual(got.Question, want) {
		t.Errorf("got %+v, %v", got.Question, err)
	}
	// Nothing of it is ever shown in part.
	long := asked + `"answerable":true,"items":[{"text":"` + strings.Repeat("x", maxAsked+1) + `","free_text":true}]}`
	for name, in := range map[string]string{"not said to be": asked + items, "too much to show": long} {
		if got, err := Read([]byte(in), ""); err != nil || got.Question != nil || len(got.Observations) != 2 {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

func TestAnswersInFloesWords(t *testing.T) {
	line := string(AnswerLine(domain.PassAnswer{ID: "a1", Conversation: "c1", Child: "k1", Request: "r1", Answers: []domain.Answer{{Picks: []int{1, 3}}, {Text: "a\nb"}}}))
	if want := `{"event":"answer","answer":"a1","conversation":"c1","child":"k1","request":"r1","answers":[{"picks":[1,3]},{"text":"a\nb"}]}` + "\n"; line != want {
		t.Errorf("got %s", line)
	}
	for in, want := range map[string]domain.AnswerPassed{
		`{"event":"answer_result","answer":"a1","how":"accepted"}`:                  {ID: "a1", How: domain.AnswerAccepted},
		`{"event":"answer_result","answer":"a1","how":"gone"}`:                      {ID: "a1", How: domain.AnswerLate},
		`{"event":"answer_result","answer":"a1","how":"refused","why":"not today"}`: {ID: "a1", How: domain.AnswerRefused, Why: "not today"},
	} {
		if got, err := Read([]byte(in), ""); err != nil || got.Passed == nil || *got.Passed != want || got.Observations != nil {
			t.Errorf("%s: got %+v, %v", in, got, err)
		}
	}
}

func TestABadLineSaysWhatIsWrong(t *testing.T) {
	long := strings.Repeat("x", maxID+1)
	for in, want := range map[string]string{
		`{`:                                 "not a JSON object on a line of its own",
		`{"event":"started"} {}`:            "not a JSON object on a line of its own",
		`[]`:                                "want a JSON object, not array",
		`{}`:                                `no "event"`,
		`{"event":"turn_begun"}`:            `unknown event "turn_begun" (want started, ended, prompted, turn_started,`,
		`{"event":"started","turn":1}`:      `"turn" must be a string, not number`,
		`{"event":"started","pane":"1"}`:    `"pane" must be a whole number, not string`,
		`{"event":"started","pane":0}`:      `"pane" must be the FLOE_PANE of a window`,
		`{"event":"started","at":"now"}`:    `"at" must be a time like`,
		`{"event":"started","dir":"src"}`:   `"dir" must be an absolute path`,
		`{"event":"started","child":"k1"}`:  "child_started",
		`{"event":"prompted","child":"k1"}`: `in "about"`,
		`{"event":"turn_started","end_unsaid":"yes"}`:            `"end_unsaid" must be true or false, not string`,
		`{"event":"child_started","child":"k1","parent":"k1"}`:   `child_started: "parent" is the "child" itself`,
		`{"event":"child_announced","parent":"k1","child":"k1"}`: `"parent" is the "child" itself`,
		`{"event":"asked","parent":"k1","child":"k1"}`:           `"parent" is the "child" itself`,
		`{"event":"ended","child":"k1"}`:                         "child_ended",
		`{"event":"turn_ended","how":"badly"}`:                   `turn_ended: unknown "how" "badly" (want completed, failed, interrupted)`,
		`{"event":"turn_ended","how":"failed","failure":"bad"}`:  `turn_ended: unknown "failure" "bad" (want limited, needs_person, passing)`,
		`{"event":"turn_ended","how":"failed","resets":"soon"}`:  `turn_ended: "resets" must be a time like`,
		`{"event":"tool_started"}`:                               `tool_started: needs a "call"`,
		`{"event":"tool_ended"}`:                                 `tool_ended: needs a "call"`,
		`{"event":"asked","kind":"money"}`:                       `(want input, permission)`,
		`{"event":"settled","how":"lost"}`:                       `(want answered, withdrawn)`,
		`{"event":"child_announced","child":"k1"}`:               "child_started",
		`{"event":"child_started"}`:                              `needs a "child"`,
		`{"event":"child_described"}`:                            `needs a "child"`,
		`{"event":"child_ended"}`:                                `needs a "child"`,
		`{"event":"children_left"}`:                              `needs "running"`,
		`{"event":"children_left","running":["` + long + `"]}`:   `"running" is longer than 256 bytes`,
		`{"event":"started","conversation":"` + long + `"}`:      `"conversation" is longer than 256 bytes`,
		`{"event":"state"}`:                                      `needs a "state"`,
		`{"event":"asked","kind":"input","answerable":true,"items":[{"text":"Which?","free_text":true}]}`:             `needs a "request"`,
		`{"event":"asked","request":"r","answerable":true,"items":[{"text":"Which?","free_text":true}]}`:              `needs a "kind"`,
		`{"event":"asked","request":"r","kind":"input","answerable":true}`:                                            `needs "items"`,
		`{"event":"asked","request":"r","kind":"input","answerable":true,"items":[{"free_text":true}]}`:               `item 1 has no "text"`,
		`{"event":"asked","request":"r","kind":"input","answerable":true,"items":[{"text":"Which?"}]}`:                `neither "options" nor "free_text"`,
		`{"event":"asked","request":"r","kind":"input","answerable":true,"items":[{"text":"Which?","options":[{}]}]}`: `option 1 of item 1 has no "label"`,
		`{"event":"asked","request":"r","kind":"input","answerable":true,"items":["Which?"]}`:                         `must be an object, not string`,
		`{"event":"answer_result","how":"accepted"}`:                                                                  `needs an "answer"`,
		`{"event":"answer_result","answer":"a"}`:                                                                      `(want accepted, gone, refused)`,
		`{"event":"answer_result","answer":"a","how":"perhaps"}`:                                                      `(want accepted, gone, refused)`,
		`{"event":"state","state":"none"}`:                                                                            `(want blocked, idle, working)`,
	} {
		if got, err := Read([]byte(in), ""); err == nil || !strings.Contains(err.Error(), want) || got.Observations != nil {
			t.Errorf("%.60s: got %+v, %v; want %q", in, got, err, want)
		}
	}
}

// follow has a lifecycle take in what lines say of an agent that nothing but
// its conversation and its window tell.
func follow(t *testing.T, lines ...string) *lifecycle.Lifecycle {
	t.Helper()
	life := lifecycle.New()
	at := time.Now()
	for _, l := range lines {
		ev, err := Read([]byte(l), "c1")
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		at = at.Add(time.Second)
		for _, o := range ev.Observations {
			o.At, o.Who.Harness, o.Who.Window = at, "robot", "1"
			if _, err := life.Observe(o); err != nil {
				t.Errorf("%s: %T: %v", l, o.What, err)
			}
		}
	}
	return life
}

// A plugin can be loaded in the middle of a conversation, after its start.
func TestWhateverBeginsShowsThatTheAgentRuns(t *testing.T) {
	for in, want := range map[string]agent.Status{
		`{"event":"turn_started"}`:                       agent.StatusWorking,
		`{"event":"tool_started","turn":"t","call":"x"}`: agent.StatusWorking,
		`{"event":"asked","kind":"input"}`:               agent.StatusNeedsInput,
		`{"event":"state","state":"working"}`:            agent.StatusWorking,
	} {
		life := follow(t, in)
		if lead := life.In("1"); len(lead) != 1 || life.Status(lead[0]) != want {
			t.Errorf("after %s: %v is %v", in, lead, life.Agents())
		}
	}
	if life := follow(t, `{"event":"child_started","child":"k1"}`); len(life.AllIn("1")) != 2 {
		t.Errorf("a child without its agent: %v", life.Agents())
	}
}

func TestAnAgentCanSayThatItsTurnsMayEndUnheard(t *testing.T) {
	for in, want := range map[string]bool{`{"event":"turn_started","end_unsaid":true}`: true, `{"event":"turn_started"}`: false} {
		life := follow(t, in)
		if got := life.Reports(life.In("1")[0]).EndsUnsaid; got != want {
			t.Errorf("after %s it is %v", in, got)
		}
	}
}

func TestChildrenAreThoseOfTheirParents(t *testing.T) {
	life := follow(t,
		`{"event":"turn_started"}`,
		`{"event":"child_started","child":"k1","about":"Survey"}`,
		`{"event":"child_started","child":"k2","parent":"k1","kind":"plan","about":"Map it","background":true}`,
		`{"event":"child_announced","call":"x3","about":"Test it"}`,
		`{"event":"child_started","child":"k3","call":"x3"}`,
	)
	lead := life.In("1")[0]
	under := func(id agent.ID) (out []string) {
		for _, k := range life.Children(id) {
			out = append(out, life.ChildID(k)+" "+life.Details(k).About)
		}
		return out
	}
	kids := life.Children(lead)
	if got := under(lead); !slices.Equal(got, []string{"k1 Survey", "k2 Map it", "k3 Test it"}) {
		t.Fatalf("the agent's: %q", got)
	}
	if got := under(kids[0]); !slices.Equal(got, []string{"k2 Map it"}) {
		t.Errorf("k1's: %q", got)
	}
}

func TestTheDocumentationIsRight(t *testing.T) {
	doc, err := os.ReadFile("../../docs/observe.md")
	if err != nil {
		t.Fatal(err)
	}
	var examples []string
	answer := string(AnswerLine(domain.PassAnswer{ID: "a1", Conversation: "c1", Request: "r1", Answers: []domain.Answer{{Picks: []int{2}}}}))
	if !strings.Contains(string(doc), "\n"+answer) {
		t.Errorf("it does not have the answer %s", answer)
	}
	for l := range strings.Lines(string(doc)) {
		if l == answer {
			continue // floe writes it
		}
		if strings.HasPrefix(l, `{"event"`) {
			examples = append(examples, l)
		}
	}
	if len(examples) < 10 {
		t.Fatalf("found %d examples", len(examples))
	}
	follow(t, examples...)
	for _, name := range Names() {
		if !strings.Contains(string(doc), "| `"+name+"` |") {
			t.Errorf("%s is not in the table of events", name)
		}
	}
}
