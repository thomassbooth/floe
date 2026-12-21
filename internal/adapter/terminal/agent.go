package terminal

import (
	"path"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// screenRows is how many of the screen's last non-empty rows agent rules
// look at: enough for a permission prompt with its command, few enough
// that a question already answered has usually scrolled out of sight.
const screenRows = 15

// procArgs is what a process was started as.
type procArgs struct {
	// exe is the path of the program the process runs, if known.
	exe string
	// args are its arguments, the program's name first.
	args []string
	// agent is the value of FLOE_AGENT in its environment, if known.
	agent string
}

// agentKind says which coding agent a process is, or "" for none floe
// knows. FLOE_AGENT wins; otherwise the program and, for an interpreter,
// the script it runs are looked up in agentPrograms.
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

// programKind looks a program's path or name up in agentPrograms.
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

// firstOperand returns the first argument that is not an option, which for
// an interpreter is the script it runs.
func firstOperand(args []string) (string, bool) {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a, true
		}
	}
	return "", false
}

// agentState tells from what a pane shows what the agent of kind in it is
// doing. rows are the screen's rows, top to bottom; title is the title the
// program set. sure is false when no rule matched and the state is only
// what the agent is taken to be doing for want of a sign.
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

// matches reports whether the rule matches text, one line per row. bottom
// is the screen's bottom rows run together, for none.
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

// rowEdges are trimmed from both ends of each row: spaces, box borders, and
// the marks agents put by the selected choice of a menu.
const rowEdges = " \t│┃║|❯›→▶►●○◉◯"

// screenLines readies the screen's rows for the rules: the last screenRows
// that hold anything, trimmed of rowEdges and in lower case.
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
