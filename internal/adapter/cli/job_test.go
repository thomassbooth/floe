package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestWhatWaitingForAJobPrints(t *testing.T) {
	done := domain.Task{Name: "api", State: domain.TaskDone, Report: "GET /export"}
	stuck := domain.Task{Name: "button", State: domain.TaskStuck, Report: "which toolbar?"}
	stopped := domain.Task{Name: "docs", State: domain.TaskStopped, Report: "it was interrupted"}
	for _, tc := range []struct {
		tasks []domain.Task
		code  int
		out   string
	}{
		{[]domain.Task{done}, 0, "api: done\nGET /export\n\n"},
		{[]domain.Task{done, stuck, {Name: "review"}}, exitBlocked, "api: done\nGET /export\n\n"},
		// Whoever waited is not told again, so nothing may be missing.
		{[]domain.Task{stopped, stuck}, exitFailed, "button: stuck\nwhich toolbar?\n\n"},
	} {
		var out bytes.Buffer
		err := jobOutcome(&out, domain.Job{Tasks: tc.tasks})
		code := 0
		if err != nil {
			code = ExitCode(err)
		}
		if code != tc.code || out.String() != tc.out {
			t.Errorf("exits with %d (%v) and prints %q, want %d and %q", code, err, out.String(), tc.code, tc.out)
		}
	}
}

func TestAJobIsPrintedWithItsGoal(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	api := domain.Task{ID: 1, Name: "api", State: domain.TaskDone, Since: now, Agent: domain.Party{Pane: 2, Name: "server", Session: "work", Window: 2}}
	button := domain.Task{ID: 3, Name: "button", After: []domain.TaskID{1}, Since: now, Agent: domain.Party{Name: "css"}}
	job := domain.Job{Name: "csv-export", Goal: "People can download\nany report", Tasks: []domain.Task{api, button}}
	var out bytes.Buffer
	if err := printJob(&out, job, tasksOf([]domain.Job{job}), now); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"csv-export: waiting, 1 of 2 tasks done\nLeader: -\n\nGoal:\nPeople can download\nany report\n\nTASK", "button  css     -       waiting  0s   api    you"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := printJobs(&out, []domain.Job{job}, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 of 2  waiting  People can download any report\n") {
		t.Errorf("list:\n%s", out.String())
	}
}

func TestWhatWaitsToBeTriedAgainIsPrintedWithWhen(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	api := domain.Task{ID: 1, Name: "api", State: domain.TaskWorking, Since: now, TurnFailure: "overloaded", RetryAt: now.Add(2 * time.Minute), Agent: domain.Party{Name: "api"}}
	job := domain.Job{Name: "csv-export", Tasks: []domain.Task{api}}
	var out bytes.Buffer
	if err := printJob(&out, job, tasksOf([]domain.Job{job}), now); err != nil {
		t.Fatal(err)
	}
	if err := printJobs(&out, []domain.Job{job}, now.Add(90*time.Second)); err != nil {
		t.Fatal(err)
	}
	out.WriteString(taskText(jobTask{api, job, domain.ScopeIn(api, []domain.Job{job})}, "", now.Add(time.Hour)))
	for _, want := range []string{"csv-export: retrying in 2m, 0 of 1", "api   api    -       retrying in 2m  0s", "0 of 1  retrying in 30s", "api: retrying soon, as its turn failed: overloaded\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}
