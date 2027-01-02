package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

func TestParseArgsTakesFlagsAnywhere(t *testing.T) {
	for _, tc := range []struct {
		args []string
		rest []string
		wait bool
		err  string
	}{
		{args: []string{"main:2", "fix it", "--wait"}, rest: []string{"main:2", "fix it"}, wait: true},
		{args: []string{"--wait", "main:2", "fix it"}, rest: []string{"main:2", "fix it"}, wait: true},
		{args: []string{"main:2", "--wait", "fix it"}, rest: []string{"main:2", "fix it"}, wait: true},
		{args: []string{"main:2", "--", "--wait"}, rest: []string{"main:2", "--wait"}},
		{args: []string{"main:2", "--", "-x", "--"}, rest: []string{"main:2", "-x", "--"}},
		{args: []string{"main:2", "-x"}, err: "flag provided but not defined: -x"},
		{args: nil, rest: nil},
	} {
		flags := newFlags("agent prompt")
		wait := flags.Bool("wait", false, "")
		rest, err := parseArgs(flags, tc.args)
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: got %v, want %q", tc.args, err, tc.err)
			}
		case err != nil:
			t.Errorf("%q: %v", tc.args, err)
		case !reflect.DeepEqual(rest, tc.rest) || *wait != tc.wait:
			t.Errorf("%q: got %q, wait %v; want %q, %v", tc.args, rest, *wait, tc.rest, tc.wait)
		}
	}
	flags := newFlags("agent list")
	if _, err := parseArgs(flags, []string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h gave %v, want flag.ErrHelp", err)
	}
}

func TestExitCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{
		{errors.New("plain"), 1},
		{&exitError{code: exitTimeout, err: errTimedOut}, 124},
		{fmt.Errorf("wrapped: %w", &exitError{code: exitBlocked, err: errors.New("b")}), 4},
		{usageErr(errors.New("bad flag")), 2},
		{describe(&exitError{code: exitTimeout, err: errTimedOut}, domain.WindowInfo{SessionName: "s", Window: 1}, "to be idle"), 124},
	} {
		if got := ExitCode(tc.err); got != tc.code {
			t.Errorf("ExitCode(%v) = %d, want %d", tc.err, got, tc.code)
		}
	}
	err := describe(&exitError{code: exitTimeout, err: errTimedOut}, domain.WindowInfo{SessionName: "s", Window: 1}, "to be idle")
	if err.Error() != "timed out waiting for s:1 to be idle" {
		t.Errorf("got %q", err)
	}
}

func claudeIn(st domain.AgentState) domain.Agent {
	return domain.Agent{Kind: "claude", State: st}
}

func failedAgent() domain.Agent {
	return domain.Agent{Kind: "claude", State: domain.AgentIdle, Failed: true, Message: heard.Outside("API overloaded")}
}

func TestAFailureIsAddedToTheJSON(t *testing.T) {
	a := failedAgent()
	a.Subagents = []domain.Subagent{{ID: "a1", State: domain.AgentIdle, Failed: true, Message: heard.Outside("out of tokens")}}
	got := toJSON(domain.WindowInfo{Agent: a})
	if got.State != "idle" || got.Status != "failed" || !got.Failed || got.Message != "API overloaded" {
		t.Errorf("a failed agent is still one that can take a prompt: %+v", got)
	}
	if s := got.Subagents[0]; s.State != "idle" || !s.Failed || s.Message != "out of tokens" {
		t.Errorf("subagent: %+v", s)
	}
	if failed, err := json.Marshal(got); err != nil || strings.Contains(string(failed), `"failure"`) || strings.Contains(string(failed), `"resets"`) {
		t.Errorf("nobody knows what kind of failure: %s, %v", failed, err)
	}
	a.Failure, a.Resets = domain.FailureLimited, time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)
	if limited, err := json.Marshal(toJSON(domain.WindowInfo{Agent: a})); err != nil || !strings.Contains(string(limited), `"failure":"limited","resets":"2026-01-31T09:30:00Z"`) {
		t.Errorf("a limit that resets: %s, %v", limited, err)
	}
	fine, err := json.Marshal(toJSON(domain.WindowInfo{Agent: claudeIn(domain.AgentIdle)}))
	if err != nil || strings.Contains(string(fine), "failed") {
		t.Errorf("one that did not fail: %s, %v", fine, err)
	}
}

func TestUntil(t *testing.T) {
	for _, tc := range []struct {
		want      string
		s         sighting
		seenAgent bool
		done      bool
		code      int
	}{
		{want: "idle", s: sighting{agent: claudeIn(domain.AgentIdle)}, done: true},
		{want: "idle", s: sighting{agent: claudeIn(domain.AgentWorking)}},
		{want: "idle", s: sighting{agent: claudeIn(domain.AgentBlocked)}},
		{want: "idle", s: sighting{}},
		{want: "idle", s: sighting{gone: true}, done: true, code: exitGone},
		{want: "working", s: sighting{agent: claudeIn(domain.AgentWorking)}, done: true},
		{want: "blocked", s: sighting{agent: claudeIn(domain.AgentBlocked)}, done: true},
		{want: "done", s: sighting{agent: claudeIn(domain.AgentIdle)}, done: true},
		{want: "done", s: sighting{agent: claudeIn(domain.AgentBlocked)}, done: true, code: exitBlocked},
		{want: "done", s: sighting{agent: claudeIn(domain.AgentWorking)}},
		// It may be done, or not.
		{want: "done", s: sighting{agent: claudeIn(domain.AgentQuiet)}, done: true, code: exitQuiet},
		{want: "quiet", s: sighting{agent: claudeIn(domain.AgentQuiet)}, done: true},
		{want: "idle", s: sighting{agent: claudeIn(domain.AgentQuiet)}},
		// No agent yet: one may be about to start.
		{want: "done", s: sighting{}},
		{want: "done", s: sighting{}, seenAgent: true, done: true, code: exitGone},
		// A failed turn ends a wait for any rest, but not as one that went well.
		{want: "done", s: sighting{agent: failedAgent()}, done: true, code: exitFailed},
		{want: "idle", s: sighting{agent: failedAgent()}, done: true, code: exitFailed},
		{want: "working", s: sighting{agent: failedAgent()}},
		{want: "exit", s: sighting{agent: failedAgent()}, seenAgent: true},
		{want: "exit", s: sighting{}},
		{want: "exit", s: sighting{}, seenAgent: true, done: true},
		{want: "exit", s: sighting{gone: true}, done: true},
		{want: "exit", s: sighting{agent: claudeIn(domain.AgentIdle)}, seenAgent: true},
	} {
		done, err := until(tc.want, tc.s, tc.seenAgent)
		code := 0
		if err != nil {
			code = ExitCode(err)
		}
		if done != tc.done || code != tc.code {
			t.Errorf("until %s with %+v (seen %v): got %v, code %d; want %v, %d", tc.want, tc.s, tc.seenAgent, done, code, tc.done, tc.code)
		}
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                "0s",
		12 * time.Second:            "12s",
		4*time.Minute + time.Second: "4m",
		2 * time.Hour:               "2h",
		2*time.Hour + 5*time.Minute: "2h5m",
		75 * time.Hour:              "3d",
	} {
		if got := ago(d); got != want {
			t.Errorf("ago(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestPrintAgents(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var b strings.Builder
	err := printAgents(&b, []domain.WindowInfo{
		{SessionName: "main", Window: 2, Label: heard.Outside("api"), Agent: domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: heard.Outside("Allow rm?"), Since: now.Add(-90 * time.Second)}},
		{SessionName: "main", Window: 3},
	}, now)
	want := "TARGET  NAME  KIND    STATUS   FOR  MESSAGE\n" +
		"main:2  api   claude  blocked  1m   Allow rm?\n" +
		"main:3  -     -       -        -\n"
	if err != nil || b.String() != want {
		t.Fatalf("got %v:\n%s\nwant:\n%s", err, b.String(), want)
	}
}

func TestAgentTrackerReportsOnlyChanges(t *testing.T) {
	win := func(pane domain.PaneID, a domain.Agent) domain.WindowInfo {
		return domain.WindowInfo{SessionName: "s", Window: domain.WindowID(pane), Pane: pane, Agent: a}
	}
	var tr agentTracker
	got := tr.update([]domain.WindowInfo{win(1, claudeIn(domain.AgentIdle)), win(2, claudeIn(domain.AgentWorking))})
	if len(got) != 2 {
		t.Fatalf("first update: %+v", got)
	}
	// Since moves on, but nothing anyone sees changed.
	same := claudeIn(domain.AgentIdle)
	same.Since = time.Now()
	if got := tr.update([]domain.WindowInfo{win(1, same), win(2, claudeIn(domain.AgentWorking))}); len(got) != 0 {
		t.Fatalf("nothing changed, got %+v", got)
	}
	// Done is a change of status, and an agent that is gone is one too.
	done := claudeIn(domain.AgentIdle)
	done.Unseen = true
	got = tr.update([]domain.WindowInfo{win(1, done)})
	if len(got) != 2 || got[0].Agent.Status() != "done" || got[1].Pane != 2 || got[1].Agent.Active() {
		t.Fatalf("got %+v", got)
	}
	if line := eventLine(got[1], time.Date(2026, 1, 1, 9, 5, 0, 0, time.UTC)); line != "09:05:00 s:2 claude none" {
		t.Fatalf("event line %q", line)
	}
}

func TestAgentTrackerReportsDetailsOnlyWhenAsked(t *testing.T) {
	a := claudeIn(domain.AgentWorking)
	a.Path, a.Branch = heard.Outside("/src"), heard.Outside("main")
	a.Subagents = []domain.Subagent{{ID: "a1", Kind: "Explore", State: domain.AgentWorking}}
	for name, change := range map[string]func(*domain.Agent){
		"directory": func(a *domain.Agent) { a.Path = heard.Outside("/src/api") },
		"branch":    func(a *domain.Agent) { a.Branch = heard.Outside("fix") },
		"about":     func(a *domain.Agent) { a.About = heard.Outside("Fixing the login") },
		"subagent": func(a *domain.Agent) {
			a.Subagents = []domain.Subagent{{ID: "a1", Kind: "Explore", State: domain.AgentIdle}}
		},
		"subagents": func(a *domain.Agent) { a.Subagents = nil },
	} {
		b := a
		change(&b)
		for _, details := range []bool{false, true} {
			tr := agentTracker{details: details}
			tr.update([]domain.WindowInfo{{Pane: 1, Agent: a}})
			if got := tr.update([]domain.WindowInfo{{Pane: 1, Agent: a}}); len(got) != 0 {
				t.Errorf("details %v: nothing changed, got %+v", details, got)
			}
			if got := tr.update([]domain.WindowInfo{{Pane: 1, Agent: b}}); (len(got) == 1) != details {
				t.Errorf("%s changed, details %v: got %+v", name, details, got)
			}
		}
	}
}

func TestAgentJSONLeavesOutWhatIsUnknown(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a := claudeIn(domain.AgentWorking)
	a.Since = at
	a.Dir = heard.Outside("src")
	encode := func() string {
		raw, err := json.Marshal(toJSON(domain.WindowInfo{SessionName: "main", Window: 2, Pane: 3, Page: 4, Label: heard.Outside("api"), Agent: a}))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	base := `{"target":"main:2","session":"main","window":2,"pane":3,"page":4,"label":"api","kind":"claude",` +
		`"state":"working","status":"working","since":"2026-01-01T12:00:00Z","message":""`
	if got, want := encode(), base+"}"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	a.Path, a.Branch, a.About = heard.Outside("/src"), heard.Outside("main"), heard.Outside("Fixing the login")
	a.Subagents = []domain.Subagent{
		{ID: "a1", Kind: "Explore", Description: heard.Outside("Look"), State: domain.AgentBlocked, Message: heard.Outside("May I?"), Since: at},
		{Kind: "Plan", State: domain.AgentWorking, Since: at},
	}
	want := base + `,"dir":"/src","branch":"main","description":"Fixing the login","subagents":[` +
		`{"id":"a1","kind":"Explore","description":"Look","state":"blocked","since":"2026-01-01T12:00:00Z","message":"May I?"},` +
		`{"kind":"Plan","state":"working","since":"2026-01-01T12:00:00Z"}]}`
	if got := encode(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestGridLines(t *testing.T) {
	cell := func(s string, w int) domain.Cell { return domain.Cell{Content: s, Width: w} }
	g := domain.Grid{Size: domain.Size{W: 4, H: 3}, Cells: []domain.Cell{
		cell("a", 1), cell("", 1), cell("b", 1), cell(" ", 1),
		cell("世", 2), cell("", 0), cell("x", 1), cell(" ", 1),
		cell(" ", 1), cell(" ", 1), cell(" ", 1), cell(" ", 1),
	}}
	got := gridLines(g)
	if want := []string{"a b", "世x", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := trimLines(got); len(got) != 2 {
		t.Fatalf("trimmed: %q", got)
	}
}

func TestAHookIsFromTheProcessThatRanIt(t *testing.T) {
	in := func() []observed.Observation {
		return hooks.ClaudeObservations(hooks.ClaudeInput{Event: "SessionStart", SessionID: "c1"})
	}
	at := time.Unix(5, 0)
	agent, outer := observed.Process{PID: 3, Started: 30}, observed.Process{PID: 2, Started: 20}
	got := seenFrom(in(), 7, at, []observed.Process{agent, outer})
	want := []observed.Observation{{
		Who:  observed.Origin{Harness: "claude", Conversation: "c1", Window: "7", Process: agent, Outer: []observed.Process{outer}},
		At:   at,
		What: observed.Began{},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	want[0].Who.Outer = []observed.Process{}
	if got := seenFrom(in(), 7, at, []observed.Process{agent}); !reflect.DeepEqual(got, want) {
		t.Errorf("with nothing above it: got %+v, want %+v", got, want)
	}
	// Whoever ran it has gone, so there is no telling who it was.
	if got := seenFrom(in(), 7, at, nil); len(got) != 1 || got[0].Who.Process != (observed.Process{}) {
		t.Errorf("got %+v, want no process", got)
	}
}

func TestAReportedStateSaysWhichProcessesMayBeTheAgent(t *testing.T) {
	at := time.Unix(5, 0)
	above := []observed.Process{{PID: 4, Started: 40}, {PID: 3, Started: 30}}
	who := observed.Origin{Harness: "fake", Window: "7", Outer: above}
	for state, want := range map[domain.AgentState]observed.Claim{
		domain.AgentIdle:    observed.NowIs{Status: agent.StatusIdle},
		domain.AgentWorking: observed.NowIs{Status: agent.StatusWorking},
		domain.AgentBlocked: observed.NowIs{Status: agent.StatusNeedsSomeone, Text: "Allow it?"},
		domain.AgentNone:    observed.Ended{Reason: agent.Finished},
	} {
		if got := saidOf(stateClaim(state, "Allow it?"), "fake", 7, at, above); !reflect.DeepEqual(got, observed.Observation{Who: who, At: at, What: want}) {
			t.Errorf("%v: got %+v, want %+v of %+v", state, got, want, who)
		}
	}
}

func TestAHookThatNamesTheStateIsHeardByTheLifecycle(t *testing.T) {
	const prompt = `{"hook_event_name":"UserPromptSubmit","session_id":"c1"}`
	const silent = `{"hook_event_name":"Notification","session_id":"c1","message":"Allow?"}`
	for _, tc := range []struct {
		name, harness, input, state string
		want                        observed.Claim
	}{
		{"the event says it", "claude", prompt, "blocked", observed.PromptTaken{}},
		{"the event says nothing", "claude", silent, "blocked", observed.NowIs{Status: agent.StatusNeedsSomeone, Text: "Allow?"}},
		{"nothing says anything", "claude", silent, "asleep", nil},
		{"another harness", "codex", `{"hook_event_name":"New","session_id":"c1"}`, "working", observed.NowIs{Status: agent.StatusWorking}},
	} {
		h, _ := hooks.HarnessNamed(tc.harness)
		in, err := h.Read([]byte(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		got := hookObservations(in, []string{tc.state})
		if tc.want == nil {
			if len(got) > 0 {
				t.Errorf("%s: got %+v, want nothing", tc.name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].What != tc.want || got[0].Who.Harness != tc.harness || got[0].Who.Conversation != "c1" {
			t.Errorf("%s: got %+v, want %+v of %s", tc.name, got, tc.want, tc.harness)
		}
	}
}

func hookInput(t *testing.T, input string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = stdin
		_ = f.Close()
	})
}

func TestAnUnknownKindsHookIsNeverReadAsAnothers(t *testing.T) {
	const start = `{"hook_event_name":"SessionStart","session_id":"s","message":"Allow it?","cwd":"/src"}`
	needs := observed.NowIs{Status: agent.StatusNeedsSomeone, Text: "Allow it?"}
	for _, tc := range []struct {
		name, kind, input string
		args              []string
		harness           string
		want              observed.Claim
	}{
		{"no state", "amp", start, nil, "", nil},
		{"no such state", "amp", start, []string{"asleep"}, "", nil},
		{"a state", "amp", start, []string{"blocked"}, "amp", needs},
		{"a state, and input of its own", "amp", `EVENT start`, []string{"working"}, "amp", observed.NowIs{Status: agent.StatusWorking}},
		{"no kind, as older floes installed", "", start, nil, "claude", observed.Began{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(PaneEnv, "7")
			hookInput(t, tc.input)
			server := &heardServer{}
			a := &App{opts: Options{Dial: func() (Server, error) { return server, nil }}}
			if err := a.reportFromHook(tc.args, nil, tc.kind); err != nil {
				t.Fatal(err)
			}
			got := server.heard.Observations
			if tc.want == nil {
				if len(got) > 0 {
					t.Fatalf("got %+v, want nothing", got)
				}
				return
			}
			if len(got) != 1 || got[0].What != tc.want || got[0].Who.Harness != tc.harness || got[0].Who.Window != "7" {
				t.Fatalf("got %+v, want %+v of %s", got, tc.want, tc.harness)
			}
		})
	}
}

func TestReportHintFitsTheAgent(t *testing.T) {
	for kind, want := range map[string]string{
		"claude": "does it report its state? (floe agent install claude)",
		"codex":  "does it report its state? (floe agent install codex)",
		"amp":    "does it report its state? (floe agent help says how, under report)",
		"":       "does it report its state? (floe agent help says how, under report)",
	} {
		if got := reportHint(kind); got != want {
			t.Errorf("%q: got %q, want %q", kind, got, want)
		}
	}
}

func TestTheDocsHaveEveryHarnessWithHooks(t *testing.T) {
	docs, err := os.ReadFile("../../../docs/agents.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hooks.Harnesses() {
		if strings.Contains(agentUsage, "\n  install "+h.Name+" ") {
			continue // floe agent help has all of it
		}
		known, _ := harness.Named(h.Name)
		if !strings.Contains(string(docs), "\n| "+known.Product+" |") {
			t.Errorf("docs/agents.md does not say what %s tells floe", known.Product)
		}
	}
}

// Codex's background server has the environment of whichever window started it.
func TestAHookOfCodexsSharedServerNamesNoWindow(t *testing.T) {
	codex, _ := hooks.HarnessNamed("codex")
	report := func(pane domain.PaneID, args ...string) (domain.ObserveAgent, error) {
		server := &heardServer{}
		a := &App{opts: Options{Dial: func() (Server, error) { return server, nil }}}
		from := []observed.Process{{PID: startCodex(t, args...)}}
		err := a.observeHook(codex, []byte(`{"hook_event_name":"SessionStart","session_id":"c1"}`), nil, pane, time.Now(), from)
		return server.heard, err
	}
	own, err := report(1)
	if err != nil || own.Pane != 1 || len(own.Observations) != 1 || own.Observations[0].Who.Window != "1" || own.Observations[0].Who.Process.PID == 0 {
		t.Errorf("a window's own Codex: got %+v, %v", own, err)
	}
	if none, err := report(0); !errors.Is(err, errNotInside) || len(none.Observations) > 0 {
		t.Errorf("one outside floe: got %+v, %v", none, err)
	}
	for _, pane := range []domain.PaneID{0, 1} {
		got, err := report(pane, "app-server", "--listen", "unix://")
		want := observed.Origin{Harness: "codex", Conversation: "c1"}
		if err != nil || got.Pane != 0 || len(got.Observations) != 1 || !reflect.DeepEqual(got.Observations[0].Who, want) {
			t.Errorf("the shared server, started in pane %d: got %+v, %v", pane, got, err)
		}
	}
}

// The shared server also runs the hooks of a Codex outside floe, so one is told of
// floe only once it is known to be in a window.
func TestACodexOfTheSharedServerIsToldOfFloeInAWindow(t *testing.T) {
	codex, _ := hooks.HarnessNamed("codex")
	for _, tt := range []struct {
		name    string
		args    []string
		windows []domain.WindowInfo
		err     error
		told    bool
	}{
		{"a window's own", nil, nil, nil, true},
		{"shared, in a window", []string{"app-server"}, []domain.WindowInfo{{Pane: 3}}, nil, true},
		{"shared, in none that is known", []string{"app-server"}, nil, nil, false},
		{"shared, in several", []string{"app-server"}, []domain.WindowInfo{{Pane: 3}, {Pane: 4}}, nil, false},
		{"shared, and floe cannot tell", []string{"app-server"}, nil, errors.New("no"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := &placingServer{found: domain.Result{Windows: tt.windows, Err: tt.err}}
			a := &App{opts: Options{Dial: func() (Server, error) { return server, nil }}}
			from := []observed.Process{{PID: startCodex(t, tt.args...)}}
			told := printed(t, func() {
				_ = a.observeHook(codex, []byte(`{"hook_event_name":"SessionStart","session_id":"c1","source":"startup"}`), nil, 1, time.Now(), from)
			})
			if got := strings.Contains(told, "You are in a window of floe"); got != tt.told {
				t.Errorf("it printed %q", told)
			}
			if want := (domain.Conversation{Kind: "codex", ID: "c1"}); tt.args != nil && server.asked != want {
				t.Errorf("it asked for the window of %+v", server.asked)
			}
		})
	}
}

// placingServer takes in all that is observed, and finds conversations.
type placingServer struct {
	Server
	found domain.Result
	asked domain.Conversation
}

func (s *placingServer) Request(c domain.Command) <-chan domain.Result {
	r := make(chan domain.Result, 1)
	if find, ok := c.(domain.FindConversation); ok {
		s.asked = find.Conversation
		r <- s.found
	} else {
		r <- domain.Result{}
	}
	return r
}

func (s *placingServer) Close() {}

// printed returns what run prints to stdout.
func printed(t *testing.T, run func()) string {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	stdout := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = stdout }()
	run()
	out, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// startCodex runs a process with these arguments until the test ends.
func startCodex(t *testing.T, args ...string) int {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"-c", "echo; read x", "codex"}, args...)...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
	// Linux may not tell its arguments until it runs.
	if _, err := out.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// A wrapper that floe cannot tell by its name says which agent it runs.
func TestAHookLeavesTheWindowToTheAgentThatAWrapperNames(t *testing.T) {
	t.Setenv(PaneEnv, "7")
	server := &heardServer{}
	a := &App{opts: Options{Dial: func() (Server, error) { return server, nil }}}
	t.Setenv(agentEnv, "grok")
	if err := a.reportFromHook(nil, nil, "claude"); !errors.Is(err, errNotItsHook) {
		t.Errorf("a hook of Claude Code's that Grok runs: %v", err)
	}
	t.Setenv(agentEnv, "claude")
	if err := a.reportFromHook(nil, nil, "claude"); err != nil {
		t.Errorf("one that Claude Code runs: %v", err)
	}
}

// heardServer keeps what a hook tells the server.
type heardServer struct {
	Server
	heard domain.ObserveAgent
}

func (s *heardServer) Request(c domain.Command) <-chan domain.Result {
	if seen, ok := c.(domain.ObserveAgent); ok {
		s.heard = seen
	}
	r := make(chan domain.Result, 1)
	r <- domain.Result{}
	return r
}

func (s *heardServer) Close() {}
