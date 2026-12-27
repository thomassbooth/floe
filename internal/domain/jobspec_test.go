package domain

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func goodSpec() JobSpec {
	return JobSpec{
		Name: "csv-export", Goal: "People can download any report as CSV",
		Tasks: []TaskSpec{
			{Name: "api", Agent: []string{"codex"}, Prompt: "Add GET /export"},
			{Name: "button", Agent: []string{"claude"}, Prompt: "Add a button", After: []string{"api"}},
			{Name: "review", Agent: []string{"claude"}, Prompt: "Review both", After: []string{"api", "button"}},
		},
	}
}

func TestAGoodJobSpecHasNoMistakes(t *testing.T) {
	planned := goodSpec()
	planned.Tasks, planned.Leader = nil, []string{"claude", "--model", "opus"}
	for name, s := range map[string]JobSpec{"tasks": goodSpec(), "only a leader": planned} {
		if got := s.Validate(); len(got) > 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestJobSpecMistakes(t *testing.T) {
	tests := map[string]struct {
		change func(*JobSpec)
		task   int
		field  string
		text   string
	}{
		"no name":            {func(s *JobSpec) { s.Name = "" }, -1, "job", "has no name"},
		"long name":          {func(s *JobSpec) { s.Name = strings.Repeat("é", 41) }, -1, "job", "too long: use 40"},
		"hidden in name":     {func(s *JobSpec) { s.Name = "a\x1b[31mb" }, -1, "job", "do not show"},
		"spaces around name": {func(s *JobSpec) { s.Name = " a" }, -1, "job", "more spaces"},
		"no goal":            {func(s *JobSpec) { s.Goal = " \n" }, -1, "goal", "missing or empty"},
		"long goal":          {func(s *JobSpec) { s.Goal = strings.Repeat("a", maxAnswer+1) }, -1, "goal", "too long"},
		"leader is nothing":  {func(s *JobSpec) { s.Leader = []string{""} }, -1, "leader", "names no program"},
		"blank check":        {func(s *JobSpec) { s.Check = " " }, -1, "check", "missing or empty"},
		"nobody to plan":     {func(s *JobSpec) { s.Tasks = nil }, -1, "tasks", "no tasks and no leader"},
		"task without name":  {func(s *JobSpec) { s.Tasks[2].Name = "" }, 2, "name", "has no name"},
		"flag for a name":    {func(s *JobSpec) { s.Tasks[2].Name = "-x" }, 2, "name", "starts with a dash"},
		"two of a name":      {func(s *JobSpec) { s.Tasks[2].Name = "button"; s.Tasks[2].After = nil }, 2, "name", `two tasks called "button"`},
		"no agent":           {func(s *JobSpec) { s.Tasks[1].Agent = nil }, 1, "agent", "names no program"},
		"hidden in agent":    {func(s *JobSpec) { s.Tasks[1].Agent = []string{"a", "\x07"} }, 1, "agent", "control characters"},
		"no prompt":          {func(s *JobSpec) { s.Tasks[1].Prompt = "" }, 1, "prompt", "missing or empty"},
		"hidden in prompt":   {func(s *JobSpec) { s.Tasks[1].Prompt = "a\rb" }, 1, "prompt", "control characters"},
		"negative retry":     {func(s *JobSpec) { s.Tasks[0].Retry = Retry{Set: true, Times: -1} }, 0, "retry", "retry is -1"},
		"flag for a branch":  {func(s *JobSpec) { s.Tasks[0].Worktree = "--force" }, 0, "worktree", "cannot be a branch"},
		"after nothing":      {func(s *JobSpec) { s.Tasks[1].After = []string{"apo"} }, 1, "after", `"apo", which is no task`},
		"after itself":       {func(s *JobSpec) { s.Tasks[1].After = []string{"button"} }, 1, "after", "after itself"},
		"a circle":           {func(s *JobSpec) { s.Tasks[0].After = []string{"button"} }, 0, "after", `"api" after "button" after "api"`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := goodSpec()
			tt.change(&s)
			got := s.Validate()
			if len(got) != 1 || got[0].Task != tt.task || got[0].Field != tt.field || !strings.Contains(got[0].Text, tt.text) {
				t.Errorf("got %+v, want one in task %d, field %s: %s", got, tt.task, tt.field, tt.text)
			}
		})
	}
}

func TestEveryMistakeOfAJobSpecIsFound(t *testing.T) {
	s := JobSpec{Tasks: []TaskSpec{
		{Name: "a", After: []string{"b"}}, {Name: "b", After: []string{"a"}},
		{Name: "c", After: []string{"d"}}, {Name: "d", After: []string{"c", "gone"}},
	}}
	var got []string
	for _, m := range s.Validate() {
		got = append(got, fmt.Sprint(m.Task, m.Field))
	}
	want := "-1job -1goal 0agent 0prompt 1agent 1prompt 2agent 2prompt 3agent 3prompt 3after 0after 2after"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestNeverRetryingIsNotLeavingItOut(t *testing.T) {
	if got := (Retry{}).Max(); got != DefaultRetries {
		t.Errorf("left out, it is %d", got)
	}
	never := TaskSpec{Name: "a", Retry: Retry{Set: true}}
	if got := never.Retry.Max(); got != 0 {
		t.Errorf("0 is %d", got)
	}
	var wire bytes.Buffer
	var back TaskSpec
	if err := gob.NewEncoder(&wire).Encode(never); err != nil {
		t.Fatal(err)
	}
	if err := gob.NewDecoder(&wire).Decode(&back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(never, back) {
		t.Errorf("sent %+v, got %+v", never, back)
	}
}
