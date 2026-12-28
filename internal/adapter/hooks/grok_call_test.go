package hooks

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Inputs that Grok Build 1.0.116 gave a hook, trimmed of what floe does not read.
const (
	grokRuns  = `{"hook_event_name":"PreToolUse","sessionId":"01a2","cwd":"/w","toolName":"run_terminal_command","toolUseId":"call_1","toolInput":{"command":"./mark.sh hi","description":"Make an empty file"},"toolInputTruncated":false}`
	grokAsks  = `{"hook_event_name":"PreToolUse","sessionId":"01a2","cwd":"/w","toolName":"ask_user_question","toolUseId":"call_1","toolInput":{"questions":[{"question":"Which storage should it use?","options":[{"label":"SQLite","description":"One file, no server"},{"label":"Postgres","description":"Needs a server"}],"multi_select":false,"header":"Storage"}]},"toolInputTruncated":false}`
	grokEdits = `{"hook_event_name":"PreToolUse","sessionId":"01a2","cwd":"/w","toolName":"search_replace","toolUseId":"call_1","toolInput":{"file_path":"fox.txt","old_string":"jumps over","new_string":"leaps across"},"toolInputTruncated":false}`
)

func TestGrokCallsThatMayAsk(t *testing.T) {
	t.Parallel()
	with := func(extra string) string {
		return strings.Replace(grokRuns, `"description"`, extra+`,"description"`, 1)
	}
	runs := func(note string) *domain.ToolCall {
		return &domain.ToolCall{ID: "call_1", Action: domain.CallRun, Dir: "/w", New: "./mark.sh hi", Note: note}
	}
	for _, tc := range []struct {
		name, in string
		want     *domain.ToolCall
	}{
		{"command", grokRuns, runs("")},
		{"older name", strings.Replace(grokRuns, "_command", "_cmd", 1), runs("")},
		{"background", with(`"block_until_ms":0`), runs("It runs in the background.")},
		{"waits", with(`"block_until_ms":90000`), runs("Grok waits 1m30s for it, then leaves it running in the background.")},
		{"no wait given", with(`"block_until_ms":null`), runs("")},
		{"unknown argument", with(`"shell":"zsh"`), nil},
		{"another kind of argument", with(`"block_until_ms":"soon"`), nil},
		{"question", grokAsks, &domain.ToolCall{ID: "call_1", Action: domain.CallAsk, Items: []domain.QuestionItem{{
			Header: "Storage", Text: "Which storage should it use?", FreeText: true,
			Options: []domain.QuestionOption{{Label: "SQLite", Description: "One file, no server"}, {Label: "Postgres", Description: "Needs a server"}},
		}}}},
		{"question with a preview", strings.Replace(grokAsks, `"label":"SQLite"`, `"label":"SQLite","preview":"+--+"`, 1), nil},
		{"edit", grokEdits, nil},
		{"over", strings.Replace(grokRuns, "PreToolUse", "PostToolUse", 1), nil},
		{"no ID", strings.Replace(grokRuns, "call_1", "", 1), nil},
		{"cut", strings.Replace(grokRuns, `Truncated":false`, `Truncated":true`, 1), nil},
		{"too long", strings.Replace(grokRuns, "hi", strings.Repeat("a", maxCallText), 1), nil},
	} {
		var in GrokInput
		if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
			t.Fatal(err)
		}
		if got := GrokCall(in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
