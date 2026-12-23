package terminal

import (
	"path"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// screenRows is enough for a permission prompt with its command, few enough
// that an answered question has usually scrolled out of sight.
const screenRows = 15

// procArgs is what a process was started as.
type procArgs struct {
	exe  string
	args []string
	// agent is FLOE_AGENT from its environment.
	agent string
}

// agentKind says which coding agent a process is, or "". FLOE_AGENT wins
// over the program and, for an interpreter, its script.
func agentKind(p procArgs) string {
	if kind := strings.TrimSpace(p.agent); kind != "" {
		return kind
	}
	candidates := []string{p.exe}
	if len(p.args) > 0 {
		candidates = append(candidates, p.args[0])
		if isInterpreter(p.args[0]) || isInterpreter(p.exe) {
			if script, ok := firstOperand(p.args[1:]); ok {
				candidates = append(candidates, script)
			}
		}
	}
	for _, c := range candidates {
		if kind := programKind(c); kind != "" {
			return kind
		}
	}
	return ""
}

func programKind(prog string) string {
	if prog == "" {
		return ""
	}
	// A login shell's name starts with "-", as in "-zsh".
	name := strings.TrimPrefix(path.Base(prog), "-")
	for _, a := range agentPrograms {
		if slices.Contains(a.names, name) {
			return a.kind
		}
		for _, p := range a.paths {
			if strings.Contains(prog, p) {
				return a.kind
			}
		}
	}
	return ""
}

func isInterpreter(prog string) bool {
	if prog == "" {
		return false
	}
	name := strings.TrimPrefix(path.Base(prog), "-")
	return slices.Contains(interpreters, name) || strings.HasPrefix(name, "python")
}

func firstOperand(args []string) (string, bool) {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a, true
		}
	}
	return "", false
}

// agentState reads an agent's state from its screen rows and title. sure is
// false when no rule matched and the state is a default.
func agentState(kind string, rows []string, title string) (state domain.AgentState, sure bool) {
	rules, ok := agentScreens[kind]
	if !ok {
		rules = genericScreen
	}
	lines := screenLines(rows)
	last := ""
	if len(lines) > 0 {
		last = lines[len(lines)-1]
	}
	title = strings.ToLower(title)
	text := func(r region) string {
		switch r {
		case regionLastRow:
			return last
		case regionTitle:
			return title
		}
		return strings.Join(lines, "\n")
	}
	bottom := strings.Join(strings.Fields(text(regionBottom)), " ")
	matchesAny := func(rs []screenRule) bool {
		return slices.ContainsFunc(rs, func(r screenRule) bool { return r.matches(text(r.in), bottom) })
	}
	switch {
	case matchesAny(rules.blocked):
		return domain.AgentBlocked, true
	case matchesAny(rules.working):
		return domain.AgentWorking, true
	case matchesAny(rules.idle):
		return domain.AgentIdle, true
	case rules.otherwise != domain.AgentNone:
		return rules.otherwise, false
	}
	return domain.AgentIdle, false
}

// asks reports whether an agent's screen shows it waiting for an answer.
func asks(kind string, rows []string, title string) bool {
	if read, ok := dialogReaders[kind]; ok && read(rows) != nil {
		return true
	}
	state, _ := agentState(kind, rows, title)
	return state == domain.AgentBlocked
}

// matches takes text one line per row, and bottom, for none, flattened.
func (r screenRule) matches(text, bottom string) bool {
	flat := strings.Join(strings.Fields(text), " ")
	for _, s := range r.all {
		if !strings.Contains(flat, s) {
			return false
		}
	}
	if len(r.any) > 0 && !slices.ContainsFunc(r.any, func(s string) bool { return strings.Contains(flat, s) }) {
		return false
	}
	if slices.ContainsFunc(r.none, func(s string) bool { return strings.Contains(bottom, s) }) {
		return false
	}
	return r.re == nil || r.re.MatchString(text)
}

// rowEdges are spaces, box borders and menu selection marks.
const rowEdges = " \t│┃║|❯›→▶►●○◉◯"

// screenLines returns the last screenRows non-empty rows, trimmed of
// rowEdges and in lower case.
func screenLines(rows []string) []string {
	var out []string
	for i := len(rows) - 1; i >= 0 && len(out) < screenRows; i-- {
		if strings.TrimSpace(rows[i]) == "" {
			continue
		}
		out = append(out, strings.ToLower(strings.Trim(rows[i], rowEdges)))
	}
	slices.Reverse(out)
	return out
}
