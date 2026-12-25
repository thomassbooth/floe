package agentscreen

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

// Program is what a process was started as.
type Program struct {
	Exe  string
	Args []string
	// Agent is FLOE_AGENT from its environment.
	Agent string
}

// Naming is what the user says of programs, by their names.
type Naming struct {
	// Agents are to be taken for coding agents, besides those floe knows, and
	// Others not to be, though floe would.
	Agents, Others []string
}

// Kind says which coding agent a process is, or "". FLOE_AGENT wins
// over the program and what that runs. A program in named.Agents that floe does
// not know goes by its own name.
func Kind(p Program, named Naming) string {
	if kind := strings.TrimSpace(p.Agent); kind != "" {
		return kind
	}
	for _, c := range p.commands() {
		name := strings.TrimPrefix(path.Base(c[0]), "-")
		if slices.Contains(named.Others, name) {
			continue
		}
		if h, ok := harness.OfProgram(c[0], c[1:]...); ok && !slices.Contains(named.Others, h.Name) {
			return h.Name
		}
		if slices.Contains(named.Agents, name) {
			return name
		}
	}
	return ""
}

func rulesOf(kind string) screenRules {
	if rules := agents[kind].screen; rules != nil {
		return *rules
	}
	return genericScreen
}

// Sight is what the screen and title of an agent say.
type Sight struct {
	// State is AgentNone if they do not say.
	State domain.AgentState
	// Sure is false when no rule matched, or one that was never seen to fit the
	// program.
	Sure bool
	// Dialog is the question that the screen shows, if floe can answer those of
	// this kind of agent.
	Dialog *domain.Dialog
}

// Look reads the screen rows and the title of an agent of a kind. One that
// shows a dialog is blocked, also in a window too small for the signs that the
// rules go by.
func Look(kind string, rows []string, title string) Sight {
	s := Sight{}
	s.State, s.Sure = agentState(kind, rows, title)
	if d, ok := DriverFor(kind); ok {
		s.Dialog = d.Read(rows)
	}
	if s.Dialog != nil {
		s.State, s.Sure = domain.AgentBlocked, rulesOf(kind).seen
	}
	return s
}

// AlwaysTells reports whether the rules of a kind say something of every
// screen, so that nobody need watch how it moves.
func AlwaysTells(kind string) bool {
	return rulesOf(kind).otherwise != domain.AgentNone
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
