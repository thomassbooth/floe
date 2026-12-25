package terminal

import (
	"path"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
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

// naming is what the user says of programs, by their names.
type naming struct {
	// agents are to be taken for coding agents, besides those floe knows, and
	// others not to be, though floe would.
	agents, others []string
}

// agentKind says which coding agent a process is, or "". FLOE_AGENT wins
// over the program and what that runs. A program in named.agents that floe does
// not know goes by its own name.
func agentKind(p procArgs, named naming) string {
	if kind := strings.TrimSpace(p.agent); kind != "" {
		return kind
	}
	for _, c := range p.commands() {
		name := strings.TrimPrefix(path.Base(c[0]), "-")
		if slices.Contains(named.others, name) {
			continue
		}
		if h, ok := harness.OfProgram(c[0], c[1:]...); ok && !slices.Contains(named.others, h.Name) {
			return h.Name
		}
		if slices.Contains(named.agents, name) {
			return name
		}
	}
	return ""
}

func rulesOf(kind string) screenRules {
	if rules, ok := agentScreens[kind]; ok {
		return rules
	}
	return genericScreen
}

// agentState reads an agent's state from its screen rows and title. sure is
// false when no rule matched, or one that was never seen to fit the program.
func agentState(kind string, rows []string, title string) (state domain.AgentState, sure bool) {
	rules := rulesOf(kind)
	state, matched := rules.read(rows, title)
	return state, matched && rules.seen
}

// read returns what the rules assume when none matched, which is AgentNone if
// they leave that open.
func (rules screenRules) read(rows []string, title string) (state domain.AgentState, matched bool) {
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
		case regionBarred:
			return strings.Join(barredLines(rows), "\n")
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
	}
	return rules.otherwise, false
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

// barredLines are the rows of regionBarred, trimmed as screenLines trims them.
func barredLines(rows []string) []string {
	end := len(rows)
	for end > 0 && strings.TrimSpace(rows[end-1]) == "" {
		end--
	}
	start := end
	for start > 0 && strings.HasPrefix(strings.TrimSpace(rows[start-1]), "┃") {
		start--
	}
	return screenLines(rows[start:end])
}

// rowEdges are spaces, box borders, scroll bars and menu selection marks.
const rowEdges = " \t│┃║|█❯›→▶►●○◉◯"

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
