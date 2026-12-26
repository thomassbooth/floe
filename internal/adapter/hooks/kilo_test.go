package hooks

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const kiloRecordings = "kilo-7.11.3"

// kiloHears runs Kilo Code's plugin on a recording, with a client to reply by. It
// returns what the plugin told floe, and what it told Kilo Code.
func kiloHears(t *testing.T, recording string, answers map[string]string) (said, replies string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "replies")
	got := hosted{
		harness: kiloHarness, side: "server", recording: recording,
		env: []string{"REPLIES=" + file}, answers: answers,
	}.run(t)
	given, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(got), string(given)
}

func TestKiloCodesPluginSaysWhatItHears(t *testing.T) {
	t.Parallel()
	for _, file := range recordings(t, kiloRecordings) {
		got, _ := kiloHears(t, file, nil)
		if *record {
			if err := os.WriteFile(said(file), []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(said(file))
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: the plugin said\n%s\nwant\n%s", file, got, want)
		}
	}
}

func TestWhatKiloCodesPluginSaysShowsWhatItDoes(t *testing.T) {
	const p = "permission"
	for name, c := range map[string]struct {
		shows      []string
		answerable int
	}{
		"asks-in-full": {[]string{
			"idle turn 0", "working turn 1", p + " turn 1", "working turn 1", p + " turn 1", "working turn 1",
			"input turn 1", "working turn 1", p + " turn 1", "working turn 1", "idle turn 1",
		}, 5},
		// The second is for commands of a skill, which only a person may approve.
		"guarded": {[]string{
			"idle turn 0", "working turn 1", p + " turn 1", "working turn 1", "idle turn 1",
			"working turn 2", p + " turn 2", "working turn 2", "idle turn 2",
		}, 1},
	} {
		data, err := os.ReadFile(filepath.Join("testdata", kiloRecordings, name+".said"))
		if err != nil {
			t.Fatal(err)
		}
		if got := showsOf(t, data); !slices.Equal(got, c.shows) {
			t.Errorf("%s: got\n%q,\nwant\n%q", name, got, c.shows)
		}
		if n := bytes.Count(data, []byte(`"answerable":true`)); n != c.answerable {
			t.Errorf("%s: %d can be answered, want %d", name, n, c.answerable)
		}
	}
}

// kiloWindows has what Kilo Code 7.11.3 told its plugins in a window, recorded: the
// events of its server, the prompts, and where its interface was.
const kiloWindows = "kilo-7.11.3-window"

func TestKiloCodesPluginsSayWhatTheyHearInItsWindow(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		shows []string
		says  string
	}{
		// It says that it is busy once more after its last message.
		"completes-then-leaves-and-returns": {
			[]string{"idle turn 0", "working turn 1", "idle turn 1"},
			`{"event":"turn_ended","conversation":"ses_d4b6df6f6ffeJJlfajqKYemKPw","how":"completed","said":"Hello"}`,
		},
		// Started anew, so that no event told of the session opened from the list.
		"opens-an-older-session": {
			[]string{"idle turn 0"},
			`{"event":"started","conversation":"ses_d4b6df6f6ffeJJlfajqKYemKPw","dir":"/project"}
{"event":"prompted","conversation":"ses_d4b6df6f6ffeJJlfajqKYemKPw","text":"Say hi in one word"}`,
		},
	} {
		file := filepath.Join("testdata", kiloWindows, name+".jsonl")
		got := hosted{harness: kiloHarness, side: "window", recording: file}.run(t)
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
			t.Errorf("%s: the plugin said\n%s\nwant\n%s", name, got, want)
		}
		if !strings.Contains(string(got), c.says) {
			t.Errorf("%s: the plugin said\n%s\nwithout\n%s", name, got, c.says)
		}
		if shows := showsOf(t, got); !slices.Equal(shows, c.shows) {
			t.Errorf("%s: got\n%q,\nwant\n%q", name, shows, c.shows)
		}
	}
}

const kiloAtWork = `{"type":"session.created","properties":{"sessionID":"a","info":{"id":"a","directory":"/project"}}}
{"prompt":"a"}
{"type":"session.status","properties":{"sessionID":"a","status":{"type":"busy"}}}
`

func kiloCalls(tool, args string) string {
	return `{"hook":"tool.execute.before","input":{"tool":"` + tool + `","sessionID":"a","callID":"c"},"output":{"args":` + args + `}}
`
}

func kiloAsks(id, rest string) string {
	return `{"type":"permission.asked","properties":{"id":"` + id + `","sessionID":"a","tool":{"messageID":"m","callID":"c"},` + rest + `}}
`
}

func kiloRecording(t *testing.T, lines string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "asks.jsonl")
	if err := os.WriteFile(file, []byte(kiloAtWork+lines), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestKiloCodeIsAnsweredByRequest(t *testing.T) {
	t.Parallel()
	const make = `"permission":"bash","patterns":["make"],"always":["make *"]`
	question := `{"type":"question.asked","properties":{"id":"q1","sessionID":"a","questions":[
{"question":"Which?","header":"One","options":[{"label":"A","description":"a"},{"label":"B","description":"b"}]},
{"question":"Which ones?","header":"Many","multiple":true,"custom":false,"options":[{"label":"C","description":""},{"label":"D","description":""},{"label":"E","description":""}]},
{"question":"None?","header":"None","multiple":true,"options":[{"label":"F","description":""}]},
{"question":"What name?","header":"Name","options":[]}]}}`
	recording := kiloRecording(t, kiloCalls("bash", `{"command":"make"}`)+
		kiloAsks("p1", make)+`{"results":1}
`+kiloAsks("p2", make)+`{"results":2}
`+kiloAsks("guarded", make)+`{"results":3}
`+strings.ReplaceAll(question, "\n", "")+`
{"results":4}
`+kiloAsks("p3", make)+`{"results":5}
`)
	answer := func(id, request, answers string) string {
		return `{"event":"answer","answer":"` + id + `","conversation":"a","request":"` + request + `","answers":[` + answers + `]}`
	}
	got, replies := kiloHears(t, recording, map[string]string{
		"p1":      answer("a1", "p1", `{"picks":[2]}`),
		"p2":      answer("a2", "p2", `{"picks":[3]}`),
		"guarded": answer("a3", "guarded", `{"picks":[1]}`),
		"q1":      answer("a4", "q1", `{"picks":[2]},{"picks":[1,3]},{},{"text":"floe"}`),
		// It was settled before.
		"p3": answer("a5", "p1", `{"picks":[1]}`),
	})
	var results []string
	for line := range strings.Lines(got) {
		if strings.Contains(line, "answer_result") {
			results = append(results, strings.TrimSpace(line))
		}
	}
	if want := []string{
		`{"event":"answer_result","answer":"a1","how":"accepted"}`,
		`{"event":"answer_result","answer":"a2","how":"accepted"}`,
		`{"event":"answer_result","answer":"a3","how":"refused","why":"Kilo Code takes this answer only in its window"}`,
		`{"event":"answer_result","answer":"a4","how":"accepted"}`,
		`{"event":"answer_result","answer":"a5","how":"gone"}`,
	}; !slices.Equal(results, want) {
		t.Errorf("it told floe\n%s", strings.Join(results, "\n"))
	}
	if want := `{"path":{"id":"a","permissionID":"p1"},"body":{"response":"always"}}
{"path":{"id":"a","permissionID":"p2"},"body":{"response":"reject"}}
{"path":{"id":"a","permissionID":"guarded"},"body":{"response":"once"}}
{"url":"/question/{requestID}/reply","path":{"requestID":"q1"},"body":{"answers":[["B"],["C","E"],[],["floe"]]},"headers":{"Content-Type":"application/json"}}
`; replies != want {
		t.Errorf("Kilo Code was told\n%s\nwant\n%s", replies, want)
	}
}

// The window can be faster, and the event that says so late.
func TestKiloCodeSaysThatARequestIsGone(t *testing.T) {
	t.Parallel()
	recording := kiloRecording(t, kiloCalls("bash", `{"command":"make"}`)+
		`{"type":"permission.asked","properties":{"id":"p1","sessionID":"a","tool":{"callID":"c"},"permission":"bash","patterns":["make"]},"unknown":true}
{"results":1}
`)
	got, _ := kiloHears(t, recording, map[string]string{
		"p1": `{"event":"answer","answer":"a1","conversation":"a","request":"p1","answers":[{"picks":[1]}]}`,
	})
	if !strings.Contains(got, `{"event":"answer_result","answer":"a1","how":"gone"}`) {
		t.Errorf("it told floe\n%s", got)
	}
}

// What Kilo Code asks that floe cannot tell in full, or that it takes only from a
// person, is left to the window.
func TestOnlyWhatKiloCodeTellsInFullIsAnswerable(t *testing.T) {
	t.Parallel()
	const patch = `"patch":"--- a\n+++ a\n@@ -1 +1 @@\n-a\n+b"`
	const filediff = `"metadata":{"filepath":"/project/a","filediff":{"file":"/project/a",` + patch + `}}`
	runs := kiloCalls("bash", `{"command":"make","workdir":"/elsewhere"}`)
	asked := func(rest string) string { return kiloAsks("r", rest) }
	question := func(rest string) string {
		return `{"type":"question.asked","properties":{"id":"r","sessionID":"a","questions":[{"question":"Which?","header":"H",` + rest + `}]}}
`
	}
	const option = `"options":[{"label":"A","description":"a"}]`
	// macOS scans each new program for seconds, so all cases share one.
	floe := filepath.Join(t.TempDir(), "floe")
	if err := os.WriteFile(floe, []byte("#!/bin/sh\ncat > \"$SAID\"\necho \"$*\" > \"$SAID.all\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		lines string
		// says is in what floe is told, or "" if it is not answerable.
		says, not string
		env       []string
	}{
		"a command":                      {lines: runs + asked(`"permission":"bash","patterns":["make"],"always":["make *"]`), says: `"text":"$ make\nworkdir: /elsewhere"`},
		"a command that is not known":    {lines: asked(`"permission":"bash","patterns":["make"],"metadata":{"command":"make"}`)},
		"any command from now on":        {lines: runs + asked(`"permission":"bash","patterns":["make"],"always":["*"]`), says: "Allow once", not: "Allow always"},
		"what may not be saved":          {lines: runs + asked(`"permission":"bash","patterns":["make"],"always":["make *"],"approval":{"capabilities":{"always":false,"automatic":true}}`), says: "Allow once", not: "Allow always"},
		"rejecting":                      {lines: runs + asked(`"permission":"bash","patterns":["make"]`), says: "Also turns down everything else this session is asking for"},
		"for an organization":            {lines: runs + asked(`"permission":"bash","patterns":["make"],"approval":{"capabilities":{"always":false,"automatic":false}}`)},
		"for an organization, as marked": {lines: runs + asked(`"permission":"bash","patterns":["make"],"managed":{"revision":3}`)},
		"commands of a skill":            {lines: runs + asked(`"permission":"bash","patterns":["make"],"metadata":{"skillShell":true,"commands":["make"]}`)},
		"to leave the sandbox":           {lines: runs + asked(`"permission":"sandbox_escalation","patterns":["make"],"metadata":{"command":"make","sandboxEscalation":true}`)},
		"a background process": {
			lines: kiloCalls("background_process", `{"action":"start","command":"serve","ready_pattern":"up"}`) + asked(`"permission":"bash","patterns":["serve"]`),
			says:  `"header":"Start background process","text":"$ serve\naction: start\nready_pattern: up"`,
		},
		"a background process again":  {lines: kiloCalls("background_process", `{"action":"restart","id":"b1"}`) + asked(`"permission":"bash","patterns":["serve"],"metadata":{"command":"serve"}`)},
		"a directory for a command":   {lines: runs + asked(`"permission":"external_directory","patterns":["/elsewhere/*"],"always":["/elsewhere/*"]`), says: `- /elsewhere/*\n\nFor $ make\nworkdir: /elsewhere`},
		"a directory for a file":      {lines: kiloCalls("read", `{"filePath":"/etc/hosts"}`) + asked(`"permission":"external_directory","patterns":["/etc/*"]`), says: `- /etc/*\n\nFor read\nfilePath: /etc/hosts`},
		"a directory for something":   {lines: asked(`"permission":"external_directory","patterns":["/etc/*"]`)},
		"an edit":                     {lines: asked(`"permission":"edit","patterns":["a"],"always":["*"],` + filediff), says: `"header":"Edit a","text":"@@ -1 +1 @@\n-a\n+b"`, not: "Allow always"},
		"an edit that is too large":   {lines: asked(`"permission":"edit","patterns":["a"],"metadata":{"filediff":{"file":"/project/a","patch":""}}`)},
		"an edit that makes no sense": {lines: asked(`"permission":"edit","patterns":["a"],"metadata":{"files":[{"type":"add","filePath":1,"patch":2}]}`)},
		"an edit of more than is told": {
			lines: asked(`"permission":"edit","patterns":["a","b"],` + filediff),
		},
		"a patch": {
			lines: asked(`"permission":"edit","patterns":["a","b","c"],"metadata":{"files":[{"type":"move","filePath":"/project/a","movePath":"/project/b",` + patch + `},{"type":"delete","filePath":"/other/c",` + patch + `}]}`),
			says:  `"header":"Edit 2 files","text":"Move a to b\n@@ -1 +1 @@\n-a\n+b\n\nDelete /other/c\n@@`,
		},
		"a patch of a new kind":          {lines: asked(`"permission":"edit","patterns":["a"],"metadata":{"files":[{"type":"link","filePath":"/project/a",` + patch + `}]}`)},
		"a tool":                         {lines: kiloCalls("webfetch", `{"url":"http://x"}`) + asked(`"permission":"webfetch","patterns":["http://x"],"always":["*"],"metadata":{"timeout":5}`), says: `"header":"Call tool webfetch","text":"- http://x\ntimeout: 5\nurl: http://x"`, not: "Allow always"},
		"a tool for another":             {lines: kiloCalls("send_file", `{"path":"a"}`) + asked(`"permission":"read","patterns":["a"]`)},
		"a tool that a program calls":    {lines: kiloCalls("execute", `{"code":"x"}`) + asked(`"permission":"srv_do","patterns":["*"],"metadata":{"mcpInput":{"all":true}}`), says: `"header":"Call tool srv_do","text":"all: true"`},
		"a question":                     {lines: question(option), says: `"free_text":true`},
		"a question without the client":  {lines: question(option), env: []string{"BARE=1"}},
		"a question with a further rule": {lines: question(option + `,"pattern":"^a"`)},
		"an option that does more":       {lines: question(`"options":[{"label":"A","description":"a","deletes":true}]`)},
		"a question without an answer":   {lines: question(`"custom":false,"options":[]`)},
	} {
		t.Run(name, func(t *testing.T) {
			got := string(hosted{
				harness: kiloHarness, side: "server", recording: kiloRecording(t, tc.lines), floe: floe,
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
