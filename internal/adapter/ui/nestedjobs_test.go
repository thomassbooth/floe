package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// crew is a session of agents that work for each other, and their jobs.
type crew struct {
	*client
	agents []domain.WindowInfo
	jobs   []domain.Job
}

// nestedJobs has csv export lead api and button, and api, whose task is done, lead
// backfill and migrate. fix login works by itself.
func nestedJobs(t *testing.T, h int) *crew {
	t.Helper()
	c := &crew{client: sidebarlessClient(t, 160, h)}
	add := func(label string, lead int, state domain.AgentState, d time.Duration, subagents ...string) {
		id := len(c.agents) + 1
		w := agentIn(1, "shop", domain.WindowID(id), domain.PaneID(10+id), ago(domain.Agent{Kind: "claude", State: state}, d))
		w.Label = heard.Outside(label)
		if lead > 0 {
			w.Leader = domain.PaneID(10 + lead)
		}
		for _, name := range subagents {
			w.Agent.Subagents = append(w.Agent.Subagents, domain.Subagent{ID: name, Description: heard.Outside(name), State: domain.AgentWorking})
		}
		c.agents = append(c.agents, w)
	}
	add("csv export for reports", 0, domain.AgentWorking, 30*time.Minute)
	add("api", 1, domain.AgentIdle, 2*time.Minute)
	add("backfill", 2, domain.AgentWorking, 2*time.Minute, "read the old report tables")
	add("migrate", 2, domain.AgentIdle, 5*time.Minute)
	add("button", 1, domain.AgentWorking, 3*time.Minute, "find the print dialog")
	add("fix login", 0, domain.AgentWorking, time.Minute)

	at := func(d time.Duration) time.Time { return sidebarNow.Add(-d) }
	task := func(id domain.TaskID, name string, agent int, state domain.TaskState, d time.Duration, after ...domain.TaskID) domain.Task {
		return domain.Task{ID: id, Name: name, Agent: c.party(agent), State: state, Begun: at(d), Since: at(d), After: after, Heard: true}
	}
	c.jobs = []domain.Job{
		{ID: 1, Name: "csv-export", Goal: "x", Leader: c.party(1), Tasks: []domain.Task{
			task(1, "api export endpoint", 2, domain.TaskDone, 6*time.Minute), task(2, "button", 5, domain.TaskWorking, 3*time.Minute),
		}},
		{ID: 2, Name: "endpoint", Goal: "y", Leader: c.party(2), Tasks: []domain.Task{
			task(3, "backfill export data", 3, domain.TaskWorking, 2*time.Minute), task(4, "migrate", 4, domain.TaskWaiting, 5*time.Minute, 3),
		}},
	}
	c.update()
	return c
}

func (c *crew) party(window int) domain.Party {
	w := c.agents[window-1]
	return domain.Party{Pane: w.Pane, Name: w.Label, Session: w.SessionName, Window: w.Window}
}

// update has the server tell of the agents and jobs as they are now.
func (c *crew) update() {
	s := session("shop", "claude")
	first := s.Windows[0]
	s.Windows = nil
	for _, w := range c.agents {
		v := first
		v.ID, v.Pane, v.Name, v.Agent, v.Focused = w.Window, w.Pane, w.Label.ForUser(), w.Agent, w.Label.ForUser() == "fix login"
		s.Windows = append(s.Windows, v)
	}
	c.show(s)
	c.event(domain.AgentsChanged{Agents: slices.Clone(c.agents)})
	c.send(placeTimeoutMsg{n: c.m.placings})
	c.event(domain.JobsChanged{Jobs: c.jobs})
}

func TestALeadWithAJobInsideItsJob(t *testing.T) {
	t.Parallel()
	c := nestedJobs(t, 30)
	c.sidebarIs(
		"",
		"  shop",
		"  • csv export for reports 1/2",
		"  ├ • api export endpoint  0/2",
		"  │ ├ • backfill …port data 2m",
		"  │ │ read the old report tab…",
		"  │ └ ○ migrate ← backfill ex…",
		"  └ • button                3m",
		"    find the print dialog",
		"",
		" ▌• fix login               1m",
	)
	th := c.m.theme
	if cell := c.screen().CellAt(4, 3); cell.Content != workingMarker || any(cell.Style.Fg) != any(th.Accent) {
		t.Errorf("one that waits for its own agents has %q in %v", cell.Content, cell.Style.Fg)
	}
	for _, line := range c.sidebarText() {
		if n := len([]rune(line)); n > sidebarWidth {
			t.Errorf("%q is %d wide", line, n)
		}
	}
}

func TestSubagentsOfThoseThatLead(t *testing.T) {
	t.Parallel()
	c := nestedJobs(t, 40)
	some := []domain.Subagent{
		{ID: "a", Description: heard.Outside("read the docs"), State: domain.AgentWorking},
		{ID: "b", Description: heard.Outside("run the tests"), State: domain.AgentIdle},
		{ID: "c", Description: heard.Outside("which port"), State: domain.AgentBlocked, Since: sidebarNow.Add(-time.Minute)},
	}
	c.agents[0].Agent.Subagents, c.agents[1].Agent.Subagents = some[:1], some
	c.agents[3].Agent.Subagents = some[1:2]
	c.update()
	c.sidebarIs(
		"",
		"  shop",
		"  • csv export for reports 1/2",
		"  │ read the docs",
		"  ├ • api export endpoint  0/2",
		"  │ │ read the docs",
		"  │ │ ✓ run the tests",
		"  │ │ ? which port          1m",
		"  │ ├ • backfill …port data 2m",
		"  │ │ read the old report tab…",
		"  │ └ ○ migrate ← backfill ex…",
		"  │   ✓ run the tests",
		"  └ • button                3m",
		"    find the print dialog",
		"",
		" ▌• fix login               1m",
	)
}

func TestWhyAnAgentInATreeFailedIsUnderItsName(t *testing.T) {
	t.Parallel()
	c := nestedJobs(t, 30)
	c.agents[2].Agent.Failed, c.agents[2].Agent.State, c.agents[2].Agent.Message = true, domain.AgentIdle, heard.Outside("API error 529")
	c.update()
	if text := strings.Join(c.sidebarText(), "\n"); !strings.Contains(text, "\n  │ │   API error 529\n  │ │ read the old") {
		t.Errorf("sidebar:\n%s", text)
	}
}

func TestAnAgentIsNotDoneBeforeItsOwnAgentsAre(t *testing.T) {
	t.Parallel()
	line := func(c *crew) string { return c.lineWith("api") }
	c := nestedJobs(t, 30)
	for name, tc := range map[string]struct {
		change func(*domain.Agent)
		want   string
	}{
		"at rest":                 {func(*domain.Agent) {}, "├ • api"},
		"at rest, seen by nobody": {func(a *domain.Agent) { a.Unseen = true }, "├ • api"},
		"at work":                 {func(a *domain.Agent) { a.State = domain.AgentWorking }, "├ • api"},
		"asking":                  {func(a *domain.Agent) { a.State = domain.AgentBlocked }, "├ ? api"},
		"failed":                  {func(a *domain.Agent) { a.Failed = true }, "├ ✗ api"},
	} {
		c.agents[1].Agent = ago(domain.Agent{Kind: "claude", State: domain.AgentIdle}, time.Minute)
		tc.change(&c.agents[1].Agent)
		c.update()
		if got := line(c); !strings.Contains(got, tc.want) || !strings.Contains(got, "endpoint  0/2") {
			t.Errorf("%s: %q", name, got)
		}
	}

	c = nestedJobs(t, 30)
	for i := range c.jobs[1].Tasks {
		c.jobs[1].Tasks[i].State = domain.TaskDone
	}
	c.update()
	if got := line(c); !strings.Contains(got, "├ ✓ api export endpoint  2/2") {
		t.Errorf("once they are: %q", got)
	}

	// It has yet to plan the tasks of its job.
	c = nestedJobs(t, 30)
	c.jobs[1].Tasks = nil
	c.agents[2].Leader, c.agents[3].Leader = 0, 0
	c.update()
	if got := line(c); !strings.Contains(got, "├ • api") {
		t.Errorf("before it has agents: %q", got)
	}

	// One without a task, opened to help, is not done either.
	c = nestedJobs(t, 30)
	c.jobs[0].Tasks = c.jobs[0].Tasks[1:]
	c.agents[1].Agent.Unseen = true
	c.update()
	if got := line(c); !strings.Contains(got, "• api") || !strings.Contains(got, "0/2") {
		t.Errorf("one without a task: %q", got)
	}
}

func TestATreeIsOverOnceTheJobsInsideItAre(t *testing.T) {
	t.Parallel()
	c := nestedJobs(t, 30)
	c.jobs[0].Tasks[1].State = domain.TaskDone
	c.agents[4].Agent = ago(idle, time.Minute)
	c.update()
	dim := func() bool {
		x := strings.Index(c.lineWith("button"), "button")
		return x > 0 && any(c.screen().CellAt(6, c.rowOf("button")).Style.Fg) == any(c.m.theme.BarDim)
	}
	if dim() {
		t.Error("button is dim while the job inside is open")
	}
	for i := range c.jobs[1].Tasks {
		c.jobs[1].Tasks[i].State = domain.TaskDone
	}
	c.update()
	if !dim() {
		t.Error("button should be dim once all is done")
	}
}

func (c *crew) rowOf(name string) int {
	return slices.IndexFunc(c.sidebarText(), func(l string) bool { return strings.Contains(l, name) })
}

func TestNestedJobsFold(t *testing.T) {
	t.Parallel()
	// Subagents are counted first, from the bottom, then the blank line goes.
	nestedJobs(t, 11).sidebarIs(
		"",
		"  shop",
		"  • csv export for reports 1/2",
		"  ├ • api export endpoint  0/2",
		"  │ ├ • backfill …port data 2m",
		"  │ │ read the old report tab…",
		"  │ └ ○ migrate ← backfill ex…",
		"  └ • button +1             3m",
		"",
		" ▌• fix login               1m",
	)
	nestedJobs(t, 9).sidebarIs(
		"",
		"  shop",
		"  • csv export for reports 1/2",
		"  ├ • api export endpoint  0/2",
		"  │ ├ • backfil…ort data +1 2m",
		"  │ └ ○ migrate ← backfill ex…",
		"  └ • button +1             3m",
		" ▌• fix login               1m",
	)
	c := nestedJobs(t, 9)
	c.agents[1].Agent.Subagents = []domain.Subagent{{ID: "a", State: domain.AgentWorking}, {ID: "b", State: domain.AgentWorking}}
	c.update()
	if got := c.lineWith("api"); !strings.Contains(got, "├ • api expo…endpoint +2 0/2") {
		t.Errorf("one that leads: %q", got)
	}
}

func TestAnAgentTwoLevelsDownIsNeverShownWithoutThoseAboveIt(t *testing.T) {
	t.Parallel()
	for h := 3; h <= 14; h++ {
		c := nestedJobs(t, h)
		c.agents[2].Agent = ago(domain.Agent{Kind: "claude", State: domain.AgentBlocked}, time.Minute)
		c.update()
		lines := c.sidebarText()
		if len(lines) != h-statusBarHeight {
			t.Fatalf("height %d: %d lines", h, len(lines))
		}
		text := strings.Join(lines, "\n")
		if strings.Contains(text, "? backfill") && (!strings.Contains(text, "api export") || !strings.Contains(text, "csv export")) {
			t.Errorf("height %d:\n%s", h, text)
		}
		if h >= 7 && !strings.Contains(text, "? backfill") {
			t.Errorf("height %d leaves out the one that asks:\n%s", h, text)
		}
	}
}

func TestLongNamesTwoLevelsDown(t *testing.T) {
	t.Parallel()
	c := nestedJobs(t, 30)
	long := "a name that goes on for longer than fits"
	c.agents[0].Label = heard.Outside(long)
	for i := range c.jobs {
		for k := range c.jobs[i].Tasks {
			c.jobs[i].Tasks[k].Name = long
		}
	}
	c.update()
	c.sidebarIs(
		"",
		"  shop",
		"  • a name tha…r than fits 1/2",
		"  ├ • a name th… than fits 0/2",
		"  │ ├ • a name th…than fits 2m",
		"  │ │ read the old report tab…",
		"  │ └ ○ a na… fits ← a name t…",
		"  └ • a name tha… than fits 3m",
		"    find the print dialog",
		"",
		" ▌• fix login               1m",
	)
}

func TestClicksOnNestedJobs(t *testing.T) {
	t.Parallel()
	for name, window := range map[string]domain.WindowID{"csv export": 1, "api export": 2, "• backfill": 3, "read the old": 3, "migrate": 4, "button": 5, "print dialog": 5} {
		c := nestedJobs(t, 30)
		n := len(c.backend.applied)
		c.clickRow(c.rowOf(name))
		if got := c.backend.applied[n:]; len(got) != 1 || got[0].(domain.FocusWindow).ID != window {
			t.Errorf("a click on %q did %v", name, got)
		}
	}
}

func TestJobsOfOldThatGoDeeperAreListedWithTheOnesAbove(t *testing.T) {
	t.Parallel()
	c := nestedJobs(t, 30)
	c.agents[5].Leader = c.agents[2].Pane
	c.jobs = append(c.jobs, domain.Job{ID: 3, Leader: c.party(3), Tasks: []domain.Task{
		{ID: 5, Name: "copy rows", Agent: c.party(6), State: domain.TaskWorking, Begun: sidebarNow.Add(-time.Minute)},
	}})
	c.update()
	c.sidebarIs(
		"",
		"  shop",
		"  • csv export for reports 1/2",
		"  ├ • api export endpoint  0/2",
		"  │ ├ • backfill …port data 2m",
		"  │ │ read the old report tab…",
		" ▌│ ├ • copy rows           1m",
		"  │ └ ○ migrate ← backfill ex…",
		"  └ • button                3m",
		"    find the print dialog",
	)
}
