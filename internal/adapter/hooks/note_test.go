package hooks

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestClaudeIsToldOfFloeOnlyWhenItsSessionStarts(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"startup", "resume", "clear", "compact"} {
		r, err := readClaude([]byte(`{"hook_event_name":"SessionStart","session_id":"s1","source":"` + source + `"}`))
		if err != nil || !strings.HasPrefix(string(r.Context), `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"You are in a window of floe`) {
			t.Errorf("%s: %q, %v", source, r.Context, err)
		}
	}
	for _, input := range []string{
		`{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"Fix it"}`,
		`{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Bash"}`,
		`{"hook_event_name":"Stop","session_id":"s1"}`,
		`{"hook_event_name":"SessionStart","session_id":"s1","agent_id":"a1"}`,
	} {
		if r, err := readClaude([]byte(input)); err != nil || r.Context != nil {
			t.Errorf("%s adds %q, %v", input, r.Context, err)
		}
	}
}

const (
	claudeShape = `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"You are in a window of floe`
	toldHeard   = "You are in a window of floe"
)

func TestAgentsAreToldOfFloeWhenASessionStartsWithoutIt(t *testing.T) {
	t.Parallel()
	start := func(source, more string) string {
		return `{"hook_event_name":"SessionStart","session_id":"s1","cwd":"/src","source":"` + source + `"` + more + `}`
	}
	const prompt, stop = `{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"Fix it"}`, `{"hook_event_name":"Stop","session_id":"s1"}`
	const child = `,"agent_id":"a1","agent_type":"explore"`
	for _, tt := range []struct {
		h     Harness
		shape string
		// told are the inputs that it is told after, and untold others.
		told, untold []string
	}{
		{
			codexHarness(t), claudeShape,
			[]string{start("startup", ""), start("clear", ""), start("compact", "")},
			[]string{start("resume", ""), start("fork", ""), start("startup", child), prompt, stop},
		},
		// What a resume brings back is without the note.
		{
			gemini, claudeShape,
			[]string{start("startup", ""), start("resume", "")},
			[]string{`{"hook_event_name":"BeforeAgent","session_id":"s1","prompt":"Fix it"}`, `{"hook_event_name":"AfterAgent","session_id":"s1"}`},
		},
		// Each replaces the last in its system prompt.
		{
			qwen, claudeShape,
			[]string{start("startup", ""), start("resume", ""), start("clear", ""), start("compact", ""), start("branch", "")},
			[]string{start("startup", child), prompt, stop},
		},
		{
			qoder, claudeShape,
			[]string{start("startup", ""), start("clear", ""), start("new", ""), start("compact", "")},
			[]string{start("resume", ""), start("startup", child), prompt, stop},
		},
		{
			droid, claudeShape,
			[]string{start("startup", ""), start("clear", ""), start("compact", "")},
			[]string{start("resume", ""), start("startup", `,"calling_session_id":"s0"`), start("compact", `,"calling_session_id":"s0"`), prompt, stop},
		},
		{
			kimiHarness, claudeShape,
			[]string{start("startup", "")},
			[]string{start("resume", ""), `{"hook_event_name":"TurnStarted","session_id":"s1","agent_id":"main","prompt":"Fix it"}`, `{"hook_event_name":"SessionEnd","session_id":"s1"}`},
		},
		{
			copilot, `{"additionalContext":"` + toldHeard,
			[]string{start("startup", ""), start("new", "")},
			[]string{start("resume", ""), start("startup", child), prompt, stop, `{"sessionId":"s1","agentName":"explore","agentId":"a1"}`},
		},
		{
			cursor, `{"additional_context":"` + toldHeard,
			[]string{`{"hook_event_name":"sessionStart","conversation_id":"c1","cursor_version":"2026.12.23-045d656"}`},
			[]string{
				`{"hook_event_name":"sessionStart","conversation_id":"c1","cursor_version":"3.2.1"}`,
				`{"hook_event_name":"beforeSubmitPrompt","conversation_id":"c1","cursor_version":"2026.12.23-045d656"}`,
				`{"hook_event_name":"subagentStart","conversation_id":"c1","cursor_version":"2026.12.23-045d656","subagent_id":"a1"}`,
			},
		},
		{
			antigravityHarness, `{"injectSteps":[{"systemMessage":{"systemMessage":"` + toldHeard,
			[]string{`{` + agyLead + `"hookEventName":"SessionStart"}`},
			[]string{`{` + agyChild + `"hookEventName":"SessionStart"}`, `{"conversationId":"c1","hookEventName":"SessionStart"}`, `{` + agyLead + `"hookEventName":"PreInvocation"}`},
		},
	} {
		for _, in := range tt.told {
			r, err := tt.h.Read([]byte(in))
			if err != nil || !strings.HasPrefix(string(r.Context), tt.shape) || !json.Valid(r.Context) {
				t.Errorf("%s, %s: it is told %q, %v", tt.h.Name, in, r.Context, err)
			}
			// floe prints nothing for a hook that has nothing to say.
			if len(r.Observations) == 0 {
				t.Errorf("%s, %s: it says nothing", tt.h.Name, in)
			}
		}
		for _, in := range tt.untold {
			if r, err := tt.h.Read([]byte(in)); err != nil || r.Context != nil {
				t.Errorf("%s, %s: it is told %q, %v", tt.h.Name, in, r.Context, err)
			}
		}
	}
}

func codexHarness(t *testing.T) Harness {
	t.Helper()
	h, ok := HarnessNamed("codex")
	if !ok {
		t.Fatal("no Codex")
	}
	return h
}

// Most agents go by whatever a hook prints, so only the one at the start may.
func TestOnlyTheHookAtTheStartOfASessionPrints(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	floe := filepath.Join(dir, "floe")
	writeScript(t, floe, `cat >/dev/null; echo "told $*"; echo loud >&2; exit 3`)
	mute := filepath.Join(dir, "mute")
	writeScript(t, mute, "exit 3")
	run := func(command, floe string) string {
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = []string{"PATH=/bin:/usr/bin", "FLOE_PANE=1", "FLOE_BIN=" + floe}
		cmd.Stdin = strings.NewReader("{}")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v", command, err)
		}
		return string(out)
	}
	for _, h := range []Harness{gemini, qwen, qoder, droid, kimiHarness, copilot, cursor, antigravityHarness} {
		path := filepath.Join(t.TempDir(), "hooks")
		if _, err := h.Install(path); err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		if h.Name == copilot.Name {
			path = filepath.Join(path, "floe.json")
		}
		commands := installedCommands(t, h, read(t, path))
		if len(commands) < 5 {
			t.Fatalf("%s has only the hooks %v", h.Name, commands)
		}
		starts := 0
		for event, command := range commands {
			// Antigravity takes no output for a mistake.
			want, without := "", ""
			if h.Name == antigravityHarness.Name {
				without = "{}\n"
				if event == "Stop" {
					without = `{"decision":"allow"}` + "\n"
				}
			}
			if got := run(command, mute); got != without {
				t.Errorf("%s on %s prints %q where floe says nothing, want %q", h.Name, event, got, without)
			}
			switch {
			case strings.EqualFold(event, "SessionStart"):
				starts++
				want = "told agent report --hook --kind " + h.Name + "\n"
			case h.Name == antigravityHarness.Name:
				continue // floe itself prints nothing for these
			}
			if got := run(command, floe); got != want {
				t.Errorf("%s on %s prints %q, want %q", h.Name, event, got, want)
			}
		}
		if starts != 1 {
			t.Errorf("%s has %d hooks for the start of a session", h.Name, starts)
		}
	}
}

// installedCommands returns what floe's hooks run, by the event.
func installedCommands(t *testing.T, h Harness, data []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	if h.Name == kimiHarness.Name {
		tables, err := kimiTables(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, table := range tables {
			if command, ours := kimiOurs(table); ours {
				out[table.texts["event"]] = command
			}
		}
		return out
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	events := file["hooks"]
	if h.Name == antigravityHarness.Name {
		events = file[antigravityHook]
	}
	type hook struct{ Command, Bash string }
	var lists map[string][]struct {
		hook
		Hooks []hook
	}
	if err := json.Unmarshal(events, &lists); err != nil {
		t.Fatal(err)
	}
	for event, list := range lists {
		for _, entry := range list {
			for _, h := range slices.Concat([]hook{entry.hook}, entry.Hooks) {
				if h.Command+h.Bash != "" {
					out[event] = h.Command + h.Bash
				}
			}
		}
	}
	return out
}

// The plugins add the note to the system prompt, which is made anew for each
// request and does not show, so it is there once however often they are asked.
func TestOpenCode1AndKiloCodeAreToldOfFloe(t *testing.T) {
	t.Parallel()
	created := func(id, parent string) string {
		return `{"type":"session.created","properties":{"sessionID":"` + id + `","info":{"id":"` + id + `","parentID":"` + parent + `","title":"T","directory":"/src"}}}`
	}
	ask := func(id, system string) string {
		return `{"hook":"experimental.chat.system.transform","input":{"sessionID":"` + id + `"},"output":{"system":["` + system + `"]},"keep":true}`
	}
	lines := []string{
		strings.Replace(created("a", ""), `"parentID":"",`, "", 1), created("k", "a"),
		ask("a", "You are a coding agent"), ask("a", "You are a coding agent"), ask("k", "You explore"),
		ask("a", "You are a title generator. You output ONLY a thread title. Nothing else."),
	}
	recording := filepath.Join(t.TempDir(), "asks.jsonl")
	if err := os.WriteFile(recording, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, h := range []Harness{opencodeHarness, kiloHarness} {
		for _, tt := range []struct {
			args []string
			want []int
		}{{nil, []int{1, 1, 0, 0}}, {[]string{"run"}, []int{0, 0, 0, 0}}} {
			kept := filepath.Join(t.TempDir(), "kept")
			hosted{harness: h, side: "server", recording: recording, env: []string{"KEPT=" + kept}, args: tt.args, silent: false}.run(t)
			var got []int
			for line := range strings.Lines(string(read(t, kept))) {
				got = append(got, strings.Count(line, toldHeard))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s with %q: told %v, want %v", h.Name, tt.args, got, tt.want)
			}
		}
	}
}

func TestMakiIsToldOfFloe(t *testing.T) {
	t.Parallel()
	got := playMaki(t, "hints.lua")
	if len(got) != 2 || !strings.HasPrefix(got[0], "after_instructions system "+toldHeard) || !strings.HasSuffix(got[0], "floe agent list --json.") ||
		got[1] != "without an interface:" {
		t.Errorf("its system prompt gets %q", got)
	}
}
