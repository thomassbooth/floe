package domain

import (
	"strings"
	"testing"
	"time"
)

var (
	jobT0  = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lead   = Party{Pane: 1, Name: "export", Session: "work", Window: 1}
	server = Party{Pane: 2, Name: "server", Session: "work", Window: 2}
	css    = Party{Pane: 3, Name: "css", Session: "work", Window: 3}
)

type jobsAt struct {
	Jobs
	t   *testing.T
	now time.Time
}

func newJobsAt(t *testing.T) *jobsAt { return &jobsAt{t: t, now: jobT0} }

func (js *jobsAt) tick() time.Time {
	js.now = js.now.Add(time.Second)
	return js.now
}

func afterJobs(name string) []string {
	if name == "" {
		return nil
	}
	return strings.Split(name, ",")
}

func (js *jobsAt) give(name string, to Party, after string) Job {
	js.t.Helper()
	j, err := js.Give(Job{Name: name, Task: "do " + name, Giver: lead, Agent: to}, afterJobs(after), js.tick())
	if err != nil {
		js.t.Fatal(err)
	}
	return j
}

func (js *jobsAt) refused(want string, j Job, after string) {
	js.t.Helper()
	if _, err := js.Give(j, afterJobs(after), js.tick()); err == nil || !strings.Contains(err.Error(), want) {
		js.t.Fatalf("giving %q: got %v, want %q", j.Name, err, want)
	}
}

func (js *jobsAt) next(pane PaneID, want string) Job {
	js.t.Helper()
	j, _ := js.Next(pane)
	if j.Name != want {
		js.t.Fatalf("next for %d is %q, want %q", pane, j.Name, want)
	}
	return j
}

func (js *jobsAt) end(pane PaneID, state JobState, report string) {
	js.t.Helper()
	if _, err := js.Finish(pane, "", state, report, js.tick()); err != nil {
		js.t.Fatal(err)
	}
}

func TestAJobFollowsTheOneBeforeIt(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.give("button", css, "api")
	js.next(css.Pane, "")
	js.Begin(js.next(server.Pane, "api").ID, js.tick())

	js.end(server.Pane, JobStuck, "which port?")
	js.next(css.Pane, "")
	js.Resume(api.ID, js.tick())
	js.Stop(api.ID, "it rests", js.tick())
	js.next(css.Pane, "")
	// It can still say so later.
	js.end(server.Pane, JobDone, "GET /export")
	brief := js.Brief(js.next(css.Pane, "button"))
	for _, want := range []string{`Your job "button", from the agent in export and not the user`, "do button", `"api" by server`, "> GET /export", "floe job done"} {
		if !strings.Contains(brief, want) {
			t.Errorf("the brief lacks %q:\n%s", want, brief)
		}
	}
}

func TestAnAgentDoesItsJobsInTurn(t *testing.T) {
	js := newJobsAt(t)
	one := js.give("one", server, "")
	js.give("two", server, "")
	js.Begin(one.ID, js.tick())
	js.next(server.Pane, "")
	js.Stop(one.ID, "it rests", js.tick())
	// Someone has to decide first, which giving it another job does.
	js.next(server.Pane, "")
	js.give("three", server, "")
	js.next(server.Pane, "three")
	js.end(server.Pane, JobDone, "after all")
	js.next(server.Pane, "two")
}

func TestWhichJobsAreRefused(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.Begin(api.ID, js.tick())
	js.refused("while it works on one", Job{Name: "x", Task: "x", Giver: server, Agent: css}, "")
	js.refused("itself", Job{Name: "x", Task: "x", Giver: css, Agent: css}, "")
	js.refused("already", Job{Name: "api", Task: "x", Giver: lead, Agent: css}, "")
	js.refused(`no job "nope"`, Job{Name: "x", Task: "x", Giver: lead, Agent: css}, "nope")
	js.refused("needs a name", Job{Name: " \n", Task: "x", Giver: lead, Agent: css}, "")
	js.refused("empty", Job{Name: "x", Task: "\x1b", Giver: lead, Agent: css}, "")
	// Another giver's names are its own.
	if _, err := js.Give(Job{Name: "api", Task: "x", Agent: css}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	if j, _ := js.Find("api", lead.Pane); j.ID != api.ID {
		t.Fatalf("the lead should find its own job, not %+v", j)
	}
}

func TestAJobGivenAgainTakesThePlaceOfTheStoppedOne(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.give("button", css, "api")
	js.Begin(api.ID, js.tick())
	js.Closed(server.Pane, js.tick())

	again := Party{Pane: 4, Name: "server 2"}
	js.refused("waits for it", Job{Name: "api", Task: "x", Giver: lead, Agent: again}, "button")
	js.Begin(js.give("api", again, "").ID, js.tick())
	js.end(again.Pane, JobDone, "ok")
	js.next(css.Pane, "button")
	if n := len(js.List()); n != 2 {
		t.Fatalf("%d jobs, want 2", n)
	}
}

func TestOnlyItsGiverOrTheUserDropsAJob(t *testing.T) {
	js := newJobsAt(t)
	js.give("api", server, "")
	js.give("button", css, "api")
	if _, err := js.Drop("button", css); err == nil {
		t.Fatal("its agent dropped it")
	}
	if _, err := js.Drop("api", Party{}); err == nil {
		t.Fatal("dropped a job that another waits for")
	}
	for _, name := range []string{"button", "api"} {
		if _, err := js.Drop(name, Party{}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheGiverHearsOfAJobOnce(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.give("button", css, "api")
	js.end(server.Pane, JobStuck, "which port?")
	stuck := js.News(lead.Pane)
	told := js.Tidings(lead.Pane, stuck)
	for _, want := range []string{"is stuck", "> which port?", "floe agent prompt work:2", `"button" waits for it`, "0 of the 2 jobs"} {
		if !strings.Contains(told, want) {
			t.Errorf("the lead is not told %q:\n%s", want, told)
		}
	}
	// It is done by the time the lead has been told that it is stuck.
	js.end(server.Pane, JobDone, "ok")
	js.Hear(stuck[0].ID, stuck[0].Since)
	news := js.News(lead.Pane)
	if len(news) != 1 || news[0].State != JobDone {
		t.Fatalf("news: %+v", news)
	}
	js.Hear(news[0].ID, news[0].Since)
	if news := js.News(lead.Pane); len(news) != 0 {
		t.Fatalf("told twice: %+v", news)
	}
}

func TestARestartStopsWhatWasNotOver(t *testing.T) {
	js := newJobsAt(t)
	js.Restore([]Job{
		{ID: 3, Name: "a", State: JobDone, Report: "ok", Giver: lead, Agent: server},
		{ID: 5, Name: "b", State: JobWorking, Begun: jobT0, Giver: lead, Agent: css},
		{ID: 6, Name: "c", State: JobWaiting, After: []JobID{5}, Giver: lead, Agent: server},
		{ID: 7, Name: "s", State: JobStuck, Report: "which port?", Begun: jobT0, Giver: lead, Agent: Party{Pane: 4, Name: "docs"}},
	}, js.tick())
	got := js.List()
	if got[0].State != JobDone || got[1].State != JobStopped || got[2].State != JobStopped || got[3].State != JobStopped {
		t.Fatalf("got %+v", got)
	}
	if why := got[3].Report; !strings.Contains(why, "restarted") || !strings.Contains(why, "which port?") {
		t.Errorf("a stuck job stopped as %q", why)
	}
	if js.Open() || len(js.News(lead.Pane)) != 0 {
		t.Fatal("something is still to come of jobs from before the restart")
	}
	js.end(css.Pane, JobDone, "finished after all")
	if j := js.give("d", server, ""); j.ID != 8 {
		t.Fatalf("ID %d is not new", j.ID)
	}
}

func TestOldJobsAreForgottenUnlessSomethingWaitsForThem(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("first", server, "").ID, js.tick())
	js.Stop(1, "it rests", js.tick())
	js.give("waits", css, "first")
	for range maxJobs + 10 {
		j := js.give("job", Party{Pane: 9, Name: "x"}, "")
		js.Begin(j.ID, js.tick())
		js.end(9, JobDone, "ok")
	}
	if n := len(js.List()); n > maxJobs+1 {
		t.Fatalf("%d jobs kept", n)
	}
	if _, ok := js.Job(1); !ok {
		t.Fatal("forgot a job that another waits for")
	}
}

func TestLongReportsAreCutShort(t *testing.T) {
	q := quoted(strings.Repeat("é", maxTold+1), "floe job show x")
	if strings.Count(q, "é") != maxTold || !strings.Contains(q, "floe job show x") {
		t.Fatalf("got %d of it", strings.Count(q, "é"))
	}
}

func TestWhichJobsBelongTogether(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("old", server, "").ID, js.tick())
	js.end(server.Pane, JobDone, "ok")
	// All it gave before is done, so this is something new.
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.give("button", css, "api")
	js.end(server.Pane, JobDone, "ok")
	js.give("docs", server, "")
	if _, err := js.Give(Job{Name: "mine", Task: "x", Agent: css}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range Crews(js.List()) {
		s := c.Lead.Name + ":"
		for _, j := range c.Jobs {
			s += " " + j.Name
		}
		got = append(got, s)
	}
	if want := "export: old|export: api button docs|: mine"; strings.Join(got, "|") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, "|"), want)
	}
	if c := Crews(js.List())[1]; c.Done() != 1 || c.Settled() {
		t.Fatalf("%d done, settled %v", c.Done(), c.Settled())
	}
	js.Closed(server.Pane, js.tick())
	js.Closed(css.Pane, js.tick())
	if c := Crews(js.List())[1]; c.Settled() {
		t.Fatal("whoever gave the jobs has yet to hear that they stopped")
	}
	js.Closed(lead.Pane, js.tick())
	for _, c := range Crews(js.List()) {
		if !c.Settled() {
			t.Fatalf("nobody is left to settle the jobs of %q", c.Lead.Name)
		}
	}
}

func TestAnAgentsWordIsAboutTheJobItWasLastHanded(t *testing.T) {
	js := newJobsAt(t)
	finish := func(name, want string) {
		t.Helper()
		j, err := js.Finish(server.Pane, name, JobDone, "ok", js.tick())
		switch {
		case err == nil && j.Name != want:
			t.Fatalf("it ended %q, want %q", j.Name, want)
		case err != nil && !strings.Contains(err.Error(), want):
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	finish("", "no job")
	api := js.give("api", server, "")
	js.Begin(api.ID, js.tick())
	js.end(server.Pane, JobStuck, "which port?")
	docs := js.give("docs", server, "")
	js.Begin(docs.ID, js.tick())
	if js.Resume(api.ID, js.tick()) {
		t.Fatal("an agent works on two jobs")
	}
	finish("", "docs")
	finish("", "floe job done --job api")
	if j, _ := js.Job(api.ID); j.State != JobStuck {
		t.Fatalf("the older job is %s", j.State)
	}
	waits := js.give("waits", server, "api")
	finish("waits", "has not begun")
	finish("nothing", "no job \"nothing\"")
	finish("api", "api")

	// What comes after a job that was dropped is not about an older one either.
	js.Begin(waits.ID, js.tick())
	js.end(server.Pane, JobStuck, "how?")
	more := js.give("more", server, "")
	js.Begin(more.ID, js.tick())
	if _, err := js.Drop("more", lead); err != nil {
		t.Fatal(err)
	}
	finish("", "floe job done --job waits")
}

func TestAStoppedJobIsSettledOnceWhoeverGaveItIsGone(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.Closed(lead.Pane, js.tick())
	js.Stop(1, "it rests", js.tick())
	if !js.List()[0].Settled() {
		t.Error("nobody is left to hear of it")
	}
	js.Give(Job{Name: "mine", Task: "x", Agent: css}, nil, js.tick())
	js.Stop(2, "it rests", js.tick())
	if js.List()[1].Settled() {
		t.Error("the user has yet to see to it")
	}
}

func TestAJobWaitsForAllOfThoseBeforeIt(t *testing.T) {
	js := newJobsAt(t)
	api, button := js.give("api", server, ""), js.give("button", css, "")
	other := Party{Pane: 4, Name: "other"}
	review := js.give("review", other, "api,button,api")
	if len(review.After) != 2 {
		t.Fatalf("it comes after %v", review.After)
	}
	js.Begin(api.ID, js.tick())
	js.end(server.Pane, JobDone, "GET /export")
	js.next(other.Pane, "")
	if left := review.WaitsFor(js.List()); len(left) != 1 || left[0].Name != "button" {
		t.Fatalf("it waits for %v", left)
	}
	if _, err := js.Drop("button", lead); err == nil {
		t.Error("something still waits for it")
	}

	// Another takes the place of one that got stuck, also for a copy made before.
	js.Begin(button.ID, js.tick())
	js.end(css.Pane, JobStuck, "which toolbar?")
	before := js.List()
	js.refused("which waits for it", Job{Name: "button", Task: "x", Giver: lead, Agent: css}, "api,review")
	again := js.give("button", css, "")
	if got := before[2].After; got[1] != button.ID {
		t.Errorf("the copy changed to %v", got)
	}
	js.next(other.Pane, "")
	js.Begin(again.ID, js.tick())
	js.end(css.Pane, JobDone, "in the top bar")
	brief := js.Brief(js.next(other.Pane, "review"))
	for _, want := range []string{`"api" by server`, "> GET /export", `"button" by css`, "> in the top bar"} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in:\n%s", want, brief)
		}
	}
}
