package domain

import (
	"testing"
	"time"
)

func TestAJobWithANameIsForgottenOnlyAsAWhole(t *testing.T) {
	over, stopped := Task{ID: 1, State: TaskDone}, Task{ID: 2, State: TaskStopped}
	nobody := func(Task) bool { return false }
	second := func(t Task) bool { return t.ID == 2 }
	for name, tc := range map[string]struct {
		job    Job
		needed func(Task) bool
		want   bool
	}{
		"a task of one without a name":    {Job{Tasks: []Task{over, {ID: 2}}}, nobody, true},
		"one of which a task stopped":     {Job{Name: "x", Tasks: []Task{over, stopped}}, nobody, false},
		"one that is done":                {Job{Name: "x", Tasks: []Task{over, {ID: 2, State: TaskDone}}}, nobody, true},
		"one whose other task is awaited": {Job{Name: "x", Tasks: []Task{over, {ID: 2, State: TaskDone}}}, second, false},
		"one whose check has yet to run":  {Job{Name: "x", Tasks: []Task{over}, Criteria: []Criterion{{CriterionSpec: CriterionSpec{Check: "make"}}}}, nobody, false},
	} {
		if got := tc.job.expendable(over, tc.needed); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestAJobHandedOutDoesNotChangeWithTheJob(t *testing.T) {
	j := &Job{Name: "x", Crew: []Party{server}, Leader: lead, Tasks: []Task{{ID: 1, Agent: server, State: TaskWorking}}}
	before := j.copy()
	j.closed(server.Pane, &Jobs{}, taskT0.Add(time.Second))
	if j.Tasks[0].State != TaskStopped || j.Crew[0].Pane != 0 {
		t.Fatalf("got %+v", j)
	}
	if before.Tasks[0].State != TaskWorking || before.Tasks[0].Agent != server || before.Crew[0] != server {
		t.Errorf("the copy changed: %+v", before)
	}
}
