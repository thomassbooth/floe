package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func propAgent(r *rand.Rand) domain.Agent {
	a := domain.Agent{
		Kind:   "claude",
		State:  []domain.AgentState{domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked, domain.AgentQuiet}[r.IntN(4)],
		Unseen: r.IntN(3) == 0,
		Since:  sidebarNow.Add(-time.Duration(r.IntN(3000)) * time.Minute),
	}
	if a.State == domain.AgentIdle && r.IntN(3) == 0 {
		a.Failed, a.Message = true, heard.Outside(propName(r, 30))
	}
	if a.State == domain.AgentBlocked {
		a.Message = heard.Outside(propName(r, 30))
	}
	for range max(r.IntN(9)-3, 0) {
		a.Subagents = append(a.Subagents, domain.Subagent{
			Description: heard.Outside(propName(r, 30)), Since: a.Since,
			State:  []domain.AgentState{domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked}[r.IntN(3)],
			Failed: r.IntN(5) == 0,
		})
	}
	return a
}

// propSidebar has agents with random names and states in up to four sessions, the
// first of them on the screen.
func propSidebar(t *testing.T, r *rand.Rand) (c *client, agents []domain.WindowInfo) {
	t.Helper()
	c = sidebarlessClient(t, 100+r.IntN(60), 3+r.IntN(40))
	s := sidebarSession(c.m.width, c.m.height-1)
	s.Windows = nil
	list := domain.SessionsChanged{Current: 1}
	id := 0
	for session := 1; session <= 1+r.IntN(4); session++ {
		name := fmt.Sprint("s", session, propText(r, 10))
		list.Sessions = append(list.Sessions, domain.SessionInfo{ID: domain.SessionID(session), Name: name})
		for w := range r.IntN(6) {
			id++
			// Each begins with a mark of its own, which no cut takes away.
			info := domain.WindowInfo{
				Session: domain.SessionID(session), SessionName: name, Window: domain.WindowID(w + 1), Pane: domain.PaneID(id),
				Label: heard.Outside(fmt.Sprintf("%c%c%s", 'A'+id/10, '0'+id%10, propText(r, 25))), Agent: propAgent(r),
			}
			agents = append(agents, info)
			if session == 1 {
				s.Name = name
				s.Windows = append(s.Windows, domain.WindowView{
					ID: info.Window, Pane: info.Pane, Name: info.Label.ForUser(), Title: "claude", Agent: info.Agent,
					Focused: w == 0, Minimized: w > 0 && r.IntN(3) == 0, Frame: testWindow, Content: testWindow.Inset(1),
				})
			}
		}
	}
	c.event(list)
	c.show(s)
	c.event(domain.AgentsChanged{Agents: agents})
	c.show(s)
	return c, agents
}

// Every agent shows or is counted, those that need the user go last, none shows
// without its session, and a click on a row goes to the agent drawn there.
func TestPropertyTheSidebarAccountsForEveryAgent(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range uint64(200) {
		r := rand.New(rand.NewPCG(seed, 5))
		c, agents := propSidebar(t, r)
		if len(agents) == 0 {
			continue
		}
		n++
		v := c.m.sidebarLayout()
		var text []string
		for _, l := range v.lines {
			text = append(text, ansi.Strip(l))
		}
		all := strings.Join(text, "\n")
		if len(v.lines) != c.m.statusBarRow() {
			fails.add("seed %d: %d lines on a screen of %d", seed, len(v.lines), c.m.height)
		}
		shown, asking, others := 0, 0, 0
		for _, a := range agents {
			mark := a.Label.ForUser()[:2]
			y := slices.IndexFunc(text, func(l string) bool { return strings.Contains(l, " "+mark) })
			if y < 0 {
				// A row that is left can go to another, if that of its session's name does
				// not fit with its own.
				if a.Agent.Attention() && slices.ContainsFunc(text, func(l string) bool { return strings.HasPrefix(l, fmt.Sprint("  s", a.Session)) }) {
					asking++
				}
				continue
			}
			shown++
			if !a.Agent.Attention() && !(a.Session == 1 && a.Window == 1) {
				others++
			}
			if to, ok := v.rows[y]; !ok || to.session != a.Session || to.window != a.Window {
				fails.add("seed %d: %q leads to %+v, not %s", seed, text[y], to, a.Target())
			}
			if heading := slices.IndexFunc(text, func(l string) bool { return strings.HasPrefix(l, fmt.Sprint("  s", a.Session)) }); heading < 0 || heading > y {
				fails.add("seed %d: %q shows without its session:\n%s", seed, text[y], all)
			}
		}
		idle, more := 0, 0
		for _, l := range text {
			var k int
			if _, err := fmt.Sscanf(l, "  ○ %d idle", &k); err == nil {
				idle += k
			}
			if _, err := fmt.Sscanf(l, "  +%d more", &k); err == nil {
				more += k
			}
		}
		if c.m.height > 3 && shown+idle+more != len(agents) {
			fails.add("seed %d: %d shown, %d idle and %d more of %d:\n%s", seed, shown, idle, more, len(agents), all)
		}
		if asking > 0 && others > 0 {
			fails.add("seed %d: %d that need the user are left out for %d that do not:\n%s", seed, asking, others, all)
		}
		for y, l := range text {
			if ansi.StringWidth(l) != sidebarWidth {
				fails.add("seed %d: row %d is %d wide: %q", seed, y, ansi.StringWidth(l), l)
			}
		}
	}
	fails.done(n)
}

// One more row never shows fewer agents.
func TestPropertyATallerSidebarShowsNoFewerAgents(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 6))
		c, agents := propSidebar(t, r)
		if len(agents) == 0 {
			continue
		}
		last, before := 0, ""
		for room := 1; room < 60; room++ {
			n++
			rows := c.m.sidebarRows()
			fitRows(rows, room)
			if high := rowsHigh(rows); high > room {
				fails.add("seed %d: %d rows in %d", seed, high, room)
			}
			shown, now := 0, ""
			for _, row := range rows {
				if row.kind == rowAgent && (row.show > 0 || row.merged) {
					shown++
				}
				now += fmt.Sprint(row.show, " ")
			}
			if shown < last {
				fails.add("seed %d: %d agents in %d rows, and %d in one less: %s and %s", seed, shown, room, last, now, before)
			}
			last, before = shown, now
		}
	}
	fails.done(n)
}
