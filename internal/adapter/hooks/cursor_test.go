package hooks

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observed"
)

// Shaped as cursor.com/docs/hooks and the code of the CLI's 2026.12.15-99da7c2
// have them. None was captured.
const (
	cursorBase     = `"conversation_id":"c1","generation_id":"g1","session_id":"c1","model":"auto","cursor_version":"2026.12.15-99da7c2","workspace_roots":["/src"],"user_email":null,"transcript_path":null`
	cursorStart    = `{"hook_event_name":"sessionStart","is_background_agent":false,"composer_mode":"agent",` + cursorBase + `}`
	cursorPrompt   = `{"hook_event_name":"beforeSubmitPrompt","prompt":"Survey","attachments":[],` + cursorBase + `}`
	cursorSubagent = `{"hook_event_name":"subagentStart","subagent_id":"k1","subagent_type":"explore","task":"Survey the tests","parent_conversation_id":"c1","tool_call_id":"k1",` + cursorBase + `}`
	cursorSubEnd   = `{"hook_event_name":"subagentStop","subagent_id":"k1","subagent_type":"explore","status":"completed","loop_count":0,` + cursorBase + `}`
	cursorStop     = `{"hook_event_name":"stop","status":"completed","loop_count":0,` + cursorBase + `}`
	cursorEnd      = `{"hook_event_name":"sessionEnd","reason":"user_close","duration_ms":10,"is_background_agent":false,` + cursorBase + `}`
)

func TestWhatCursorSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	stop := func(status string) string { return strings.Replace(cursorStop, "completed", status, 1) }
	for name, c := range map[string]struct{ hooks, want []string }{
		"turns and their ends": {
			[]string{cursorStart, cursorPrompt, cursorStop, cursorPrompt, stop("aborted"), cursorPrompt, stop("error"), cursorPrompt, cursorEnd},
			[]string{"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "idle turn 2", "working turn 3", "failed turn 3", "working turn 4", "exited turn 4"},
		},
		"a prompt queued behind a turn that is cut short": {
			[]string{cursorPrompt, strings.Replace(cursorPrompt, "g1", "g2", 1), stop("aborted")},
			[]string{"working turn 1", "idle turn 1"},
		},
		"a subagent": {
			[]string{cursorPrompt, cursorSubagent, cursorSubEnd, cursorStop},
			[]string{"working turn 1", "working turn 1, Survey the tests working turn 1", "working turn 1, Survey the tests exited turn 1", "idle turn 1, Survey the tests exited turn 1"},
		},
		"a subagent whose end goes unsaid": {
			[]string{cursorPrompt, cursorSubagent, cursorStop},
			[]string{"working turn 1", "working turn 1, Survey the tests working turn 1", "idle turn 1, Survey the tests exited turn 1"},
		},
	} {
		t.Run(name, func(t *testing.T) { wantFollows(t, cursor, c.hooks, c.want...) })
	}
}

// The CLI looks for a subagent's transcript by its subagent_id, as that of a
// conversation, so the parent that a nested one names is a subagent's ID.
func TestACursorSubagentIsUnderTheOneThatStartedIt(t *testing.T) {
	t.Parallel()
	nested := strings.NewReplacer(`"subagent_id":"k1"`, `"subagent_id":"k2"`, `"parent_conversation_id":"c1"`, `"parent_conversation_id":"k1"`,
		"Survey the tests", "Count them").Replace(cursorSubagent)
	l := lifecycle.New()
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for _, in := range []string{cursorPrompt, cursorSubagent, nested} {
		r, err := readCursor([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range r.Observations {
			at = at.Add(time.Second)
			o.At, o.Who.Process, o.Who.Window = at, observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Fatalf("%#v: %v", o, err)
			}
		}
	}
	under := map[string][]string{}
	for _, a := range l.Agents() {
		if !a.Execution.Running() {
			t.Errorf("%q does not run", l.Details(a.ID).About)
		}
		for _, id := range l.Children(a.ID) {
			under[l.Details(a.ID).About] = append(under[l.Details(a.ID).About], l.Details(id).About)
		}
	}
	want := map[string][]string{"": {"Survey the tests", "Count them"}, "Survey the tests": {"Count them"}}
	if !maps.EqualFunc(under, want, slices.Equal) {
		t.Errorf("under each: %q", under)
	}
}

func TestACursorSubagentEndsAsItSays(t *testing.T) {
	t.Parallel()
	for status, want := range map[string]agent.ExitReason{"completed": agent.Finished, "aborted": agent.Stopped, "error": agent.Crashed} {
		r, err := readCursor([]byte(strings.Replace(cursorSubEnd, "completed", status, 1)))
		if err != nil || len(r.Observations) != 1 || r.Observations[0].What != (observed.Ended{Reason: want}) {
			t.Errorf("%s: %+v, %v", status, r.Observations, err)
		}
	}
}

func TestCursorSaysNoMoreThanIsSo(t *testing.T) {
	t.Parallel()
	saysNothing(t, cursor,
		"{}",
		// The editor's, and Grok's, which reads the same file.
		strings.Replace(cursorPrompt, "2026.12.15-99da7c2", "3.2.11", 1),
		`{"hookEventName":"stop","sessionId":"x"}`,
		`{"hook_event_name":"preToolUse","tool_name":"Shell",`+cursorBase+`}`,
	)
	r, err := readCursor([]byte(cursorPrompt))
	if err != nil || r.Dir != "/src" || r.Observations[0].What != (observed.PromptTaken{EndUnsaid: true}) {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestCursorsHooksComeAndGo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path, err := cursor.SettingsPath(func(name string) string {
		if name == "HOME" {
			return os.Getenv(name)
		}
		return "/elsewhere"
	})
	if err != nil || path != filepath.Join(home, ".cursor", "hooks.json") {
		t.Fatalf("they go in %q, %v", path, err)
	}
	checkHookFile(t, cursor, cursorHooks, `{"version": 1, "hooks": {"stop": [{"command": "./mine.sh", "loop_limit": 2}], "afterFileEdit": []}, "more": 1.50}`, "stop")
	checkQuiet(t, cursorHooks.command, "agent report --hook --kind cursor")

	data, err := cursorHooks.add(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Version int
		Hooks   map[string][]map[string]any
	}
	if err := json.Unmarshal(data, &file); err != nil || file.Version != 1 {
		t.Fatalf("%+v, %v", file, err)
	}
	if limit, ok := file.Hooks["stop"][0]["loop_limit"]; !ok || limit != nil {
		t.Errorf("the hook for stop is %v", file.Hooks["stop"][0])
	}
	if _, ok := file.Hooks["sessionStart"][0]["loop_limit"]; ok {
		t.Errorf("the hook for sessionStart is %v", file.Hooks["sessionStart"][0])
	}
}

// Older versions of Cursor put the input after the command.
func TestCursorsCommandReadsAHereDocument(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "floe")
	got := bin + ".got"
	writeScript(t, bin, "cat >"+got)
	cmd := exec.Command("/bin/bash", "-c", cursorHooks.command+" <<'CURSOR_HOOK_EOF'\n{\"a\":1}\nCURSOR_HOOK_EOF")
	cmd.Env = []string{"PATH=/bin:/usr/bin", "FLOE_PANE=1", "FLOE_BIN=" + bin}
	if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatalf("%q, %v", out, err)
	}
	if in := string(read(t, got)); in != "{\"a\":1}\n" {
		t.Errorf("floe got %q", in)
	}
}
