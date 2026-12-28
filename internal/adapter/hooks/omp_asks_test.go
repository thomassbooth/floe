package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const ompStarts = `{"on":"session_start","answers":true,"agent":{"kind":"main"}}
{"on":"agent_start"}
`

// ompCall is a tool call that asks, shaped as OMP 19.8.14 was seen to say it.
func ompCall(id, tool, args, prompt string) string {
	return ompStarted(id, tool, args) + ompApproval(id, tool, prompt, `"answerable":true`)
}

func ompStarted(id, tool, args string) string {
	return fmt.Sprintf(`{"on":"tool_execution_start","event":{"type":"tool_execution_start","toolCallId":"c%s","toolName":%q,"args":%s}}
`, id, tool, args)
}

func ompApproval(id, tool, prompt, rest string) string {
	return fmt.Sprintf(`{"on":"tool_approval_requested","event":{"type":"tool_approval_requested","sessionId":"s1","approvalId":%q,"toolName":%q,"toolCallId":"c%[1]s","approvalMode":"always-ask","safetyChecks":false,"prompt":%[3]s,%s}}
`, id, tool, prompt, rest)
}

// ompShell is a command that asks.
func ompShell(id, command string) string {
	return ompCall(id, "bash", fmt.Sprintf(`{"command":%q}`, command), fmt.Sprintf(`{"full":"Allow tool: bash\nCommand: %s","shellCommand":%q,"session":"Approve bash for this session"}`, command, command))
}

const ompPlan = `"type":"plan_review_requested","reviewId":"p","sessionId":"s1","title":"greet","planFilePath":"local://greet-plan.md","planContent":"# Greet\n","options":[{"id":"execute","label":"Approve and execute"},{"id":"compact","label":"Approve and compact context"},{"id":"keep","label":"Approve and keep context","disabled":true},{"id":"refine","label":"Refine plan"},{"id":"save","label":"Save"}]`

// ompFloeLeaves in place of an answer has the first floe end there.
const ompFloeLeaves = "leave"

// ompSays plays lines to OMP's extension and returns what it told floe and what
// OMP was told. Each time a request is asked with its items, floe says the next of
// the answers under it.
func ompSays(t *testing.T, lines string, answers map[string][]string) (said, replies string) {
	t.Helper()
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	floe := "cd '" + dir + "'\nwhile IFS= read -r line; do\nprintf '%s\\n' \"$line\" >> said\ncase \"$line\" in\n"
	for request, all := range answers {
		if len(all) == 1 && all[0] == ompFloeLeaves {
			floe += `*'"request":"` + request + `"'*) [ -e left ] || { echo > left; exit; }` + "\n;;\n"
			continue
		}
		floe += `*'"request":"` + request + `"'*'"answerable":true'*) ` + request + "=$((" + request + " + 1))\n"
		for i, answer := range all {
			floe += fmt.Sprintf("[ $%s -eq %d ] && echo '%s'\n", request, i+1, answer)
		}
		floe += ";;\n"
	}
	floe += "esac\ndone\necho > ended"
	if err := os.Mkdir(file("local"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeScript(t, file("floe"), floe)
	for name, text := range map[string]string{
		"said": "", "replies": "", "script": ompStarts + lines, "local/greet-plan.md": "# Greet\n",
	} {
		if err := os.WriteFile(file(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runExtension(t, ompHarness, file("script"), "FLOE_PANE=1", "FLOE_BIN="+file("floe"), "SAID="+file("said"), "REPLIES="+file("replies"), "ARTIFACTS="+dir)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(file("ended")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("floe still runs after the agent")
		}
	}
	a, _ := os.ReadFile(file("said"))
	b, _ := os.ReadFile(file("replies"))
	return string(a), string(b)
}

// ompAnswer is one from floe.
func ompAnswer(id, request, answer string) string {
	return fmt.Sprintf(`{"event":"answer","answer":%q,"conversation":"s1","request":%q,"answers":[%s]}`, id, request, answer)
}

func TestOMPIsAnsweredByRequest(t *testing.T) {
	t.Parallel()
	said, replies := ompSays(t,
		ompShell("r1", "make a")+`{"results":1}
`+ompShell("r2", "make b")+`{"results":2}
`+
			// Answered in the window before floe's answer for it comes.
			ompShell("r3", "make c")+`{"on":"tool_approval_resolved","event":{"type":"tool_approval_resolved","approvalId":"r3","by":"local"}}
`+ompShell("r4", "make d")+`{"results":3}
`+
			// A review whose plan changes while it is read, and is then sent back.
			`{"on":"plan_review_requested","event":{`+ompPlan+`}}
{"file":"local/greet-plan.md","text":"# Greet twice\n"}
`+ompShell("r5", "make e")+`{"results":5}
`,
		map[string][]string{
			"r1": {ompAnswer("a1", "r1", `{"picks":[1]}`)},
			"r2": {ompAnswer("a2", "r2", `{"picks":[2]}`)},
			"r4": {ompAnswer("a3", "r3", `{"picks":[1]}`)},
			"r5": {ompAnswer("a4", "p", `{"picks":[1]}`)},
			// The first is the plan as it was, the second as it is.
			"p": {"", ompAnswer("a5", "p", `{"text":"Once will do"}`)},
		})
	var results []string
	for line := range strings.Lines(said) {
		if strings.Contains(line, "answer_result") {
			results = append(results, ownIDs.ReplaceAllString(strings.TrimSpace(line), ""))
		}
	}
	if want := []string{
		`{"event":"answer_result","answer":"a1","how":"accepted"}`,
		`{"event":"answer_result","answer":"a2","how":"accepted"}`,
		`{"event":"answer_result","answer":"a3","how":"gone"}`,
		`{"event":"answer_result","answer":"a4","how":"refused","why":"the plan has changed since"}`,
		`{"event":"answer_result","answer":"a5","how":"accepted"}`,
	}; !slices.Equal(results, want) {
		t.Errorf("it told floe\n%s\nof\n%s", strings.Join(results, "\n"), said)
	}
	if want := `["r1","once",true]
["r2","deny",true]
["p","refine",{"feedback":"Once will do"},true]
`; replies != want {
		t.Errorf("OMP was told\n%s\nwant\n%s", replies, want)
	}
	if !strings.Contains(said, `"text":"# Greet twice\n"`) {
		t.Errorf("it did not show the changed plan:\n%s", said)
	}
}

func TestAFloeStartedAgainHearsWhatOMPAsks(t *testing.T) {
	t.Parallel()
	said, _ := ompSays(t, ompShell("r1", "make a")+`{"on":"tool_execution_end","event":{"toolCallId":"other"},"until":"\"text\":\"$ make a\"","times":2}
`, map[string][]string{"r1": {ompFloeLeaves}})
	if n := strings.Count(said, `"text":"$ make a"`); n != 2 {
		t.Errorf("floe was told %d times of what is asked, not once and once again:\n%s", n, said)
	}
}

func TestOnlyWhatOMPAsksInFullIsAnswerable(t *testing.T) {
	t.Parallel()
	const edits = `{"full":"Allow tool: edit\nFile: b.txt","session":"Approve edit for this session"}`
	const eval = `{"full":"Allow tool: eval\nLanguage: javascript (default)\nCode:\n1+1"}`
	bash := func(args string) string {
		return ompCall("r", "bash", args, `{"full":"Allow tool: bash\nCommand: make","shellCommand":"make"}`)
	}
	edit := func(args string) string { return ompCall("r", "edit", args, edits) }
	script := func(text string) string { return edit(fmt.Sprintf(`{"input":%q}`, text)) }
	write := func(content string) string {
		shown := content
		if len(shown) > 2000 {
			shown = shown[:2000] + "[…9ch elided…]"
		}
		full, _ := json.Marshal("Allow tool: write\nPath: a.txt\nContent:\n" + shown)
		return ompCall("r", "write", fmt.Sprintf(`{"path":"a.txt","content":%q}`, content), fmt.Sprintf(`{"full":%s}`, full))
	}
	review := func(from, to string) string {
		return `{"on":"plan_review_requested","event":{` + strings.Replace(ompPlan, from, to, 1) + "}}\n"
	}
	long := strings.Repeat("a long line\n", 300) + "the end"
	for name, tc := range map[string]struct {
		lines string
		// says is in what floe is told, or "" if it is not answerable.
		says, not string
	}{
		"a command":                      {bash(`{"command":"make","timeout":5}`), `"header":"Shell command","text":"$ make\ntimeout: 5"`, "session"},
		"a service":                      {bash(`{"command":"make","name":"web"}`), `"header":"Start the service web"`, ""},
		"a command other than is shown":  {bash(`{"command":"make all"}`), "", ""},
		"a command with what is ignored": {bash(`{"command":"make","cwd":"/tmp"}`), "", ""},
		"a command that is not known":    {ompApproval("r", "bash", `{"full":"","shellCommand":"make"}`, `"answerable":true`), "", ""},
		"a command that is known late": {
			ompApproval("r", "bash", `{"full":"","shellCommand":"make"}`, `"answerable":true`) + ompStarted("r", "bash", `{"command":"make"}`), "$ make", "",
		},
		"two calls by the same ID": {ompStarted("r", "bash", `{"command":"make"}`) + bash(`{"command":"make"}`), "", ""},
		"a call of another tool":   {ompStarted("r", "eval", `{"command":"make"}`) + ompApproval("r", "bash", `{"full":"","shellCommand":"make"}`, `"answerable":true`), "", ""},
		"what a tool runs":         {ompStarted("r", "bash", `{"command":"make"}`) + ompApproval("r", "bash", `{"full":"","shellCommand":"make"}`, `"answerable":true,"parentToolCallId":"x"`), "", ""},
		"what only OMP may ask":    {ompStarted("r", "bash", `{"command":"make"}`) + ompApproval("r", "bash", `{"full":"","shellCommand":"make"}`, `"answerable":false`), "", ""},
		"with a reason":            {ompStarted("r", "bash", `{"command":"make"}`) + ompApproval("r", "bash", `{"full":"","shellCommand":"make"}`, `"answerable":true,"reason":"It is new"`), `Reason: It is new\n\n$ make`, ""},

		"a file":                      {write("one\ntwo"), `"header":"Write a.txt","text":"one\ntwo"`, ""},
		"a long file":                 {write(long), "the end", ""},
		"a file without content":      {write(""), "No content", ""},
		"a file other than is shown":  {ompCall("r", "write", `{"path":"a.txt","content":"x"}`, `{"full":"Path: a.txt\nContent:\ny"}`), "", ""},
		"a file too long to be shown": {write(strings.Repeat("x", 1<<16)), "", ""},

		"a replacement":        {script("@@:open b.txt\n@@:find\nhello\n@@:rep\ngoodbye\n"), `"header":"Edit b.txt","text":"Find:\n  hello\nReplace with:\n  goodbye"`, ""},
		"one of every match":   {script("@@:open b.txt\n@@:find\nhello\n@@:repn\ngoodbye\n"), "Replace every match with:", ""},
		"a removal":            {script("@@:open b.txt\n@@:find\nhello\n@@:rep\n"), "Take it out", ""},
		"an insertion":         {script("@@:open b.txt\n@@:find\nhello\n@@:after\nyou\n"), `Insert after it:\n  you`, ""},
		"an unknown directive": {script("@@:open b.txt\n@@:find\nhello\n@@:swap\ngoodbye\n"), "", ""},
		"nothing to do":        {script("@@:open b.txt\n@@:find\nhello\n"), "", ""},
		"two things to do":     {script("@@:open b.txt\n@@:find\nhello\n@@:rep\nbye\n@@:after\nyou\n"), "", ""},
		"text left out":        {script("@@:open b.txt\n@@:find\nhello\n…\nworld\n@@:rep\ngoodbye\n"), "", ""},
		"an edit by line":      {script("[b.txt#A1]\nSWAP 1.=1:\n+goodbye\n"), "", ""},
		"an edit in words":     {script("# b.txt\nSay goodbye instead\n"), "", ""},
		"a patch":              {script("*** Begin Patch\n*** Update File: b.txt\n@@\n-hello\n+goodbye\n*** End Patch\n"), `-hello\n+goodbye`, ""},
		"an edit by its texts": {edit(`{"path":"b.txt","old_string":"hello","new_string":"goodbye","replace_all":true}`), "Replace every match with:", ""},
		"an edit with more":    {edit(`{"path":"b.txt","old_string":"hello","new_string":"goodbye","fuzzy":true}`), "", ""},
		"a diff":               {edit(`{"path":"b.txt","edits":[{"op":"update","rename":"c.txt","diff":"-hello"}]}`), `Move it to c.txt\n-hello`, ""},
		"an edit of what file": {edit(`{"path":"c.txt","old_string":"hello","new_string":"goodbye"}`), "", ""},

		"another tool": {ompCall("r", "eval", `{"code":"1+1"}`, eval), `Language: javascript (default)\nCode:\n1+1\nArguments:\n  code: 1+1`, ""},

		"a plan":                       {review("", ""), `"text":"# Greet\n","free_text":true,"options":[{"label":"Approve and execute"`, "Save"},
		"what a plan does not offer":   {review("", ""), "Approve and compact context", "keep context"},
		"a plan with a model to pick":  {review(`"options"`, `"tiers":{},"options"`), "with the model picked in its window", ""},
		"a plan that cannot be found":  {review("local://greet-plan.md", "local://other-plan.md"), "", ""},
		"a plan that is nowhere known": {review("local://greet-plan.md", "greet-plan.md"), "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			said, _ := ompSays(t, tc.lines, nil)
			if !strings.Contains(said, `"event":"asked"`) {
				t.Fatalf("it did not say that it asks:\n%s", said)
			}
			if strings.Contains(said, `"answerable":true`) != (tc.says != "") || !strings.Contains(said, tc.says) || (tc.not != "" && strings.Contains(said, tc.not)) {
				t.Errorf("it told floe\n%s", said)
			}
		})
	}
}
