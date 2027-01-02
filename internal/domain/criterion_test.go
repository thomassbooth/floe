package domain

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func withCriteria() JobSpec {
	spec := export()
	spec.Check = ""
	spec.Criteria = []CriterionSpec{
		{Name: "export", Says: "GET /export returns the report as CSV", Check: "go test ./api", Before: BeforeFails},
		{Name: "tests", Check: "make test", Before: BeforePasses},
		{Name: "tone", Says: "Errors read as those of the print button"},
	}
	return spec
}

var (
	failed = Trial{Ran: true, Failure: red}
	passed = Trial{Ran: true}
)

// finish has each task of the newest job done in turn, with its check.
func (js *jobsAt) finish() {
	js.t.Helper()
	for range js.Tasks() {
		for _, t := range js.Tasks() {
			if next, ok := js.Next(t.Agent.Pane); ok && next.ID == t.ID {
				js.Begin(t.ID, js.tick())
				js.says(t.Agent.Pane, "ok")
				if got, _ := js.Task(t.ID); got.State == TaskChecking {
					js.checked(CheckFailure{})
				}
			}
		}
	}
}

func TestAJobIsNotAppliedUnlessItsChecksDoBeforeTheWorkWhatItSays(t *testing.T) {
	js := newJobsAt(t)
	plan, err := js.Plan(withCriteria(), Party{}, false)
	if err != nil || !slices.Equal(plan.Prove, []string{"export", "tests"}) {
		t.Fatalf("got %+v, %v", plan, err)
	}
	for want, trials := range map[string]map[string]Trial{
		`the check "export" was not run before the work`:                         {"tests": passed},
		`the check "export" passes already, before any work`:                     {"export": passed, "tests": passed},
		`the check "tests" fails already, before any work, with exit code 1`:     {"export": failed, "tests": failed},
		`the check "export" did not run to its end, as floe ended it, so floe`:   {"export": {Failure: CheckFailure{How: "as floe ended it"}}, "tests": passed},
		`the check "tests" did not run to its end, as a signal ended it: killed`: {"export": failed, "tests": {Failure: CheckFailure{How: "as a signal ended it: killed"}}},
	} {
		js.trials = trials
		js.wontApply(want, withCriteria(), Party{}, false)
	}
	js.trials = map[string]Trial{"export": failed, "tests": passed}
	j := js.applies(withCriteria(), Party{}, false)
	if len(j.Criteria) != 3 || j.Criteria[0].Before != BeforeFails || j.Status() != "waiting" {
		t.Errorf("got %+v", j)
	}
}

func TestTheChecksOfAJobRunInTurnAndAllOfThem(t *testing.T) {
	js := newJobsAt(t)
	js.trials = map[string]Trial{"export": failed, "tests": passed}
	js.applies(withCriteria(), Party{}, false)
	js.finish()

	first := js.check()
	if first.Command != "go test ./api" || !js.List()[0].Checking() {
		t.Fatalf("got %+v", first)
	}
	if checks, begun := js.ToCheck(); len(checks) != 1 || begun || !reflect.DeepEqual(checks[0], first) {
		t.Errorf("another began while the first ran: %+v", checks)
	}
	js.checked(red)
	if j := js.List()[0]; !j.Checking() || j.Status() != "checking" {
		t.Errorf("one failed, but the rest is still to run: %+v", j)
	}
	if second := js.check(); second.Command != "make test" || second.ID == first.ID {
		t.Fatalf("got %+v", second)
	}
	js.checked(CheckFailure{})
	j := js.List()[0]
	if !j.FailedCheck() || j.Status() != "failed" || len(j.Failed()) != 1 || j.Failed()[0].Name != "export" {
		t.Fatalf("got %+v", j)
	}
	if got := []string{j.Criteria[0].Status(), j.Criteria[1].Status(), j.Criteria[2].Status()}; !slices.Equal(got, []string{"failed", "passed", "no check"}) {
		t.Errorf("got %q", got)
	}
	report := j.CheckReport()
	for _, want := range []string{`the check "export" of the job "csv-export" failed, with exit code 1. It is to show: GET /export returns the report as CSV`, "go test ./api", "> FAIL"} {
		if !strings.Contains(report, want) {
			t.Errorf("no %q in:\n%s", want, report)
		}
	}
	if strings.Contains(report, "make test") {
		t.Errorf("it tells of one that passed:\n%s", report)
	}
}

func TestTheLeaderIsToldWhatHasToHoldAndWhatNoCheckShows(t *testing.T) {
	js := newJobsAt(t)
	js.trials = map[string]Trial{"export": failed, "tests": passed}
	spec := withCriteria()
	spec.Leader = []string{"claude"}
	j := js.applies(spec, Party{}, false)
	charge := j.Charge(Party{})
	for _, want := range []string{
		"The job is done once all of this holds",
		"- export: GET /export returns the report as CSV (by the check: go test ./api)",
		"- tests, by the check: make test",
		"- tone: Errors read as those of the print button (no check shows this: judge it)",
	} {
		if !strings.Contains(charge, want) {
			t.Errorf("no %q in:\n%s", want, charge)
		}
	}
	js.finish()
	js.check()
	js.checked(CheckFailure{})
	js.check()
	js.checked(CheckFailure{})
	outcome := js.List()[0].Outcome()
	for _, want := range []string{"and its 2 checks passed", "No check shows these, which are part of it:\n- tone: Errors read as those of the print button\nJudge whether"} {
		if !strings.Contains(outcome, want) {
			t.Errorf("no %q in:\n%s", want, outcome)
		}
	}
}

func TestACheckIsOnlyTriedBeforeTheWorkIfItIsNewAndNoneHasBegun(t *testing.T) {
	js := newJobsAt(t)
	js.trials = map[string]Trial{"export": failed, "tests": passed}
	js.applies(withCriteria(), Party{}, false)

	// What was shown of them still holds, also in other words.
	js.trials = nil
	again := withCriteria()
	again.Criteria[0].Says = "The API has an export"
	plan, err := js.Plan(again, Party{}, false)
	if err != nil || len(plan.Prove) != 0 || !plan.Reworded {
		t.Fatalf("got %+v, %v", plan, err)
	}
	if j := js.applies(again, Party{}, false); j.Criteria[0].Says != "The API has an export" {
		t.Errorf("got %+v", j.Criteria)
	}

	changed := withCriteria()
	changed.Criteria[1].Check = "make check"
	if plan, err := js.Plan(changed, Party{}, false); err != nil || !slices.Equal(plan.Prove, []string{"tests"}) {
		t.Fatalf("got %+v, %v", plan, err)
	}
	api, _ := js.Find("api", 0)
	js.Begin(api.ID, js.tick())
	js.wontApply(`the check "tests" is new or has changed, and the job's work has begun`, changed, Party{}, false)
	changed.Criteria[1].Before = BeforeAny
	if j := js.applies(changed, Party{}, false); j.Criteria[1].Check != "make check" {
		t.Errorf("got %+v", j.Criteria)
	}
}

func TestWhatIsWrongWithCriteria(t *testing.T) {
	spec := withCriteria()
	spec.Check = "make test"
	spec.Criteria = append(spec.Criteria,
		CriterionSpec{Name: "tone", Check: "true"},
		CriterionSpec{Name: "empty"},
		CriterionSpec{Name: "unrun", Says: "It is fast", Before: BeforeFails},
		CriterionSpec{Name: "-flag", Check: "true"},
	)
	var got []string
	for _, m := range spec.Validate() {
		got = append(got, m.Field+": "+m.Text)
	}
	for _, want := range []string{
		"check: the job has a check and criteria as well",
		`criteria[3].name: there are two criteria called "tone"`,
		`criteria[4]: the criterion "empty" is empty`,
		`criteria[5].before: the criterion "unrun" has a before, but no check`,
		`criteria[6].name: the name "-flag" starts with a dash`,
	} {
		if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("no %q in:\n%s", want, strings.Join(got, "\n"))
		}
	}
	if len(got) != 5 {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestACheckThatWasCutOffRunsAgainWithThoseAfterIt(t *testing.T) {
	js := newJobsAt(t)
	js.trials = map[string]Trial{"export": failed, "tests": passed}
	js.applies(withCriteria(), Party{}, false)
	js.finish()
	js.check()
	js.checked(red)
	js.check()

	saved := js.List()
	js.Restore(saved, js.tick())
	j := js.List()[0]
	if got := []string{j.Criteria[0].Status(), j.Criteria[1].Status()}; !slices.Equal(got, []string{"failed", "not run"}) || !j.Checking() {
		t.Errorf("got %q of %+v", got, j)
	}
	if c := js.check(); c.Command != "make test" {
		t.Errorf("got %+v", c)
	}
	if saved[0].Criteria[1].State != CheckRunning {
		t.Error("it changed what a copy of the job holds")
	}
}
