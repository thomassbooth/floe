package hooks

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// reportCommand is what the hooks of a harness that runs them in its own
// process run, as ClaudeCommand is.
func reportCommand(kind string) string {
	return strings.Replace(ClaudeCommand, "--kind "+harness.Claude, "--kind "+kind, 1)
}

// homePath is a path below base, or below dir in the user's home if that is "".
func homePath(base, dir string, below ...string) (string, error) {
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, dir)
	}
	return filepath.Join(append([]string{base}, below...)...), nil
}

// told collects what a hook says, all of it in one turn of one agent.
type told struct {
	who  lifecycle.Origin
	turn string
	out  []lifecycle.Observation
}

func (t *told) say(what lifecycle.Claim) {
	t.out = append(t.out, lifecycle.Observation{Who: t.who, Turn: t.turn, What: what})
}

// sayAs is about another agent, whose turn is not known.
func (t *told) sayAs(who lifecycle.Origin, what lifecycle.Claim) {
	t.out = append(t.out, lifecycle.Observation{Who: who, What: what})
}

// childOver ends the agent if it is a subagent, whose work is over.
func (t *told) childOver(why agent.ExitReason) {
	if t.who.Child != "" {
		t.say(lifecycle.Ended{Reason: why})
	}
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// RunByAnother reports whether the process with these arguments is another
// harness than the one its hook is for. Some run Claude Code's hooks as their
// own, whose input is then not what it seems.
func RunByAnother(name string, args []string) bool {
	for i, arg := range args {
		if i > 1 || i == 1 && strings.HasPrefix(arg, "-") {
			break
		}
		if h, ok := harness.OfProgram(arg); ok {
			return h.Name != name
		}
	}
	return false
}
