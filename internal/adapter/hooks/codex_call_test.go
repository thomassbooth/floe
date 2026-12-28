package hooks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Inputs that Codex 0.180.0 gave a hook, trimmed of what floe does not read.
const (
	codexRuns  = `{"session_id":"01a2","cwd":"/tmp","turn_id":"01b3","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"echo hello world"},"tool_use_id":"call_1"}`
	codexAsks  = `{"session_id":"01a2","turn_id":"01b3","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"echo hello world","description":"May I?","sandbox_permissions":"require_escalated"}}`
	codexPatch = `{"session_id":"01a2","turn_id":"01b3","hook_event_name":"PreToolUse","tool_name":"apply_patch","tool_input":{"command":"*** Begin Patch"},"tool_use_id":"call_1"}` // from source
)

func TestCodexCallsThatMayAsk(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, in string
		want     *domain.ToolCall
	}{
		{"command", codexRuns, &domain.ToolCall{ID: "call_1", Action: domain.CallRun, Dir: "/tmp", New: "echo hello world"}},
		{"request", codexAsks, nil},
		{"patch", codexPatch, nil},
		{"no ID", strings.Replace(codexRuns, "call_1", "", 1), nil},
		{"no command", strings.Replace(codexRuns, "echo hello world", "", 1), nil},
		{"too long", strings.Replace(codexRuns, "echo", strings.Repeat("a", maxCallText), 1), nil},
	} {
		in, err := ParseCodexInput([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if got := CodexCall(in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
