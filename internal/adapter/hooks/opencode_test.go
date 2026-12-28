package hooks

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observe"
	"github.com/thomassbooth/floe/internal/observed"
)

var record = flag.Bool("record", false, "write what floe's plugins say to testdata")

// opencodeRecordings are what the plugins hear. OpenCode 2 was recorded; there is
// no recording of OpenCode 1 and Kilo Code, only what their source says. A server
// is one of those without its interface, as when it only runs a prompt, and a
// window one with it.
var opencodeRecordings = []struct {
	dir, side string
	// shows is what floe shows as the plugin speaks.
	shows map[string][]string
}{
	{"opencode-2.5.1", "tui", map[string][]string{
		"asks-in-full": {
			"idle turn 0", "working turn 1", "permission turn 1", "working turn 1", "permission turn 1", "working turn 1", "idle turn 1",
			"working turn 2", "permission turn 2", "working turn 2", "idle turn 2",
			"working turn 3", "permission turn 3", "working turn 3", "idle turn 3",
		},
		"interrupt-with-a-subagent": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey slow 25 working turn 1",
			"idle turn 1, Survey slow 25 working turn 1",
			"working turn 2, Survey slow 25 working turn 1",
			"idle turn 2, Survey slow 25 working turn 1",
			"idle turn 2, Survey slow 25 exited turn 1",
			"working turn 3, Survey slow 25 exited turn 1",
			"idle turn 3, Survey slow 25 exited turn 1",
		},
		"leave-and-return": {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2"},
		"nested-subagent-asks": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey delegate(please run) working turn 1",
			"working turn 1, Survey delegate(please run) working turn 1, Survey please run working turn 1",
			"idle turn 1, Survey delegate(please run) working turn 1, Survey please run working turn 1",
			"idle turn 1, Survey delegate(please run) working turn 1, Survey please run permission turn 1",
			"idle turn 1, Survey delegate(please run) exited turn 1, Survey please run permission turn 1",
			"working turn 2, Survey delegate(please run) exited turn 1, Survey please run permission turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run permission turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run working turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
			"idle turn 2, Survey delegate(please run) working turn 1, Survey please run exited turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
			"working turn 3, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
			"idle turn 3, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
		},
		"question-answered-then-dismissed": {"idle turn 0", "working turn 1", "input turn 1", "working turn 1", "idle turn 1", "working turn 2", "input turn 2", "working turn 2", "idle turn 2"},
		"turn-fails":                       {"idle turn 0", "working turn 1", "failed turn 1"},
		// Not captured, but shaped as the events in the program are.
		"answers": {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "idle turn 2", "working turn 3", "idle turn 3"},
	}},
	{"opencode-1-by-source", "server", map[string][]string{
		"answers":                   {"idle turn 0", "working turn 1", "idle turn 1"},
		"another-session-prompted":  {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "idle turn 2", "working turn 3", "idle turn 3"},
		"fails-after-a-recovery":    {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "failed turn 2"},
		"interrupted-at-a-question": {"idle turn 0", "working turn 1", "input turn 1", "idle turn 1"},
		"permission-given":          {"idle turn 0", "working turn 1", "permission turn 1", "working turn 1", "idle turn 1"},
		"question-after-the-turn":   {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "input turn 2", "working turn 2", "idle turn 2"},
		"subagent-asks": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey the tests working turn 1",
			"working turn 1, Survey the tests input turn 1",
			"working turn 1, Survey the tests working turn 1",
			"working turn 1, Survey the tests exited turn 1",
			"idle turn 1, Survey the tests exited turn 1",
		},
	}},
	{"opencode-1-window-by-source", "window", map[string][]string{
		// The session left asks for permission unseen, and still does on return.
		"leaves-a-running-session": {
			"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "idle turn 2",
			"working turn 3", "permission turn 3", "working turn 3", "idle turn 3",
		},
		"looks-into-a-subagent": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey the tests working turn 1",
			"working turn 1, Survey the tests exited turn 1",
			"idle turn 1, Survey the tests exited turn 1",
		},
		"opens-an-older-session": {"idle turn 0", "working turn 1", "idle turn 1"},
	}},
}

// said is the file with what a plugin said on hearing a recording.
func said(recording string) string { return strings.TrimSuffix(recording, ".jsonl") + ".said" }

func recordings(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", dir, "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no recordings in %s: %v", dir, err)
	}
	return files
}

func TestWhatOpenCodesPluginsSayShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	for _, r := range opencodeRecordings {
		for _, file := range recordings(t, r.dir) {
			name := strings.TrimSuffix(filepath.Base(file), ".jsonl")
			t.Run(r.dir+"/"+name, func(t *testing.T) {
				data, err := os.ReadFile(said(file))
				if err != nil {
					t.Fatal(err)
				}
				if got := showsOf(t, data); !slices.Equal(got, r.shows[name]) {
					t.Errorf("got\n%q,\nwant\n%q", got, r.shows[name])
				}
			})
		}
	}
}

// showsOf gives a lifecycle the lines that a plugin wrote.
func showsOf(t *testing.T, lines []byte) []string {
	t.Helper()
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	l := lifecycle.New()
	var out []string
	last := ""
	for line := range bytes.Lines(lines) {
		ev, err := observe.Read(line, "")
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		at = at.Add(time.Second)
		for _, o := range ev.Observations {
			o.At, o.Who.Process, o.Who.Window = at, observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil {
				t.Errorf("%s: %v", line, err)
			}
		}
		if now := shows(l); now != last {
			out = append(out, now)
			last = now
		}
	}
	return out
}

// javascript is a runtime for the plugins: one there is, or the one within
// OpenCode, which is Bun.
func javascript(t *testing.T) []string {
	t.Helper()
	for _, name := range []string{"node", "bun"} {
		if path, err := exec.LookPath(name); err == nil {
			return []string{path}
		}
	}
	path, err := exec.LookPath("opencode")
	if err != nil {
		t.Skip("there is no node, bun or opencode to run the plugins with")
	}
	return []string{"/usr/bin/env", "BUN_BE_BUN=1", path}
}

// hosted is how a plugin is run.
type hosted struct {
	harness         Harness
	side, recording string
	// floe is what it runs, or else one that notes what it is told.
	floe string
	env  []string
	args []string
	// silent is for one that may not run floe.
	silent bool
	// answers are the lines that floe writes as the plugin asks for each request.
	answers map[string]string
}

// run returns what the plugin told floe.
func (h hosted) run(t *testing.T) []byte {
	t.Helper()
	js := javascript(t)
	dir := t.TempDir()
	if _, err := h.harness.Install(filepath.Join(dir, "plugins")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "said")
	floe := h.floe
	if floe == "" {
		floe = filepath.Join(dir, "floe")
		// The last word is only there once all others are.
		var answers strings.Builder
		for request, line := range h.answers {
			fmt.Fprintf(&answers, "*'\"event\":\"asked\"'*'\"request\":\"%s\"'*) printf '%%s\\n' '%s';;\n", request, line)
		}
		script := ": > '" + out + "'\nwhile IFS= read -r line; do\nprintf '%s\\n' \"$line\" >> '" + out +
			"'\ncase \"$line\" in\n" + answers.String() + "esac\ndone\necho \"$*\" > '" + out + ".all'"
		writeScript(t, floe, script)
	}
	driver, err := filepath.Abs(filepath.Join("testdata", "opencode.js"))
	if err != nil {
		t.Fatal(err)
	}
	recording, err := filepath.Abs(h.recording)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	args := append(js[1:], driver, filepath.Join(dir, "plugins"), h.side, recording)
	cmd := exec.CommandContext(ctx, js[0], append(args, h.args...)...)
	cmd.Env = append(os.Environ(), "HOME="+dir, "FLOE_PANE=1", "FLOE_BIN="+floe, "SAID="+out)
	cmd.Env = append(cmd.Env, h.env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if printed, err := cmd.Output(); err != nil || string(printed) != "heard all\n" {
		t.Fatalf("the plugin printed %q and %q: %v", printed, stderr.String(), err)
	}
	if h.silent {
		// It would have started floe before it heard all.
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the plugin ran floe: %v", err)
		}
		return nil
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if args, err := os.ReadFile(out + ".all"); err == nil && len(args) > 0 {
			if want := "agent observe --quiet --kind " + h.harness.Name + " --pid "; !strings.HasPrefix(string(args), want) {
				t.Errorf("the plugin ran floe %s, want %s", args, want)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the plugin's floe does not end with it")
		}
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOpenCodesPluginsSayWhatTheyHear(t *testing.T) {
	t.Parallel()
	for _, r := range opencodeRecordings {
		for _, file := range recordings(t, r.dir) {
			t.Run(file, func(t *testing.T) {
				got := hosted{harness: opencodeHarness, side: r.side, recording: file}.run(t)
				if *record {
					if err := os.WriteFile(said(file), got, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(said(file))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("the plugin said\n%s\nwant\n%s", got, want)
				}
				if r.side != "tui" {
					if kilo := (hosted{harness: kiloHarness, side: r.side, recording: file}).run(t); !bytes.Equal(kilo, want) {
						t.Errorf("Kilo Code's said\n%s", kilo)
					}
				}
			})
		}
	}
}

func TestOpenCodesPluginsDoNothingWhereTheyHaveNothingToSay(t *testing.T) {
	t.Parallel()
	v1 := filepath.Join("testdata", "opencode-1-by-source", "permission-given.jsonl")
	for name, h := range map[string]hosted{
		"OpenCode 2 outside floe":     {side: "tui", recording: filepath.Join("testdata", "opencode-2.5.1", "turn-fails.jsonl"), env: []string{"FLOE_PANE="}},
		"OpenCode 1 outside floe":     {side: "server", recording: v1, env: []string{"FLOE_PANE="}},
		"a server that windows share": {side: "server", recording: v1, args: []string{"serve"}},
	} {
		t.Run(name, func(t *testing.T) {
			h.harness, h.silent = opencodeHarness, true
			h.run(t)
		})
	}
}

func TestOpenCodesPluginsDoWithoutFloe(t *testing.T) {
	t.Parallel()
	for _, r := range opencodeRecordings {
		h := hosted{harness: opencodeHarness, side: r.side, recording: recordings(t, r.dir)[0], silent: true}
		h.floe = filepath.Join(t.TempDir(), "missing")
		h.run(t)
		// One that ends at once breaks the pipe.
		h.floe = "/usr/bin/true"
		h.run(t)
	}
}

func TestOpenCodeIsAnsweredByRequest(t *testing.T) {
	t.Parallel()
	const s = `"sessionID":"a"`
	recording, replies := filepath.Join(t.TempDir(), "asks.jsonl"), filepath.Join(t.TempDir(), "replies")
	shell := func(id string) string {
		return `{"session":"a","message":{"id":"m` + id + `","content":[{"type":"tool","id":"c` + id + `","name":"shell","state":{"status":"running","input":{"command":"make ` + id + `"}}}]}}
{"type":"permission.asked","data":{"id":"` + id + `",` + s + `,"action":"shell","resources":["make ` + id + `"],"save":["make *"],"source":{"messageID":"m` + id + `","id":"c` + id + `"}}}
`
	}
	form := `{"type":"form.created","data":{"form":{"id":"f1",` + s + `,"metadata":{"kind":"question"},"fields":[
{"key":"q0","type":"string","title":"One","description":"Which?","custom":true,"options":[{"label":"A","value":"va"},{"label":"B","value":"vb"}]},
{"key":"q1","type":"multiselect","title":"Many","description":"Which ones?","options":[{"label":"C","value":"vc"},{"label":"D","value":"vd"},{"label":"E","value":"ve"}]},
{"key":"q2","type":"multiselect","title":"More","description":"What else?","custom":true,"options":[{"label":"F","value":"vf"}]},
{"key":"q3","type":"string","title":"Name","description":"What name?"}]}}}`
	if err := os.WriteFile(recording, []byte(`{"type":"session.created","data":{`+s+`}}
{"route":{"type":"session",`+s+`}}
{"type":"session.execution.started","data":{`+s+`}}
`+shell("p1")+`{"results":1}
`+shell("p2")+`{"results":2}
`+strings.ReplaceAll(form, "\n", "")+`
{"results":3}
`+shell("p3")+`{"results":4}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	answer := func(id, request, answers string) string {
		return `{"event":"answer","answer":"` + id + `","conversation":"a","request":"` + request + `","answers":[` + answers + `]}`
	}
	got := hosted{
		harness: opencodeHarness, side: "tui", recording: recording, env: []string{"REPLIES=" + replies},
		answers: map[string]string{
			"p1": answer("a1", "p1", `{"picks":[2]}`),
			"p2": answer("a2", "p2", `{"picks":[3]}`),
			"f1": answer("a3", "f1", `{"picks":[2]},{"picks":[1,3]},{"text":"mine"},{"text":"floe"}`),
			// It was settled before.
			"p3": answer("a4", "p1", `{"picks":[1]}`),
		},
	}.run(t)
	var results []string
	for line := range strings.Lines(string(got)) {
		if strings.Contains(line, "answer_result") {
			results = append(results, strings.TrimSpace(line))
		}
	}
	if want := []string{
		`{"event":"answer_result","answer":"a1","how":"accepted"}`,
		`{"event":"answer_result","answer":"a2","how":"refused","why":"not today"}`,
		`{"event":"answer_result","answer":"a3","how":"accepted"}`,
		`{"event":"answer_result","answer":"a4","how":"gone"}`,
	}; !slices.Equal(results, want) {
		t.Errorf("it told floe\n%s", strings.Join(results, "\n"))
	}
	given, err := os.ReadFile(replies)
	if want := `{"sessionID":"a","requestID":"p1","decision":"always"}
{"sessionID":"a","requestID":"p2","decision":"reject"}
{"sessionID":"a","formID":"f1","answer":{"q0":"vb","q1":["vc","ve"],"q2":["mine"],"q3":"floe"}}
`; err != nil || string(given) != want {
		t.Errorf("OpenCode was told\n%s%v\nwant\n%s", given, err, want)
	}
}

// What OpenCode asks that floe cannot tell in full is left to the window.
func TestOnlyWhatIsToldInFullIsAnswerable(t *testing.T) {
	t.Parallel()
	const asked = `"id":"r","sessionID":"a"`
	const source = `,"source":{"messageID":"m","id":"c"}`
	const patch = `"patch":"@@ -1 +1 @@\n-a\n+b"`
	call := func(name, input string) string {
		return `{"session":"a","message":{"id":"m","content":[{"type":"tool","id":"c","name":"` + name + `","state":{"status":"running","input":` + input + `}}]}}
`
	}
	permission := func(rest string) string {
		return `{"type":"permission.asked","data":{` + asked + `,` + rest + `}}`
	}
	form := func(kind, field string) string {
		return `{"type":"form.created","data":{"form":{` + asked + `,"metadata":{"kind":"` + kind + `"},"fields":[{"key":"q","title":"T",` + field + `}]}}}`
	}
	for name, tc := range map[string]struct {
		line string
		// says is in what floe is told, or "" if it is not answerable.
		says, not string
	}{
		"a command":                      {call("shell", `{"command":"make"}`) + permission(`"action":"shell","resources":["make"],"save":["make *"]`+source), `"text":"$ make"`, ""},
		"a command that is not known":    {permission(`"action":"shell","resources":["make"],"save":["make *"]` + source), "", ""},
		"any command from now on":        {call("shell", `{"command":"make"}`) + permission(`"action":"shell","resources":["make"],"save":["*"]`+source), "Allow once", "Always allow"},
		"a tool that a program calls":    {call("execute", `{"code":"x"}`) + permission(`"action":"fetch","resources":["*"]`+source), "", ""},
		"an edit":                        {permission(`"action":"edit","resources":["a"],"save":["*"],"metadata":{"files":[{"file":"a","status":"modified",` + patch + `}]}`), `Edit a\n@@ -1 +1 @@\n-a\n+b`, "Always allow"},
		"an edit without a patch":        {permission(`"action":"edit","resources":["a"],"metadata":{"files":[{"file":"a"}]}`), "", ""},
		"an edit of a file that is cut":  {permission(`"action":"edit","resources":["a"],"metadata":{"files":[{"file":"a","more":true,` + patch + `}]}`), "", ""},
		"a move":                         {permission(`"action":"edit","resources":["a","b"],"metadata":{"files":[{"file":"a",` + patch + `}]}`), "", ""},
		"a question":                     {form("question", `"type":"string"`), `"free_text":true`, ""},
		"another form":                   {form("login", `"type":"string"`), "", ""},
		"a question of another kind":     {form("question", `"type":"number"`), "", ""},
		"a question with a further rule": {form("question", `"type":"string","pattern":"^a"`), "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			recording := filepath.Join(t.TempDir(), "asks.jsonl")
			if err := os.WriteFile(recording, []byte(`{"type":"session.created","data":{"sessionID":"a"}}
{"route":{"type":"session","sessionID":"a"}}
{"type":"session.execution.started","data":{"sessionID":"a"}}
`+tc.line+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			got := string(hosted{harness: opencodeHarness, side: "tui", recording: recording}.run(t))
			if !strings.Contains(got, `"event":"asked"`) {
				t.Fatalf("it did not say that it asks:\n%s", got)
			}
			if strings.Contains(got, `"answerable":true`) != (tc.says != "") || !strings.Contains(got, tc.says) || (tc.not != "" && strings.Contains(got, tc.not)) {
				t.Errorf("it told floe\n%s", got)
			}
		})
	}
}

// While OpenCode's server is gone, its windows hear nothing.
func TestWhatNoEventToldIsSeenInTheEnd(t *testing.T) {
	t.Parallel()
	recording := filepath.Join(t.TempDir(), "lost.jsonl")
	if err := os.WriteFile(recording, []byte(`{"lost":true,"type":"session.created","data":{"sessionID":"a","location":{"directory":"/"}}}
{"lost":true,"type":"session.execution.started","data":{"sessionID":"a"}}
{"lost":true,"type":"permission.asked","data":{"id":"p","sessionID":"a","action":"shell","resources":["make"]}}
{"route":{"type":"session","sessionID":"a"}}
{"lost":true,"type":"permission.replied","data":{"sessionID":"a","requestID":"p"},"looks":8}
{"lost":true,"type":"session.execution.succeeded","data":{"sessionID":"a"},"looks":8}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := showsOf(t, hosted{harness: opencodeHarness, side: "tui", recording: recording}.run(t))
	if want := []string{"idle turn 0", "working turn 1", "permission turn 1", "working turn 1", "idle turn 1"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// An older session that the user opens from the list had no event, and the
// window is to show that one, not the one last prompted.
func TestAWindowOfOpenCode1ShowsTheSessionOnScreen(t *testing.T) {
	t.Parallel()
	file := filepath.Join("testdata", "opencode-1-window-by-source", "opens-an-older-session.jsonl")
	for _, h := range []Harness{opencodeHarness, kiloHarness} {
		var starts []string
		for line := range strings.Lines(string(hosted{harness: h, side: "window", recording: file}.run(t))) {
			if strings.Contains(line, `"event":"started"`) || strings.Contains(line, `"event":"prompted"`) {
				starts = append(starts, strings.TrimSpace(line))
			}
		}
		if want := []string{
			`{"event":"started"}`,
			`{"event":"started","conversation":"ses_a","dir":"/project"}`,
			`{"event":"prompted","conversation":"ses_a","text":"Fix the login"}`,
			`{"event":"started","conversation":"ses_old","dir":"/elsewhere"}`,
			`{"event":"prompted","conversation":"ses_old","text":"Map the code for me"}`,
			`{"event":"started","conversation":"ses_a","dir":"/project"}`,
			`{"event":"prompted","conversation":"ses_a","text":"Fix the login"}`,
		}; !slices.Equal(starts, want) {
			t.Errorf("%s said it shows\n%s", h.Name, strings.Join(starts, "\n"))
		}
	}
}

// OpenCode 1 is answered as Kilo Code, its fork, is: by the request.
func TestOpenCode1IsAnsweredByRequest(t *testing.T) {
	t.Parallel()
	const make = `"permission":"bash","patterns":["make"],"always":["make *"]`
	const question = `{"type":"question.asked","properties":{"id":"q1","sessionID":"a","questions":[{"question":"Which?","header":"One","options":[{"label":"A","description":"a"},{"label":"B","description":"b"}]},{"question":"What name?","header":"Name","options":[]}]}}`
	recording := kiloRecording(t, kiloCalls("bash", `{"command":"make"}`)+
		kiloAsks("p1", make)+`{"results":1}
`+kiloAsks("p2", make)+`{"results":2}
`+question+`
{"results":3}
`+kiloAsks("p3", make)+`{"results":4}
`)
	answer := func(id, request, answers string) string {
		return `{"event":"answer","answer":"` + id + `","conversation":"a","request":"` + request + `","answers":[` + answers + `]}`
	}
	replies := filepath.Join(t.TempDir(), "replies")
	got := hosted{
		harness: opencodeHarness, side: "server", recording: recording, env: []string{"REPLIES=" + replies},
		answers: map[string]string{
			"p1": answer("a1", "p1", `{"picks":[2]}`),
			"p2": answer("a2", "p2", `{"picks":[3]}`),
			"q1": answer("a3", "q1", `{"picks":[2]},{"text":"floe"}`),
			// It was settled before.
			"p3": answer("a4", "p1", `{"picks":[1]}`),
		},
	}.run(t)
	var results []string
	for line := range strings.Lines(string(got)) {
		if strings.Contains(line, "answer_result") {
			results = append(results, strings.TrimSpace(line))
		}
	}
	if want := []string{
		`{"event":"answer_result","answer":"a1","how":"accepted"}`,
		`{"event":"answer_result","answer":"a2","how":"accepted"}`,
		`{"event":"answer_result","answer":"a3","how":"accepted"}`,
		`{"event":"answer_result","answer":"a4","how":"gone"}`,
	}; !slices.Equal(results, want) {
		t.Errorf("it told floe\n%s\nof\n%s", strings.Join(results, "\n"), got)
	}
	given, err := os.ReadFile(replies)
	if want := `{"path":{"id":"a","permissionID":"p1"},"body":{"response":"always"}}
{"path":{"id":"a","permissionID":"p2"},"body":{"response":"reject"}}
{"url":"/question/{requestID}/reply","path":{"requestID":"q1"},"body":{"answers":[["B"],["floe"]]},"headers":{"Content-Type":"application/json"}}
`; err != nil || string(given) != want {
		t.Errorf("OpenCode was told\n%s%v\nwant\n%s", given, err, want)
	}
}

// What OpenCode 1 asks that floe cannot tell in full is left to the window. It
// tells of an edit by another name than Kilo Code, and forgets what it always
// allows when it ends.
func TestOnlyWhatOpenCode1TellsInFullIsAnswerable(t *testing.T) {
	t.Parallel()
	const diff = `"diff":"Index: /project/a\n===\n--- /project/a\n+++ /project/a\n@@ -1 +1 @@\n-a\n+b\n"`
	const patch = `"patch":"--- a\n+++ a\n@@ -1 +1 @@\n-a\n+b"`
	runs := kiloCalls("bash", `{"command":"make","workdir":"/elsewhere"}`)
	asked := func(rest string) string { return kiloAsks("r", rest) }
	question := func(rest string) string {
		return `{"type":"question.asked","properties":{"id":"r","sessionID":"a","questions":[{"question":"Which?","header":"H",` + rest + `}]}}
`
	}
	const option = `"options":[{"label":"A","description":"a"}]`
	floe := filepath.Join(t.TempDir(), "floe")
	writeScript(t, floe, "cat > \"$SAID\"\necho \"$*\" > \"$SAID.all\"")
	for name, tc := range map[string]struct {
		lines string
		// says is in what floe is told, or "" if it is not answerable.
		says, not string
		env       []string
	}{
		"a command":                   {lines: runs + asked(`"permission":"bash","patterns":["make"],"always":["make *"],"metadata":{"command":"make"}`), says: `"text":"$ make\nworkdir: /elsewhere"`},
		"always, until it ends":       {lines: runs + asked(`"permission":"bash","patterns":["make"],"always":["make *"]`), says: `{"label":"Allow always","description":"Until OpenCode is restarted: make *"}`},
		"a command that is not known": {lines: asked(`"permission":"bash","patterns":["make"],"metadata":{"command":"make"}`)},
		"any command from now on":     {lines: runs + asked(`"permission":"bash","patterns":["make"],"always":["*"]`), says: "Allow once", not: "Allow always"},
		"rejecting":                   {lines: runs + asked(`"permission":"bash","patterns":["make"]`), says: "Also turns down everything else this session is asking for"},
		// Kilo Code's mark for what only a person may approve means nothing here.
		"a mark of Kilo Code's":        {lines: runs + asked(`"permission":"bash","patterns":["make"],"managed":{"revision":3}`), says: "Allow once"},
		"a directory for a command":    {lines: runs + asked(`"permission":"external_directory","patterns":["/elsewhere/*"],"always":["/elsewhere/*"],"metadata":{"command":"make"}`), says: `- /elsewhere/*\n\nFor $ make\nworkdir: /elsewhere`},
		"a directory for something":    {lines: asked(`"permission":"external_directory","patterns":["/etc/*"]`)},
		"an edit":                      {lines: asked(`"permission":"edit","patterns":["a"],"always":["*"],"metadata":{"filepath":"/project/a",` + diff + `}`), says: `"header":"Edit a","text":"@@ -1 +1 @@\n-a\n+b"`, not: "Allow always"},
		"an edit without its lines":    {lines: asked(`"permission":"edit","patterns":["a"],"metadata":{"filepath":"/project/a","diff":""}`)},
		"an edit of more than is told": {lines: asked(`"permission":"edit","patterns":["a","b"],"metadata":{"filepath":"/project/a",` + diff + `}`)},
		"a patch": {
			lines: asked(`"permission":"edit","patterns":["a","c"],"metadata":{"filepath":"a, c","diff":"x","files":[{"type":"move","filePath":"/project/a","movePath":"/project/b",` + patch + `},{"type":"delete","filePath":"/other/c",` + patch + `}]}`),
			says:  `"header":"Edit 2 files","text":"Move a to b\n@@ -1 +1 @@\n-a\n+b\n\nDelete /other/c\n@@`,
		},
		"a tool":                        {lines: kiloCalls("webfetch", `{"url":"http://x"}`) + asked(`"permission":"webfetch","patterns":["http://x"],"always":["*"],"metadata":{"timeout":5}`), says: `"header":"Call tool webfetch","text":"- http://x\ntimeout: 5\nurl: http://x"`, not: "Allow always"},
		"a tool that a program calls":   {lines: kiloCalls("execute", `{"code":"x"}`) + asked(`"permission":"srv_do","patterns":["*"],"metadata":{}`)},
		"a question":                    {lines: question(option), says: `"free_text":true`},
		"a question without the client": {lines: question(option), env: []string{"BARE=1"}},
		"an option that does more":      {lines: question(`"options":[{"label":"A","description":"a","deletes":true}]`)},
	} {
		t.Run(name, func(t *testing.T) {
			got := string(hosted{
				harness: opencodeHarness, side: "server", recording: kiloRecording(t, tc.lines), floe: floe,
				env: append(tc.env, "REPLIES="+filepath.Join(t.TempDir(), "replies")),
			}.run(t))
			if !strings.Contains(got, `"event":"asked"`) {
				t.Fatalf("it did not say that it asks:\n%s", got)
			}
			if strings.Contains(got, `"answerable":true`) != (tc.says != "") || !strings.Contains(got, tc.says) || (tc.not != "" && strings.Contains(got, tc.not)) {
				t.Errorf("it told floe\n%s", got)
			}
		})
	}
}

// The interface of OpenCode 1 and its forks loads only the plugins that the
// user's tui.json names.
func TestInstallingNamesThePluginForTheInterface(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, had, kilo, gone string
	}{
		"no settings": {"tui.json", "", "{\n  \"plugin\": [\n    \"./plugins/floe/shown.js\"\n  ]\n}\n", ""},
		"settings with comments": {
			"tui.jsonc",
			"{\n  // Mine.\n  \"theme\": \"dark\",\n}\n",
			"{\n  // Mine.\n  \"theme\": \"dark\",\n  \"plugin\": [\n    \"./plugins/floe/shown.js\"\n  ]\n}\n",
			"{\n  // Mine.\n  \"theme\": \"dark\"\n}\n",
		},
		"a list that ends in a comma": {
			"tui.json",
			"{\n  \"plugin\": [\n    \"sounds\",\n  ],\n}\n",
			"{\n  \"plugin\": [\n    \"sounds\",\n    \"./plugins/floe/shown.js\"\n  ],\n}\n",
			"{\n  \"plugin\": [\n    \"sounds\"\n  ],\n}\n",
		},
		"plugins of the user's": {
			"tui.json",
			"{\n  \"plugin\": [\n    \"sounds\", // Loud.\n    [\"./mine\", {\"x\": 1}]\n  ]\n}\n",
			"{\n  \"plugin\": [\n    \"sounds\", // Loud.\n    [\"./mine\", {\"x\": 1}],\n    \"./plugins/floe/shown.js\"\n  ]\n}\n",
			"{\n  \"plugin\": [\n    \"sounds\", // Loud.\n    [\"./mine\", {\"x\": 1}]\n  ]\n}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			config := t.TempDir()
			dir, settings := filepath.Join(config, "plugins"), filepath.Join(config, c.file)
			if c.had != "" {
				if err := os.WriteFile(settings, []byte(c.had), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if st, err := kiloHarness.Status(dir); err != nil || st.Current() {
				t.Fatalf("before: %+v, %v", st, err)
			}
			for range 2 {
				if _, err := kiloHarness.Install(dir); err != nil {
					t.Fatal(err)
				}
				if got, err := os.ReadFile(settings); err != nil || string(got) != c.kilo {
					t.Fatalf("installed, the settings are\n%s%v\nwant\n%s", got, err, c.kilo)
				}
			}
			if st, err := kiloHarness.Status(dir); err != nil || !st.Current() {
				t.Errorf("installed: %+v, %v", st, err)
			}
			if ch, err := kiloHarness.Uninstall(dir); err != nil || !ch.Changed {
				t.Fatalf("%+v, %v", ch, err)
			}
			got, err := os.ReadFile(settings)
			if c.gone == "" {
				if left, _ := filepath.Glob(filepath.Join(config, "*")); !slices.Equal(left, []string{dir}) || !os.IsNotExist(err) {
					t.Errorf("left %v", left)
				}
			} else if err != nil || string(got) != c.gone {
				t.Errorf("uninstalled, the settings are\n%s%v\nwant\n%s", got, err, c.gone)
			}
		})
	}
}

// OpenCode 1 takes the plugin of a directory from what its package.json exports
// for the interface, which is the file that OpenCode 2 loads.
func TestOpenCodesInterfaceIsNamedItsDirectory(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	if _, err := opencodeHarness.Install(filepath.Join(config, "plugins")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(config, "tui.json"))
	if want := "{\n  \"plugin\": [\n    \"./plugins/floe\"\n  ]\n}\n"; err != nil || string(got) != want {
		t.Errorf("the settings are\n%s%v", got, err)
	}
}

func TestSettingsThatCannotBeReadAreLeftAlone(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	settings := filepath.Join(config, "tui.json")
	const mine = `{"plugin": "sounds"}`
	if err := os.WriteFile(settings, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := kiloHarness.Install(filepath.Join(config, "plugins")); err == nil {
		t.Error("it took a plugin that is no list")
	}
	if got, _ := os.ReadFile(settings); string(got) != mine {
		t.Errorf("the settings are now %s", got)
	}
}

func TestWhereThePluginsOfOpenCodeGo(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for _, c := range []struct {
		harness Harness
		env     map[string]string
		want    string
	}{
		{opencodeHarness, nil, "/home/me/.config/opencode/plugins"},
		{opencodeHarness, map[string]string{"XDG_CONFIG_HOME": "/xdg"}, "/xdg/opencode/plugins"},
		{opencodeHarness, map[string]string{"XDG_CONFIG_HOME": "/xdg", "OPENCODE_CONFIG_DIR": "/oc"}, "/oc/plugins"},
		{kiloHarness, map[string]string{"OPENCODE_CONFIG_DIR": "/oc"}, "/home/me/.config/kilo/plugins"},
		{kiloHarness, map[string]string{"KILO_CONFIG_DIR": "/k"}, "/k/plugins"},
	} {
		got, err := c.harness.SettingsPath(func(name string) string { return c.env[name] })
		if err != nil || got != c.want {
			t.Errorf("%s with %v: %s, %v, want %s", c.harness.Name, c.env, got, err, c.want)
		}
	}
}

func TestInstallingInOpenCodeLeavesTheUsersPluginsAlone(t *testing.T) {
	t.Parallel()
	for _, h := range []Harness{opencodeHarness, kiloHarness} {
		config := t.TempDir()
		dir := filepath.Join(config, "plugins")
		mine := filepath.Join(dir, "mine.js")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, f := range []func(string) (Change, error){h.Install, h.Uninstall} {
			if ch, err := f(dir); err != nil || !ch.Changed {
				t.Fatalf("%s: %+v, %v", h.Name, ch, err)
			}
		}
		if left, _ := filepath.Glob(filepath.Join(config, "*", "*")); !slices.Equal(left, []string{mine}) {
			t.Errorf("%s: left %v", h.Name, left)
		}
		if left, _ := filepath.Glob(filepath.Join(config, "*")); !slices.Equal(left, []string{dir}) {
			t.Errorf("%s: left %v", h.Name, left)
		}
	}
}
