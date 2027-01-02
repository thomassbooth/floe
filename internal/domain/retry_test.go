package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// working is the job of export, led by lead, with api at work.
func working(t *testing.T, retry Retry) (*jobsAt, Task) {
	t.Helper()
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[1].Retry = retry
	api := js.applies(spec, lead, true).Tasks[1]
	js.Begin(api.ID, js.tick())
	return js, js.named("api")
}

// fails has api's turn fail, and returns how long it waits then.
func (js *jobsAt) fails(f TurnFailure, roll float64) (Task, time.Duration) {
	js.t.Helper()
	f.At = js.tick()
	js.TurnFailed(js.named("api").ID, f, roll, js.now)
	got := js.named("api")
	return got, got.RetryAt.Sub(js.now)
}

var overloaded = TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing}

func TestTheWaitsAfterFailedTurnsGrow(t *testing.T) {
	js, api := working(t, Retry{Set: true, Times: 20})
	for _, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute} {
		if got, wait := js.fails(overloaded, 0); wait != want || got.Status() != "retrying" || got.State != TaskWorking {
			t.Fatalf("waits %v as %s, want %v", wait, got.Status(), want)
		}
		js.Retried(api.ID)
	}
	if !js.TurnWentWell(api.ID) || js.TurnWentWell(api.ID) {
		t.Error("that a turn went well is news once")
	}
	got, wait := js.fails(overloaded, 1)
	if wait != 36*time.Second || got.Tries != 9 {
		t.Errorf("after one that went well it waits %v, tried %d times", wait, got.Tries)
	}
}

func TestATaskWaitsUntilItsLimitResets(t *testing.T) {
	js, api := working(t, Retry{})
	limited := TurnFailure{Why: heard.Outside("limit"), Kind: FailureLimited, Resets: js.now.Add(3 * time.Hour)}
	if got, _ := js.fails(limited, 0); !got.RetryAt.Equal(limited.Resets.Add(limitGrace)) {
		t.Errorf("goes on at %v", got.RetryAt)
	}
	js.Retried(api.ID)
	// One that is said to have reset long ago is no reason to ask at once.
	limited.Resets = js.now.Add(-time.Hour)
	if _, wait := js.fails(limited, 0); wait != time.Minute {
		t.Errorf("waits %v", wait)
	}
}

func TestFailedTurnsThatStopATask(t *testing.T) {
	for name, tc := range map[string]struct {
		retry Retry
		fails TurnFailure
		want  string
	}{
		"never":         {Retry{Set: true}, overloaded, "its turn failed: overloaded"},
		"no reset time": {Retry{}, TurnFailure{Why: heard.Outside("Used up."), Kind: FailureLimited}, "its turn failed: Used up. It did not say when its limit resets, so floe cannot wait for that"},
		"a far limit":   {Retry{}, TurnFailure{Why: heard.Outside("Used up."), Kind: FailureLimited, Resets: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)}, "its turn failed: Used up. It said that its limit resets more than 8 days from now, so floe does not wait for that"},
		"a person":      {Retry{}, TurnFailure{Why: heard.Outside("sign in"), Kind: FailureNeedsPerson}, "its turn failed: sign in"},
		"unknown":       {Retry{}, TurnFailure{}, "its turn failed: it did not say why"},
	} {
		js, _ := working(t, tc.retry)
		if got, _ := js.fails(tc.fails, 0); got.State != TaskStopped || got.Report.ForUser() != tc.want || got.Retrying() {
			t.Errorf("%s: %s, %q", name, got.State, got.Report)
		}
	}
}

func TestFailedChecksAndTurnsCountTogether(t *testing.T) {
	js, api := working(t, Retry{Set: true, Times: 2})
	js.says(api.Agent.Pane, "GET /export")
	js.checked(red)
	got, _ := js.fails(overloaded, 0)
	if !got.Retrying() || !strings.Contains(js.Resumption(got), "its check failed, with exit code 1") {
		t.Errorf("one that does not know how its check failed is told:\n%s", js.Resumption(got))
	}
	js.Retried(api.ID)
	js.ToldFailure(got)
	if says := js.Resumption(js.named("api")); !strings.Contains(says, `before your task "api" was finished. Go on`) || strings.Contains(says, "build it") {
		t.Errorf("it is told:\n%s", says)
	}
	got, _ = js.fails(overloaded, 0)
	want := "it was tried 3 times, and the last time its turn failed: overloaded. Before that, its check failed, with exit code 1"
	if got.State != TaskStopped || got.Report.ForUser() != want {
		t.Errorf("%s: %q", got.State, got.Report)
	}
	if told := js.Tidings(js.News(lead.Pane), nil, nil, time.Time{}); !strings.Contains(told, want) {
		t.Errorf("its leader is told:\n%s", told)
	}
}

func TestARetryThatIsCalledOffCostsNoTry(t *testing.T) {
	js, api := working(t, Retry{Set: true, Times: 1})
	for range 3 {
		if got, _ := js.fails(overloaded, 0); !got.Retrying() || got.Tries != 1 {
			t.Fatalf("got %+v", got)
		}
		js.CallOffRetry(api.ID)
		js.CallOffRetry(api.ID)
		if got := js.named("api"); got.Status() != "working" || got.Tries != 0 {
			t.Fatalf("got %+v", got)
		}
	}
}

func TestWhatStopsATaskThatWaitsToBeTriedAgain(t *testing.T) {
	js, api := working(t, Retry{})
	js.fails(overloaded, 0)
	if j := js.List()[0]; j.Status() != "retrying" || !j.RetryAt().Equal(js.named("api").RetryAt) || j.Ended() || js.News(lead.Pane) != nil {
		t.Errorf("while it waits: %s, %v", j.Status(), j.RetryAt())
	}
	saved := js.List()
	js.Closed(api.Agent.Pane, js.tick())
	if got := js.named("api"); got.Report.ForUser() != "its agent's window was closed. Before that, its turn failed: overloaded" || got.Retrying() {
		t.Errorf("got %+v", got)
	}
	js.Restore(saved, js.tick())
	if got := js.named("api"); got.State != TaskWorking || got.Retrying() || got.Recovery != CutOff {
		t.Errorf("after a restart: %+v", got)
	}
}

func TestATaskGivenByHandIsNotTriedAgain(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.Begin(api.ID, js.tick())
	if got, _ := js.fails(overloaded, 0); got.State != TaskStopped || got.Tries != 0 || got.Report.ForUser() != "its turn failed: overloaded" {
		t.Errorf("got %+v", got)
	}
}

func TestFloeLooksAgainAtATaskThatIsToBeTriedAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		times  int
		fails  TurnFailure
		resets time.Duration
		// after is when to look, or 0 for not at all.
		after time.Duration
	}{
		"soon":            {3, overloaded, 0, firstRetryWait},
		"in hours":        {3, TurnFailure{Why: heard.Outside("limit"), Kind: FailureLimited}, 5 * time.Hour, maxRetryLook},
		"it has no tries": {0, overloaded, 0, 0},
		"no use":          {3, TurnFailure{Why: heard.Outside("no credit")}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			js, api := working(t, Retry{Set: true, Times: tc.times})
			tc.fails.At = js.now
			if tc.resets != 0 {
				tc.fails.Resets = js.now.Add(tc.resets)
			}
			var want []Action
			if tc.after != 0 {
				want = look(js.now.Add(min(tc.after, maxRetryLook)))
			}
			wants(t, js.TurnFailed(api.ID, tc.fails, 0, js.now), want...)
		})
	}
	js, _ := working(t, Retry{})
	wants(t, js.TurnFailed(100, overloaded, 0, js.now))
}
