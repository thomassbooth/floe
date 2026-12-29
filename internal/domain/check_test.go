package domain

import (
	"strings"
	"testing"
	"time"
)

var red = CheckFailure{How: "with exit code 1", Output: "FAIL: TestCSV"}

// check returns the one check that is to run.
func (js *jobsAt) check() Check {
	js.t.Helper()
	checks, _ := js.ToCheck()
	if len(checks) != 1 {
		js.t.Fatalf("to check: %+v", checks)
	}
	return checks[0]
}

func (js *jobsAt) checked(failure CheckFailure) {
	js.t.Helper()
	if !js.Checked(CheckEnd{ID: js.check().ID, Failure: failure}, js.tick()) {
		js.t.Fatal("what came of the check did not count")
	}
}

// says has the agent in pane say that its task is done, whatever its check will say.
func (js *jobsAt) says(pane PaneID, report string) Task {
	js.t.Helper()
	t, err := js.Finish(pane, "", TaskDone, report, js.tick())
	if err != nil {
		js.t.Fatal(err)
	}
	return t
}

func (js *jobsAt) named(name string) Task {
	js.t.Helper()
	t, err := js.Find(name, 0)
	if err != nil {
		js.t.Fatal(err)
	}
	return t
}

// checking is the job of export, led by lead, with api said to be done.
func checking(t *testing.T, retry Retry) (*jobsAt, Task) {
	t.Helper()
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[1].Retry = retry
	api := js.applies(spec, lead, true).Tasks[1]
	js.Begin(api.ID, js.tick())
	return js, js.says(api.Agent.Pane, "GET /export")
}

func TestATaskIsDoneOnceItsCheckPasses(t *testing.T) {
	js, api := checking(t, Retry{})
	if api.State != TaskChecking || api.Report != "GET /export" {
		t.Fatalf("got %+v", api)
	}
	if c := js.check(); c.Command != "go test" || c.Dir != "/src" || c.Job != api.Job {
		t.Errorf("got %+v", c)
	}
	button := js.named("button")
	js.next(button.Agent.Pane, "")
	if _, busy := js.working(api.Agent.Pane); js.News(lead.Pane) != nil || !busy || js.List()[0].Status() != "checking" {
		t.Errorf("while it runs: %+v", js.List())
	}
	js.checked(CheckFailure{})
	if got := js.named("api"); got.State != TaskDone || got.Report != "GET /export" {
		t.Errorf("got %+v", got)
	}
	js.next(button.Agent.Pane, "button")
}

func TestATaskGoesOnAsOftenAsItsRetryAllows(t *testing.T) {
	js, api := checking(t, Retry{Set: true, Times: 2})
	for left := 2; left > 0; left-- {
		js.checked(red)
		got := js.named("api")
		if got.State != TaskWorking || !got.Untold || got.TriesLeft() != left || got.Report != "" {
			t.Fatalf("with %d left: %+v", left, got)
		}
		says := js.Setback(got)
		want := "You have 2 tries left."
		if left == 1 {
			want = "This is the last try"
		}
		for _, want := range []string{want, "failed, with exit code 1", "go test\n", "> FAIL: TestCSV\n", `floe task done "REPORT"`} {
			if !strings.Contains(says, want) {
				t.Errorf("no %q in:\n%s", want, says)
			}
		}
		js.ToldFailure(got)
		if js.named("api").Untold {
			t.Error("it was told")
		}
		js.says(api.Agent.Pane, "again")
	}
	js.checked(red)
	got := js.named("api")
	if got.State != TaskStopped || got.Report != "it was tried 3 times, and the last time its check failed, with exit code 1" {
		t.Fatalf("got %+v", got)
	}
	if told := js.Tidings(js.News(lead.Pane), nil, nil, time.Time{}); !strings.Contains(told, "stopped, and may not be done: it was tried 3 times") || !strings.Contains(told, "> FAIL: TestCSV") {
		t.Errorf("its leader is told:\n%s", told)
	}
	// Helped by someone, it can still be done.
	js.says(api.Agent.Pane, "at last")
	js.checked(CheckFailure{})
	if got := js.named("api"); got.State != TaskDone || got.Failure.Failed() {
		t.Errorf("got %+v", got)
	}
}

func TestATaskThatIsNeverRetriedStopsAtOnce(t *testing.T) {
	js, _ := checking(t, Retry{Set: true})
	js.checked(red)
	if got := js.named("api"); got.State != TaskStopped || got.Report != "its check failed, with exit code 1" {
		t.Errorf("got %+v", got)
	}
}

func TestWhatComesOfACheckTooLateDoesNotCount(t *testing.T) {
	for name, change := range map[string]func(js *jobsAt, api Task){
		"done again": func(js *jobsAt, api Task) { js.says(api.Agent.Pane, "better") },
		"stuck": func(js *jobsAt, api Task) {
			js.end(api.Agent.Pane, TaskStuck, "no")
		},
		"dropped": func(js *jobsAt, _ Task) {
			if _, err := js.DropJob("csv-export", Party{}); err != nil {
				js.t.Fatal(err)
			}
		},
		"restarted": func(js *jobsAt, _ Task) { js.Restore(js.List(), js.tick()) },
	} {
		js, api := checking(t, Retry{})
		old := js.check().ID
		change(js, api)
		if name != "restarted" && js.Checked(CheckEnd{ID: old}, js.tick()) {
			t.Errorf("%s: it counted", name)
		}
		if got, ok := js.Task(api.ID); ok && got.State == TaskDone {
			t.Errorf("%s: it is done", name)
		}
	}
}

func TestACheckOutlivesItsAgentsWindow(t *testing.T) {
	js, api := checking(t, Retry{})
	js.Closed(api.Agent.Pane, js.tick())
	js.checked(red)
	if got := js.named("api"); got.State != TaskStopped || !strings.Contains(got.Report, "the window of its agent is closed") {
		t.Errorf("got %+v", got)
	}
}

func TestARestartRunsACheckThatWasCutOffAgain(t *testing.T) {
	js, _ := checking(t, Retry{})
	js.checked(red)
	js.says(js.named("api").Agent.Pane, "again")
	js.Restore(js.List(), js.tick())
	js.checked(red)
	if got := js.named("api"); got.State != TaskWorking || got.Tries != 2 {
		t.Errorf("got %+v", got)
	}

	// So does that of a job.
	js, _ = allDone(t, lead)
	js.check()
	js.Restore(js.List(), js.tick())
	js.checked(CheckFailure{})
	if got := js.Finished(lead.Pane); len(got) != 1 || got[0].Status() != "done" {
		t.Errorf("got %+v", got)
	}
	js.Restore(js.List(), js.tick())
	if checks, _ := js.ToCheck(); len(checks) != 0 {
		t.Errorf("one that passed runs again: %+v", checks)
	}
}

// allDone is the job of export with all tasks done and its check to come.
func allDone(t *testing.T, by Party) (*jobsAt, Job) {
	t.Helper()
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[1].Check = ""
	j := js.applies(spec, by, !by.IsUser())
	for _, task := range []Task{j.Tasks[1], j.Tasks[0]} {
		js.Begin(task.ID, js.tick())
		js.says(task.Agent.Pane, "ok")
	}
	for _, n := range js.News(lead.Pane) {
		js.Hear(n.ID, n.Since)
	}
	j, _ = js.Job(j.ID)
	return js, j
}

func TestAJobIsDoneOnceItsCheckPasses(t *testing.T) {
	js, j := allDone(t, lead)
	if !j.Checking() || j.Ended() || !j.Open() || len(js.Finished(lead.Pane)) != 0 {
		t.Errorf("before its check: %+v", j)
	}
	if c := js.check(); c.Command != "make test" || c.Dir != "/src" {
		t.Errorf("got %+v", c)
	}
	if told := js.Tidings(js.List()[0].Tasks, nil, nil, time.Time{}); !strings.Contains(told, "2 of the 2 tasks of the job \"csv-export\" are done. The job is once its check passes") {
		t.Errorf("its leader is told:\n%s", told)
	}
	js.checked(CheckFailure{})
	done := js.Finished(lead.Pane)
	if len(done) != 1 || !strings.Contains(done[0].Outcome(), "2 of 2, and its check passed") {
		t.Fatalf("got %+v", done)
	}
	js.Tell(done[0])
	if j, _ := js.Job(j.ID); j.Open() || !j.Ended() || j.Status() != "done" {
		t.Errorf("got %+v", j)
	}
}

func TestAJobWhoseCheckFailsIsForItsLeaderToDecide(t *testing.T) {
	js, j := allDone(t, lead)
	js.checked(red)
	j, _ = js.Job(j.ID)
	if j.Status() != "failed" || !j.Ended() || !j.Open() {
		t.Errorf("got %+v", j)
	}
	news := js.Finished(lead.Pane)
	told := js.Tidings(nil, nil, news, time.Time{})
	for _, want := range []string{"are done, but the check", "with exit code 1", "> FAIL: TestCSV", "floe job apply", "If you leave it failed, tell the user and show what floe job proof csv-export --markdown prints, as floe prints it."} {
		if !strings.Contains(told, want) {
			t.Errorf("no %q in:\n%s", want, told)
		}
	}
	gone := js.List()[0]
	gone.Leader.Pane = 0
	if !gone.Settled() {
		t.Error("with its leader gone there is nobody to decide")
	}
	js.Tell(news[0])
	if js.List()[0].Open() {
		t.Error("its leader knows, and can lead another")
	}
	if checks, _ := js.ToCheck(); len(checks) != 0 || len(js.Finished(lead.Pane)) != 0 {
		t.Errorf("it runs again by itself: %+v", checks)
	}

	// A task that puts it right joins the job, and then the check runs anew.
	fix := js.give("fix", server, "")
	if fix.Job != j.ID {
		t.Fatalf("got %+v", fix)
	}
	js.Begin(fix.ID, js.tick())
	js.says(server.Pane, "fixed")
	js.checked(CheckFailure{})
	if got := js.List()[0]; got.Status() != "done" || len(got.Failed()) > 0 {
		t.Errorf("got %+v", got)
	}
}

func TestALeaderStillHearsOfItsJobAfterARestart(t *testing.T) {
	for _, came := range []CheckFailure{red, {}} {
		js, _ := allDone(t, lead)
		js.checked(came)
		js.Restore(js.List(), js.tick())
		news := js.Finished(lead.Pane)
		if len(news) != 1 || !js.Open() || js.List()[0].Settled() == came.Failed() {
			t.Fatalf("with %+v its leader has yet to hear: %+v", came, js.List())
		}
		js.Tell(news[0])
		js.Restore(js.List(), js.tick())
		if len(js.Finished(lead.Pane)) != 0 || !js.List()[0].Told {
			t.Errorf("with %+v it is told again", came)
		}
	}
}

func TestApplyingAgainRunsTheCheckOfAJobAgain(t *testing.T) {
	js, _ := allDone(t, Party{})
	spec := export()
	spec.Tasks[1].Check = ""
	first := js.check().ID
	js.applies(spec, Party{}, false)
	if js.check().ID == first {
		t.Error("the run from before still counts")
	}
	js.checked(red)
	if j := js.List()[0]; j.Settled() {
		t.Error("the user has yet to decide")
	}
	spec.Check = "make check"
	js.applies(spec, Party{}, false)
	if c := js.check(); c.Command != "make check" {
		t.Errorf("got %+v", c)
	}
	js.checked(CheckFailure{})
	if plan, err := js.Plan(spec, Party{}, false); err != nil || !plan.Recheck || plan.Reworded {
		t.Errorf("got %+v, %v", plan, err)
	}
}

func TestAnUntoldFailureShowsWhyATaskStopped(t *testing.T) {
	js, api := checking(t, Retry{})
	js.checked(red)
	js.Stop(api.ID, "its agent exited", js.tick())
	if got := js.named("api"); got.Report != "its agent exited. Before that, its check failed, with exit code 1" {
		t.Errorf("got %q", got.Report)
	}
}

func TestCleanOutput(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[31mFAIL\x1b[0m x\n":                    "FAIL x",
		"10%\r50%\r100%\nok\r\n":                     "100%\nok",
		"\x1b]0;title\x07ok \x1b]8;;http://x\x1b\\y": "ok y",
		"a\x1b[201~\x00b\u202ec\u009b31md":           "abcd",
		"\tindented\n\n\n":                           "\tindented",
		"bad \xff utf8\x1b":                          "bad  utf8",
		"a\u2028[floe] b\u2029c":                     "a[floe] bc",
		"i\u200bn\u2060v\ufeffi\u00ads\u200d":        "invis",
		"a\U000e0041\U000e0042b":                     "ab",
		// What other scripts and emoji are made of stays.
		"\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645 \u06dd":                "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645 \u06dd",
		"\U0001f469\u200d\U0001f4bb \u2764\ufe0f\u200d\U0001f525":                "\U0001f469\u200d\U0001f4bb \u2764\ufe0f\u200d\U0001f525",
		"\u0915\u094d\u200d\u0937":                                               "\u0915\u094d\u200d\u0937",
		"\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f": "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f",
		"\x1b(Bplain\x1b7": "plain",
	} {
		if got := CleanOutput(in); got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
	long := CleanOutput(strings.Repeat("a line of it\n", 9000) + "the end")
	if n := len([]rune(long)); n > maxCheckOutput || n < maxCheckOutput/2 || !strings.HasPrefix(long, "…\na line of it\n") || !strings.HasSuffix(long, "\nthe end") {
		t.Errorf("%d are kept:\n%.60s", n, long)
	}
	if n := len([]rune(CleanOutput(strings.Repeat("x", 1<<20)))); n != maxCheckOutput {
		t.Errorf("%d are kept of one long line", n)
	}
}

func TestAnAgentIsAwaitedUntilItHearsWhatCameOfItsTask(t *testing.T) {
	js, api := checking(t, Retry{})
	pane := api.Agent.Pane
	if looked, awaited := js.Awaited()[pane]; !awaited || looked != TaskChecking {
		t.Fatalf("while its task is checked: %v", js.Awaited())
	}
	js.checked(red)
	if looked, awaited := js.Awaited()[pane]; !awaited || looked != TaskWorking {
		t.Fatalf("until it is told that the check failed: %v", js.Awaited())
	}
	js.ToldFailure(js.named("api"))
	if len(js.Awaited()) != 0 {
		t.Fatalf("once it is told: %v", js.Awaited())
	}
	js.says(pane, "GET /export, better")
	js.checked(CheckFailure{})
	if len(js.Awaited()) != 0 {
		t.Fatalf("once its task is done: %v", js.Awaited())
	}
}
