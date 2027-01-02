package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// taskDay is the mockups' day: csv export has given three tasks, one of them to
// an agent in another session, beside agents that have none.
func taskDay(t *testing.T, w, h int) (*client, []domain.Task) {
	t.Helper()
	agent := func(session int, name string, window int, label string, state domain.AgentState, d time.Duration) domain.WindowInfo {
		w := agentIn(domain.SessionID(session), name, domain.WindowID(window), domain.PaneID(session*10+window),
			ago(domain.Agent{Kind: "claude", State: state}, d))
		w.Label = heard.Outside(label)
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
	list[0].Agent.Subagents = []domain.Subagent{{ID: "a", Description: heard.Outside("read old exports"), State: domain.AgentWorking}}
	list[2].Agent.Subagents = []domain.Subagent{
		{ID: "b", Description: heard.Outside("find the toolbar"), State: domain.AgentWorking},
		{ID: "c", Description: heard.Outside("find the icons"), State: domain.AgentWorking},
	}
	c := sidebarlessClient(t, w, h)
	c.m.sessions = domain.SessionsChanged{Current: 1, Sessions: []domain.SessionInfo{{ID: 1, Name: "shop"}, {ID: 2, Name: "review"}}}
	s := session("shop", "claude")
	first := s.Windows[0]
	s.Windows = nil
	for i, w := range list[:4] {
		v := first
		v.ID, v.Pane, v.Name, v.Agent, v.Focused = w.Window, w.Pane, w.Label.ForUser(), w.Agent, i == 0
		s.Windows = append(s.Windows, v)
	}
	c.show(s)
	c.event(domain.AgentsChanged{Agents: list})
	c.send(placeTimeoutMsg{n: c.m.placings})
	party := func(i int) domain.Party {
		return domain.Party{Pane: list[i].Pane, Name: list[i].Label, Session: list[i].SessionName, Window: list[i].Window}
	}
	at := func(d time.Duration) time.Time { return sidebarNow.Add(-d) }
	tasks := []domain.Task{
		{ID: 1, Name: "api", Prompt: "Add the export endpoint.", Agent: party(1), State: domain.TaskDone, Given: at(25 * time.Minute), Begun: at(21 * time.Minute), Since: at(time.Minute), Report: heard.Outside("GET /export streams CSV."), Heard: true},
		{ID: 2, Name: "button", Prompt: "Add the export button.", Agent: party(2), After: []domain.TaskID{1}, State: domain.TaskWorking, Given: at(25 * time.Minute), Begun: at(time.Minute), Since: at(time.Minute)},
		{ID: 3, Name: "review", Prompt: "Review both.", Agent: party(4), After: []domain.TaskID{2}, State: domain.TaskWaiting, Given: at(25 * time.Minute), Since: at(25 * time.Minute)},
	}
	c.tasks(tasks)
	return c, tasks
}

// tasks has the server tell of a job of csv export's with these tasks.
func (c *client) tasks(tasks []domain.Task) {
	c.t.Helper()
	c.event(domain.JobsChanged{Jobs: []domain.Job{{ID: 1, Leader: domain.Party{Pane: 11, Name: heard.Outside("csv export"), Session: "shop", Window: 1}, Tasks: tasks}}})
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

func TestTheSidebarPutsHelpersUnderWhoGaveThemTasks(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 30)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             1/3",
		"  │ read old exports",
		"  ├ ✓ api                   1m",
		"  ├ • button                1m",
		"  │ find the toolbar",
		"  │ find the icons",
		"  └ ○ review          ← button",
		"",
		"  • fix login               8m",
	)

	tasks[1].State, tasks[1].Report, tasks[1].Since = domain.TaskStuck, heard.Outside("Which toolbar?"), sidebarNow.Add(-4*time.Minute)
	c.tasks(tasks)
	if y := c.lineWith("button "); !strings.Contains(y, "├ ! button                4m") {
		t.Errorf("a stuck helper shows as %q", y)
	}
	if bar := c.bar(); !strings.Contains(bar, "1 stuck") {
		t.Errorf("the bar should count the stuck: %q", bar)
	}

	// Once all of it is done they still belong together, until a window closes.
	for i := range tasks {
		tasks[i].State, tasks[i].Heard, tasks[i].Since = domain.TaskDone, true, sidebarNow.Add(-2*time.Minute)
	}
	c.tasks(tasks)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             3/3",
		"  │ read old exports",
		"  ├ ✓ api                   2m",
		"  ├ • web                   1m",
		"  │ find the toolbar",
		"  │ find the icons",
		"  └ ✓ review                2m",
		"",
		"  • fix login               8m",
	)
	tasks[2].Agent.Pane = 0
	list := slices.DeleteFunc(slices.Clone(c.m.agents), func(w domain.WindowInfo) bool { return w.Label.ForUser() == "reviewer" })
	c.tasks(tasks)
	c.event(domain.AgentsChanged{Agents: list})
	if y := c.lineWith("web "); !strings.Contains(y, "└ • web") {
		t.Errorf("the one whose window closed should be gone, not leave %q last", y)
	}
}

func TestATreeGoesOnceItsLeadIsGoneAndItsTasksStopped(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 30)
	for i := range tasks {
		tasks[i].State, tasks[i].Heard = domain.TaskStopped, false
	}
	c.event(domain.JobsChanged{Jobs: []domain.Job{{ID: 1, Leader: domain.Party{Name: heard.Outside("old lead")}, Tasks: tasks}}})
	text := strings.Join(c.sidebarText(), "\n")
	if strings.Contains(text, "old lead") || !strings.Contains(text, "server") {
		t.Fatalf("only the agents should be left:\n%s", text)
	}
}

func TestADoneTaskWithoutAWindowHasNoRow(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	closeReviewer := func() {
		c.event(domain.AgentsChanged{Agents: slices.DeleteFunc(slices.Clone(c.m.agents), func(w domain.WindowInfo) bool { return w.Label.ForUser() == "reviewer" })})
	}
	closeReviewer()
	// One that is not done keeps its row, whatever became of its window.
	for _, state := range []domain.TaskState{domain.TaskWaiting, domain.TaskWorking, domain.TaskChecking, domain.TaskStuck, domain.TaskStopped} {
		tasks[2].State = state
		c.tasks(tasks)
		if y := c.lineWith(" review "); !strings.Contains(y, "└ ") {
			t.Errorf("a task that is %v should be last in the tree, not %q:\n%s", state, y, strings.Join(c.sidebarText(), "\n"))
		}
	}

	tasks[2].State, tasks[2].Heard = domain.TaskDone, true
	c.tasks(tasks)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             2/3",
		"  │ read old exports",
		"  ├ ✓ api                   1m",
		"  └ • button                1m",
		"    find the toolbar",
		"    find the icons",
		"",
		"  • fix login               8m",
	)

	// The Jobs tab forgets nothing.
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if text := c.text(); !strings.Contains(text, "2 of 3 done") || !strings.Contains(text, "✓ review") {
		t.Errorf("the Jobs tab should still have the task:\n%s", text)
	}
}

func TestATaskThatWaitsForSeveral(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	tasks[0].State = domain.TaskWorking
	tasks[2].After = []domain.TaskID{1, 2}
	c.tasks(tasks)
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
	tasks[0].State = domain.TaskDone
	c.tasks(tasks)
	if y := c.lineWith("review "); !strings.Contains(y, "← button") || strings.Contains(y, "+1") {
		t.Errorf("the sidebar has %q", y)
	}
	tasks[0].State, tasks[0].Name = domain.TaskWorking, "a very long name of a task"
	c.tasks(tasks)
	if y := c.lineWith("review "); !strings.Contains(y, "… +1") {
		t.Errorf("a long name should leave room for the rest: %q", y)
	}
}

func TestAnAgentIsUnderItsLeader(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 30)
	c.event(domain.JobsChanged{})
	list := slices.Clone(c.m.agents)
	want := []string{
		"",
		"  shop",
		" ▌• csv export             30m",
		"  │ read old exports",
		"  ├ ○ server                1m",
		"  ├ • web                   1m",
		"  │ find the toolbar",
		"  │ find the icons",
		"  └ ○ reviewer             40m",
		"",
		"  • fix login               8m",
	}
	c.sidebarIs(want...)
	// It stays there while the others are given tasks.
	c.tasks(tasks[:1])
	if y := c.lineWith("reviewer"); !strings.Contains(y, "└ ○ reviewer") {
		t.Errorf("one without a task yet shows as %q", y)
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
	t.Parallel()
	c, _ := taskDay(t, 160, 30)
	c.event(domain.JobsChanged{})
	list := slices.Clone(c.m.agents)
	list[2].Leader, list[4].Leader = 0, 13
	c.event(domain.AgentsChanged{Agents: list})
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             30m",
		"  │ read old exports",
		"  └ ○ server                1m",
		"",
		"  • web                     1m",
		"  │ find the toolbar",
		"  │ find the icons",
		"  └ ○ reviewer             40m",
		"",
		"  • fix login               8m",
	)
}

func TestATreeOfTasksFitsALowTerminal(t *testing.T) {
	t.Parallel()
	c, _ := taskDay(t, 120, 9)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             1/3",
		"  │ read old exports",
		"  ├ ✓ api                   1m",
		"  ├ • button +2             1m",
		"  └ ○ review          ← button",
		"  • fix login               8m",
	)
}

func TestAClickOnAHelperGoesToItsSession(t *testing.T) {
	t.Parallel()
	c, _ := taskDay(t, 160, 30)
	c.clickRow(8)
	want := domain.ShowWindow{Session: 2, Window: 1}
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

func TestATreeKeepsTheNameOfALeadThatIsGone(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 30)
	c.event(domain.JobsChanged{Jobs: []domain.Job{{ID: 1, Leader: domain.Party{Name: heard.Outside("old lead")}, Tasks: tasks}}})
	text := strings.Join(c.sidebarText(), "\n")
	if !strings.Contains(text, "    old lead               1/3\n  ├ ✓ api") {
		t.Fatalf("the tasks should stay under who gave them:\n%s", text)
	}
}

func TestLongNamesInATreeOfTasks(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 30)
	tasks[0].Name = "refund emails for every customer"
	tasks[1].Name = "a very long job name"
	c.tasks(tasks)
	text := strings.Join(c.sidebarText(), "\n")
	for _, want := range []string{"├ ✓ refund ema…y customer 1m", "├ • a very long job name  1m", "└ ○ review ← a very long jo…"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
}

func TestTheJobsTab(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{160, 40}, {120, 24}, {80, 24}, {50, 14}, {30, 8}, {12, 4}, {8, 1}} {
		c, tasks := taskDay(t, size[0], size[1])
		tasks[1].State, tasks[1].Report, tasks[1].Since = domain.TaskStuck, heard.Outside("Which toolbar does the button go in?"), sidebarNow.Add(-4*time.Minute)
		c.tasks(tasks)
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
			t.Errorf("the stuck task should be selected, not %d", o.selected.id)
		}
		text := c.text()
		if !strings.Contains(text, "!") {
			t.Errorf("%v: the stuck task should show:\n%s", size, text)
		}
		if size[0] >= 50 && (!strings.Contains(text, "stuck, 4m") || !strings.Contains(text, "esc close")) {
			t.Errorf("%v:\n%s", size, text)
		}
		if size[0] >= 120 {
			for _, want := range []string{"Agents   Jobs", "1 of 3 done", "took 20m", "after button", "web is stuck",
				"Which toolbar does the button go in?", "Its task: Add the export button.", "review waits until this is done.",
				"csv export gave this task.", "enter reply to web"} {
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

func TestAHelperIsNamedAfterItsTask(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	tasks[0].Name, tasks[1].Name, tasks[2].Name = "server", "Web", "reviewer"
	c.tasks(tasks)
	c.sidebarIs(
		"",
		"  shop",
		" ▌• csv export             1/3",
		"  │ read old exports",
		"  ├ ✓ server                1m",
		"  ├ • Web                   1m",
		"  │ find the toolbar",
		"  │ find the icons",
		"  └ ○ reviewer           ← Web",
		"",
		"  • fix login               8m",
	)
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	o := c.m.overlay.(*jobList)
	entries := func() []string {
		var out []string
		for i, t := range c.m.allTasks() {
			out = append(out, strings.Join(strings.Fields(ansi.Strip(c.m.taskEntry(t, i == o.index(c.m.allTasks()), 40, false)[0].text)), " "))
		}
		return out
	}
	if got, want := entries(), []string{"✓ server", "• Web", "○ reviewer"}; !slices.Equal(got, want) {
		t.Errorf("the jobs tab has %q, want %q", got, want)
	}
	tasks[0].Name = "api"
	c.tasks(tasks)
	if got := entries()[0]; got != "✓ api server" {
		t.Errorf("a task with a name of its own shows as %q", got)
	}
}

func TestATasksQuestionIsAnsweredFromTheJobsTab(t *testing.T) {
	t.Parallel()
	c, _ := taskDay(t, 160, 40)
	now := sidebarNow
	c.m.now = func() time.Time { return now }
	list := slices.Clone(c.m.agents)
	list[2].Agent = domain.Agent{Kind: "claude", State: domain.AgentBlocked, Since: now.Add(-15 * time.Minute), Message: heard.Outside("Run npm install?"),
		Question: heard.Outside(&domain.Question{ID: "q1", Kind: domain.QuestionPermission, Items: []domain.QuestionItem{{Text: "npm install", Options: []domain.QuestionOption{{Label: "Yes"}, {Label: "No"}}}}})}
	c.event(domain.AgentsChanged{Agents: list})
	c.change(func(s *domain.Snapshot) { s.Windows[2].Agent = list[2].Agent })
	if y := c.lineWith("├ ? button "); !strings.Contains(y, "15m") {
		t.Errorf("a helper that asks shows as %q", y)
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	text := c.text()
	for _, want := range []string{"needs you, 15m", "web is waiting for you", "npm install", "Its task: Add the export button.", "1-2 answer"} {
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
	t.Parallel()
	c := newClient(t)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 1, 1, working)}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if _, ok := c.m.overlay.(*agentList); !ok || strings.Contains(c.text(), "Jobs") {
		t.Fatalf("there are no jobs to show:\n%s", c.text())
	}
}

func TestTheColorsOfATreeOfTasks(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 30)
	tasks[1].State = domain.TaskStuck
	c.tasks(tasks)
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

func TestAJobWithANameAndAGoal(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	sidebar := strings.Join(c.sidebarText(), "\n")
	job := domain.Job{ID: 1, Name: "csv-export", Goal: "People can download any report", Leader: domain.Party{Pane: 11, Name: heard.Outside("csv export"), Session: "shop", Window: 1}, Tasks: tasks,
		Begun: sidebarNow.Add(-3 * time.Hour), Planned: 2, Crew: []domain.Party{tasks[0].Agent, tasks[1].Agent}}
	// One it led before is over, and one is still without tasks.
	over := domain.Job{ID: 2, Leader: job.Leader, Tasks: []domain.Task{{ID: 9, Name: "old", State: domain.TaskDone, Agent: tasks[0].Agent}}}
	c.event(domain.JobsChanged{Jobs: []domain.Job{job, over, {ID: 3, Name: "unplanned"}}})
	if got := strings.Join(c.sidebarText(), "\n"); got != sidebar {
		t.Errorf("the sidebar should be as before:\n%s\nnot:\n%s", sidebar, got)
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	text := c.text()
	for _, want := range []string{" csv-export ", "The goal of csv-export: People can download",
		"The job began with 2 tasks and has 3, in 2 agents, over 3h."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "unplanned") {
		t.Errorf("a job without tasks has nothing to list:\n%s", text)
	}
}

func TestALeaderOfSeveralOpenJobsHasTheTasksOfAll(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	sidebar := strings.Join(c.sidebarText(), "\n")
	leader := domain.Party{Pane: 11, Name: heard.Outside("csv export"), Session: "shop", Window: 1}
	c.event(domain.JobsChanged{Jobs: []domain.Job{
		{ID: 1, Name: "csv-export", Goal: "x", Leader: leader, Tasks: tasks[:2]},
		{ID: 2, Leader: leader, Tasks: tasks[2:]},
	}})
	if got := strings.Join(c.sidebarText(), "\n"); got != sidebar {
		t.Errorf("the sidebar is\n%s\nand with one job\n%s", got, sidebar)
	}
}

func TestATaskWhoseCheckRunsShowsAsAtWork(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	before := c.sidebarText()
	button := strings.TrimSpace(c.lineWith("button "))
	tasks[1].State, tasks[1].Since = domain.TaskChecking, sidebarNow.Add(-2*time.Minute)
	c.tasks(tasks)
	if after := c.sidebarText(); !slices.Equal(before, after) {
		t.Errorf("the sidebar shows %q as\n%s", button, strings.Join(after, "\n"))
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if text := c.text(); !strings.Contains(text, "checking, 2m") {
		t.Errorf("the jobs tab:\n%s", text)
	}
	tasks[1].Queued = true
	c.tasks(tasks)
	if text := c.text(); !strings.Contains(text, "check queued, 2m") {
		t.Errorf("the jobs tab, while its check waits:\n%s", text)
	}
}

func TestTheJobsTabSaysHowTheCheckOfAJobFailed(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	for i := range tasks {
		tasks[i].State, tasks[i].Begun = domain.TaskDone, tasks[i].Given
	}
	checked := func(state domain.CheckState, failure domain.CheckFailure) []domain.Criterion {
		return []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Check: "make test"}, State: state, Failure: failure}}
	}
	job := domain.Job{ID: 1, Name: "export", Goal: "Export it", Criteria: checked(domain.CheckRunning, domain.CheckFailure{}), Tasks: tasks}
	c.event(domain.JobsChanged{Jobs: []domain.Job{job}})
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if text := c.text(); !strings.Contains(text, "checking") || strings.Contains(c.bar(), "failed") {
		t.Errorf("while it runs:\n%s", text)
	}
	job.Criteria = checked(domain.CheckFailed, domain.CheckFailure{How: "with exit code 2", Output: heard.Outside("FAIL\tTestCSV")})
	c.event(domain.JobsChanged{Jobs: []domain.Job{job}})
	text := c.text()
	for _, want := range []string{"check failed", "The check of export failed, with exit code 2: make test", "FAIL    TestCSV"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	if bar := c.bar(); !strings.Contains(bar, "1 check failed") {
		t.Errorf("the bar: %q", bar)
	}
	// With a leader it is not for the user.
	job.Leader = domain.Party{Pane: 11, Name: heard.Outside("csv export"), Session: "shop", Window: 1}
	c.event(domain.JobsChanged{Jobs: []domain.Job{job}})
	if bar := c.bar(); strings.Contains(bar, "check failed") {
		t.Errorf("the bar: %q", bar)
	}
}

func TestTheJobsTabSaysWhenATaskIsTriedAgain(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	before := c.sidebarText()
	tasks[1].RetryAt, tasks[1].TurnFailure = sidebarNow.Add(150*time.Second), heard.Outside("overloaded")
	c.tasks(tasks)
	if after := c.sidebarText(); !slices.Equal(before, after) {
		t.Errorf("the sidebar shows\n%s", strings.Join(after, "\n"))
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	if text := c.text(); !strings.Contains(text, "retrying in 2m") || !strings.Contains(text, "Its turn failed: overloaded") {
		t.Errorf("the jobs tab:\n%s", text)
	}
	tasks[1].RetryAt = sidebarNow.Add(time.Second)
	c.tasks(tasks)
	if text := c.text(); !strings.Contains(text, "retrying soon") {
		t.Errorf("the jobs tab:\n%s", text)
	}
}

func TestTheJobsTabSaysThatAJobIsPausedAndWhy(t *testing.T) {
	t.Parallel()
	c, tasks := taskDay(t, 160, 40)
	before := c.sidebarText()
	tasks[1].RetryAt, tasks[1].TurnFailure = sidebarNow.Add(150*time.Second), heard.Outside("overloaded")
	job := domain.Job{ID: 1, Name: "export", Leader: domain.Party{Pane: 11, Name: heard.Outside("csv export"), Session: "shop", Window: 1},
		State: domain.JobPaused, Why: "paused by its leader", Since: sidebarNow, Tasks: tasks}
	c.event(domain.JobsChanged{Jobs: []domain.Job{job}})
	if after := c.sidebarText(); !slices.Equal(before, after) {
		t.Errorf("the sidebar shows\n%s", strings.Join(after, "\n"))
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	text := c.text()
	for _, want := range []string{"  paused by its leader\n", "retrying once resumed", "The job is paused by its leader:", "floe job resume"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	// The name of the job comes before the reason.
	job.Name = "people can download any report"
	c.event(domain.JobsChanged{Jobs: []domain.Job{job}})
	if line := c.lineWith("people can download"); !strings.Contains(line, "paused") || strings.Contains(line, "paused by") {
		t.Errorf("its line is %q", line)
	}
}
