package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// crewDay is the mockups' day: csv export has given three jobs, one of them to
// an agent in another session, beside agents that have none.
func crewDay(t *testing.T, w, h int) (*client, []domain.Job) {
	t.Helper()
	agent := func(session int, name string, window int, label string, state domain.AgentState, d time.Duration) domain.WindowInfo {
		w := agentIn(domain.SessionID(session), name, domain.WindowID(window), domain.PaneID(session*10+window),
			ago(domain.Agent{Kind: "claude", State: state}, d))
		w.Label = label
		return w
	}
	list := []domain.WindowInfo{
		agent(1, "shop", 1, "csv export", domain.AgentWorking, 30*time.Minute),
		agent(1, "shop", 2, "server", domain.AgentIdle, time.Minute),
		agent(1, "shop", 3, "web", domain.AgentWorking, time.Minute),
		agent(1, "shop", 4, "fix login", domain.AgentWorking, 8*time.Minute),
		agent(2, "review", 1, "reviewer", domain.AgentIdle, 40*time.Minute),
	}
	for _, i := range []int{1, 2, 4} {
		list[i].Leader = list[0].Pane
	}
	list[0].Agent.Subagents = []domain.Subagent{{ID: "a", Description: "read old exports", State: domain.AgentWorking}}
	list[2].Agent.Subagents = []domain.Subagent{
		{ID: "b", Description: "find the toolbar", State: domain.AgentWorking},
		{ID: "c", Description: "find the icons", State: domain.AgentWorking},
	}
	c := sidebarlessClient(t, w, h)
	c.m.sessions = domain.SessionsChanged{Current: 1, Sessions: []domain.SessionInfo{{ID: 1, Name: "shop"}, {ID: 2, Name: "review"}}}
	s := session("shop", "claude")
	first := s.Windows[0]
	s.Windows = nil
	for i, w := range list[:4] {
		v := first
		v.ID, v.Pane, v.Name, v.Agent, v.Focused = w.Window, w.Pane, w.Label, w.Agent, i == 0
		s.Windows = append(s.Windows, v)
	}
	c.show(s)
	c.event(domain.AgentsChanged{Agents: list})
	c.send(placeTimeoutMsg{n: c.m.placings})
	party := func(i int) domain.Party {
		return domain.Party{Pane: list[i].Pane, Name: list[i].Label, Session: list[i].SessionName, Window: list[i].Window}
	}
	at := func(d time.Duration) time.Time { return sidebarNow.Add(-d) }
	jobs := []domain.Job{
		{ID: 1, Name: "api", Task: "Add the export endpoint.", Giver: party(0), Agent: party(1), State: domain.JobDone, Given: at(25 * time.Minute), Begun: at(21 * time.Minute), Since: at(time.Minute), Report: "GET /export streams CSV.", Heard: true},
		{ID: 2, Name: "button", Task: "Add the export button.", Giver: party(0), Agent: party(2), After: []domain.JobID{1}, State: domain.JobWorking, Given: at(25 * time.Minute), Begun: at(time.Minute), Since: at(time.Minute)},
		{ID: 3, Name: "review", Task: "Review both.", Giver: party(0), Agent: party(4), After: []domain.JobID{2}, State: domain.JobWaiting, Given: at(25 * time.Minute), Since: at(25 * time.Minute)},
	}
	c.event(domain.JobsChanged{Jobs: jobs})
	return c, jobs
}

func (c *client) event(ev domain.Event) {
	c.t.Helper()
	c.send(eventMsg{from: c.backend, event: ev})
}

func (c *client) sidebarIs(lines ...string) {
	c.t.Helper()
	got := strings.TrimRight(strings.Join(c.sidebarText(), "\n"), "\n")
	if want := strings.Join(lines, "\n"); got != want {
		c.t.Errorf("sidebar:\n%s\nwant:\n%s", got, want)
	}
}

func TestTheSidebarPutsHelpersUnderWhoGaveThemJobs(t *testing.T) {
	c, jobs := crewDay(t, 160, 30)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export          1 of 3",
		"  │   read old exports",
		"  ├ ✓ api                   1m",
		"  ├ • button                1m",
		"  │     find the toolbar",
		"  │     find the icons",
		"  └ ○ review          ← button",
		"",
		"  • fix login               8m",
	)

	jobs[1].State, jobs[1].Report, jobs[1].Since = domain.JobStuck, "Which toolbar?", sidebarNow.Add(-4*time.Minute)
	c.event(domain.JobsChanged{Jobs: jobs})
	if y := c.lineWith("button "); !strings.Contains(y, "├ ! button                4m") {
		t.Errorf("a stuck helper shows as %q", y)
	}
	if bar := c.bar(); !strings.Contains(bar, "1 stuck") {
		t.Errorf("the bar should count the stuck: %q", bar)
	}

	// Once all of it is done they still belong together, until a window closes.
	for i := range jobs {
		jobs[i].State, jobs[i].Heard, jobs[i].Since = domain.JobDone, true, sidebarNow.Add(-2*time.Minute)
	}
	c.event(domain.JobsChanged{Jobs: jobs})
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export          3 of 3",
		"  │   read old exports",
		"  ├ ✓ api                   2m",
		"  ├ • web                   1m",
		"  │     find the toolbar",
		"  │     find the icons",
		"  └ ✓ review                2m",
		"",
		"  • fix login               8m",
	)
	jobs[2].Agent.Pane = 0
	list := slices.DeleteFunc(slices.Clone(c.m.agents), func(w domain.WindowInfo) bool { return w.Label == "reviewer" })
	c.event(domain.JobsChanged{Jobs: jobs})
	c.event(domain.AgentsChanged{Agents: list})
	if y := c.lineWith("web "); !strings.Contains(y, "└ • web") {
		t.Errorf("the one whose window closed should be gone, not leave %q last", y)
	}
}

func TestAJobThatWaitsForSeveral(t *testing.T) {
	c, jobs := crewDay(t, 160, 40)
	jobs[0].State = domain.JobWorking
	jobs[2].After = []domain.JobID{1, 2}
	c.event(domain.JobsChanged{Jobs: jobs})
	if y := c.lineWith("review "); !strings.Contains(y, "└ ○ review          ← api +1") {
		t.Errorf("the sidebar has %q", y)
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if text := c.text(); !strings.Contains(text, "after api and button") {
		t.Errorf("the list should name both:\n%s", text)
	}
	c.key(tea.Key{Code: tea.KeyEscape})
	// Those that are done are nothing to wait for.
	jobs[0].State = domain.JobDone
	c.event(domain.JobsChanged{Jobs: jobs})
	if y := c.lineWith("review "); !strings.Contains(y, "← button") || strings.Contains(y, "+1") {
		t.Errorf("the sidebar has %q", y)
	}
	jobs[0].State, jobs[0].Name = domain.JobWorking, "a very long name of a job"
	c.event(domain.JobsChanged{Jobs: jobs})
	if y := c.lineWith("review "); !strings.Contains(y, "… +1") {
		t.Errorf("a long name should leave room for the rest: %q", y)
	}
}

func TestAnAgentIsUnderItsLeader(t *testing.T) {
	c, jobs := crewDay(t, 160, 30)
	c.event(domain.JobsChanged{})
	list := slices.Clone(c.m.agents)
	want := []string{
		"",
		"  shop",
		" ▌• csv export             30m",
		"  │   read old exports",
		"  ├ ○ server                1m",
		"  ├ • web                   1m",
		"  │     find the toolbar",
		"  │     find the icons",
		"  └ ○ reviewer             40m",
		"",
		"  • fix login               8m",
	}
	c.sidebarIs(want...)
	// It stays there while the others are given jobs.
	c.event(domain.JobsChanged{Jobs: jobs[:1]})
	if y := c.lineWith("reviewer"); !strings.Contains(y, "└ ○ reviewer") {
		t.Errorf("one without a job yet shows as %q", y)
	}
	// Two that work for each other are not lost.
	list[0].Leader = 12
	c.event(domain.JobsChanged{})
	c.event(domain.AgentsChanged{Agents: list})
	for _, name := range []string{"csv export", "server", "web", "reviewer"} {
		if n := strings.Count(strings.Join(c.sidebarText(), "\n"), name); n != 1 {
			t.Errorf("%s is listed %d times:\n%s", name, n, strings.Join(c.sidebarText(), "\n"))
		}
	}
}

func TestTwoLeadersEachHaveTheirOwnAgents(t *testing.T) {
	c, _ := crewDay(t, 160, 30)
	c.event(domain.JobsChanged{})
	list := slices.Clone(c.m.agents)
	list[2].Leader, list[4].Leader = 0, 13
	c.event(domain.AgentsChanged{Agents: list})
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             30m",
		"  │   read old exports",
		"  └ ○ server                1m",
		"",
		"  • web                     1m",
		"  │   find the toolbar",
		"  │   find the icons",
		"  └ ○ reviewer             40m",
		"",
		"  • fix login               8m",
	)
}

func TestATreeOfJobsFitsALowTerminal(t *testing.T) {
	c, _ := crewDay(t, 120, 9)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export          1 of 3",
		"  │   read old exports",
		"  ├ ✓ api                   1m",
		"  ├ • button +2             1m",
		"  └ ○ review          ← button",
		"  • fix login               8m",
	)
}

func TestAClickOnAHelperGoesToItsSession(t *testing.T) {
	c, _ := crewDay(t, 160, 30)
	c.clickRow(8)
	want := domain.ShowWindow{Session: 2, Window: 1}
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

func TestATreeKeepsTheNameOfALeadThatIsGone(t *testing.T) {
	c, jobs := crewDay(t, 160, 30)
	for i := range jobs {
		jobs[i].Giver.Pane = 0
		jobs[i].Giver.Name = "old lead"
	}
	c.event(domain.JobsChanged{Jobs: jobs})
	text := strings.Join(c.sidebarText(), "\n")
	if !strings.Contains(text, "    old lead            1 of 3\n  ├ ✓ api") {
		t.Fatalf("the jobs should stay under who gave them:\n%s", text)
	}
}

func TestLongNamesInATreeOfJobs(t *testing.T) {
	c, jobs := crewDay(t, 160, 30)
	jobs[0].Name = "refund emails for every customer"
	jobs[1].Name = "a very long job name"
	c.event(domain.JobsChanged{Jobs: jobs})
	text := strings.Join(c.sidebarText(), "\n")
	for _, want := range []string{"├ ✓ refund ema…y customer 1m", "├ • a very long job name  1m", "└ ○ review ← a very long jo…"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
}

func TestTheJobsTab(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {120, 24}, {80, 24}, {50, 14}, {30, 8}, {12, 4}, {8, 1}} {
		c, jobs := crewDay(t, size[0], size[1])
		jobs[1].State, jobs[1].Report, jobs[1].Since = domain.JobStuck, "Which toolbar does the button go in?", sidebarNow.Add(-4*time.Minute)
		c.event(domain.JobsChanged{Jobs: jobs})
		c.prefix('w')
		c.key(tea.Key{Code: tea.KeyTab})
		o, ok := c.m.overlay.(*jobList)
		if !ok {
			t.Fatalf("tab should show the jobs, not %T", c.m.overlay)
		}
		v := o.layout(c.m)
		if v.box.W > size[0] || v.box.H > size[1] || v.box.X < 0 || v.box.Y < 0 {
			t.Errorf("%v: the list is at %v", size, v.box)
		}
		if o.selected.id != 2 {
			t.Errorf("the stuck job should be selected, not %d", o.selected.id)
		}
		text := c.text()
		if !strings.Contains(text, "!") {
			t.Errorf("%v: the stuck job should show:\n%s", size, text)
		}
		if size[0] >= 50 && (!strings.Contains(text, "stuck, 4m") || !strings.Contains(text, "esc close")) {
			t.Errorf("%v:\n%s", size, text)
		}
		if size[0] >= 120 {
			for _, want := range []string{"Agents   Jobs", "1 of 3 done", "took 20m", "after button", "web is stuck",
				"Which toolbar does the button go in?", "Its job: Add the export button.", "review waits until this is done.",
				"csv export gave this job.", "enter reply to web"} {
				if !strings.Contains(text, want) {
					t.Errorf("%v: no %q:\n%s", size, want, text)
				}
			}
		}
		c.key(tea.Key{Code: tea.KeyTab})
		if _, ok := c.m.overlay.(*agentList); !ok {
			t.Fatal("tab should go back to the agents")
		}
	}
}

func TestAHelperIsNamedAfterItsJob(t *testing.T) {
	c, jobs := crewDay(t, 160, 40)
	jobs[0].Name, jobs[1].Name, jobs[2].Name = "server", "Web", "reviewer"
	c.event(domain.JobsChanged{Jobs: jobs})
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export          1 of 3",
		"  │   read old exports",
		"  ├ ✓ server                1m",
		"  ├ • Web                   1m",
		"  │     find the toolbar",
		"  │     find the icons",
		"  └ ○ reviewer           ← Web",
		"",
		"  • fix login               8m",
	)
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	o := c.m.overlay.(*jobList)
	entries := func() []string {
		var out []string
		for i, j := range c.m.allJobs() {
			out = append(out, strings.Join(strings.Fields(ansi.Strip(c.m.jobEntry(j, i == o.index(c.m.allJobs()), 40, false)[0].text)), " "))
		}
		return out
	}
	if got, want := entries(), []string{"✓ server", "• Web", "○ reviewer"}; !slices.Equal(got, want) {
		t.Errorf("the jobs tab has %q, want %q", got, want)
	}
	jobs[0].Name = "api"
	c.event(domain.JobsChanged{Jobs: jobs})
	if got := entries()[0]; got != "✓ api server" {
		t.Errorf("a job with a name of its own shows as %q", got)
	}
}

func TestAJobsQuestionIsAnsweredFromTheJobsTab(t *testing.T) {
	c, _ := crewDay(t, 160, 40)
	now := sidebarNow
	c.m.now = func() time.Time { return now }
	list := slices.Clone(c.m.agents)
	list[2].Agent = domain.Agent{Kind: "claude", State: domain.AgentBlocked, Since: now.Add(-15 * time.Minute), Message: "Run npm install?",
		Question: &domain.Question{ID: "q1", Kind: domain.QuestionPermission, Items: []domain.QuestionItem{{Text: "npm install", Options: []domain.QuestionOption{{Label: "Yes"}, {Label: "No"}}}}}}
	c.event(domain.AgentsChanged{Agents: list})
	c.change(func(s *domain.Snapshot) { s.Windows[2].Agent = list[2].Agent })
	if y := c.lineWith("├ ? button "); !strings.Contains(y, "15m") {
		t.Errorf("a helper that asks shows as %q", y)
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	text := c.text()
	for _, want := range []string{"needs you, 15m", "web is waiting for you", "npm install", "Its job: Add the export button.", "1-2 answer"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	now = now.Add(time.Second)
	c.key(tea.Key{Code: '1', Text: "1"})
	if got := c.answers(); len(got) != 1 || got[0].Pane != 13 || got[0].Question != "q1" {
		t.Fatalf("answered %v", got)
	}
}

func TestWithoutJobsThereIsNoJobsTab(t *testing.T) {
	c := newClient(t)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 1, 1, working)}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if _, ok := c.m.overlay.(*agentList); !ok || strings.Contains(c.text(), "Jobs") {
		t.Fatalf("there are no jobs to show:\n%s", c.text())
	}
}

func TestTheColorsOfATreeOfJobs(t *testing.T) {
	c, jobs := crewDay(t, 160, 30)
	jobs[1].State = domain.JobStuck
	c.event(domain.JobsChanged{Jobs: jobs})
	th := c.m.theme
	canvas := c.screen()
	for _, want := range []struct {
		x, y int
		char string
		fg   any
	}{
		{2, 5, "├", th.BarDim}, {4, 5, "!", th.Error}, {6, 5, "b", th.Error},
		{6, 4, "a", th.SidebarFg}, {4, 8, "○", th.BarDim}, {6, 8, "r", th.BarDim},
	} {
		if cell := canvas.CellAt(want.x, want.y); cell.Content != want.char || any(cell.Style.Fg) != want.fg {
			t.Errorf("%d, %d is %q in %v, want %q in %v", want.x, want.y, cell.Content, cell.Style.Fg, want.char, want.fg)
		}
	}
}
