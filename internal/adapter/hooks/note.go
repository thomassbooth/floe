package hooks

import (
	"encoding/json"
	"slices"
	"strconv"
)

// startNote is what an agent in a floe window is told once, when its session starts
// or has lost it. A skill is only read when a task calls for it, so nothing else
// has an agent name its window. It is the same for every agent and window, so none
// has to wait for floe, and prompts have nothing added to them.
const startNote = `You are in a window of floe, a terminal multiplexer. Name it after your task, in one to three short words, and again when the task changes: floe rename-window "fix login". Before you start a server, a watcher, a long build or other agents, or work with parts that could go on side by side, read the skill called floe. Before a wide change, switching branches or committing, see who else works here: floe agent list --json.`

// claudeNote is startNote as a SessionStart hook of Claude Code prints it, which
// most others have taken over.
func claudeNote() []byte {
	type output struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	}
	out, _ := json.Marshal(map[string]output{"hookSpecificOutput": {"SessionStart", startNote}})
	return out
}

// fieldNote is startNote for an agent whose hook prints it in a field of its own.
func fieldNote(field string) []byte {
	out, _ := json.Marshal(map[string]string{field: startNote})
	return out
}

// startsWithoutNote reports whether a session that starts from a source has no
// note yet. One that is resumed or forked brings it along.
func startsWithoutNote(source string) bool {
	return !slices.Contains([]string{"resume", "fork"}, source)
}

// luaNote is startNote as a string of Lua's.
func luaNote() []byte { return []byte(strconv.Quote(startNote)) }

// jsNote is startNote for what runs inside an agent.
func jsNote() []byte {
	text, _ := json.Marshal(startNote)
	return append(append([]byte("\nconst startNote = "), text...), ";\n"...)
}
