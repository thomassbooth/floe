package hooks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/agent"
)

// What the agents whose hooks run a command have in common.

// quietHook is the command of a hook for an agent of a kind. It is
// ClaudeCommand, but prints nothing at all, for agents that go by the output.
func quietHook(kind string) string {
	return `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind ` + kind + ` >/dev/null 2>&1 || true`
}

// readInput reads a hook's stdin.
func readInput[T any](data []byte) (T, error) {
	var in T
	if err := json.Unmarshal(data, &in); err != nil {
		return in, fmt.Errorf("read the hook's input: %w", err)
	}
	return in, nil
}

// callMark is the same for all that hooks say of one tool call. It is a hash, as
// a call can hold a whole file.
func callMark(tool string, input []byte) string {
	sum := sha256.Sum256(append([]byte(tool+" "), input...))
	return hex.EncodeToString(sum[:8])
}

// callID makes up an ID for a call that has none.
func callID(id, tool string, input []byte) agent.ToolCallID {
	if id == "" {
		id = tool + " " + callMark(tool, input)
	}
	return agent.ToolCallID(id)
}

// below returns a path in the directory that an environment variable names, or
// else in one of the user's home. Neither variable nor home need exist.
func below(getenv func(string) string, variable, home string, path ...string) (string, error) {
	dir := ""
	if variable != "" {
		dir = getenv(variable)
	}
	if dir == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the hooks: %w", err)
		}
		dir = filepath.Join(user, home)
	}
	return filepath.Join(append([]string{dir}, path...)...), nil
}
