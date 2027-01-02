package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// boxedWindow says "evil" wherever a program in a sandbox gets to say something. It is filled
// by reflection, so that a new field of a window or an agent is tried as well.
func boxedWindow(t *testing.T, kind domain.SandboxKind, mark domain.SandboxMark) domain.WindowInfo {
	t.Helper()
	var w domain.WindowInfo
	sayEvil(t, reflect.ValueOf(&w).Elem())
	w.SessionName, w.Window, w.Pane = "main", 2, 7 // a session's name is the user's
	w.Sandbox, w.Mark = domain.Sandbox{Kind: kind, Group: 7}, mark
	w.Agent.State = domain.AgentBlocked
	return w
}

func sayEvil(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Interface().(type) {
	case heard.Text:
		v.Set(reflect.ValueOf(heard.From(7, "evil")))
		return
	case heard.Heard[*domain.Question]:
		v.Set(reflect.ValueOf(heard.From(7, &domain.Question{ID: "evil", Items: []domain.QuestionItem{{Text: "evil"}}})))
		return
	case time.Time:
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString("evil")
	case reflect.Struct:
		for i := range v.NumField() {
			switch v.Type().Field(i).Name {
			case "Session", "Commit", "Base", "First", "Tip":
				continue // the user names those, and git
			case "Left":
				if v.Field(i).Kind() == reflect.Int {
					continue // a sandbox, as a number
				}
			}
			if !v.Type().Field(i).IsExported() {
				t.Fatalf("a %s has to be filled by name", v.Type())
			}
			sayEvil(t, v.Field(i))
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		sayEvil(t, v.Index(0))
	case reflect.Map, reflect.Pointer, reflect.Interface:
		t.Fatalf("a %s has to be filled by name", v.Type())
	}
}

func TestAnAgentOutsideIsToldNothingThatASandboxSays(t *testing.T) {
	t.Parallel()
	plain := domain.WindowInfo{SessionName: "main", Window: 1, Pane: 1, Label: heard.Outside("login"), Agent: domain.Agent{
		Kind: "mine", State: domain.AgentWorking, About: heard.Outside("Fixing the login"),
		Subagents: []domain.Subagent{{ID: "a1", Kind: "scout", State: domain.AgentWorking}},
	}}
	named := boxedWindow(t, domain.SandboxBorn, domain.MarkSandboxed)
	named.Label, named.Agent.Kind = heard.Outside("the user's name"), "claude"
	windows := []domain.WindowInfo{plain, boxedWindow(t, domain.SandboxBorn, domain.MarkSandboxed), boxedWindow(t, domain.SandboxGuest, domain.MarkGuest), named}
	for _, asJSON := range []bool{false, true} {
		var out, notes bytes.Buffer
		if err := listTo(&out, &notes, windows, asJSON, true, time.Now()); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "evil") {
			t.Errorf("an agent outside reads what a sandbox says:\n%s", &out)
		}
		for _, want := range []string{"login", "mine", "sandboxed", "guest", "blocked", "the user's name", "claude"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("it is not told %q:\n%s", want, &out)
			}
		}
		if strings.Count(notes.String(), "--sandbox-text") != 1 {
			t.Errorf("how to see it: %q", &notes)
		}
		if asJSON {
			var list []agentJSON
			if err := json.Unmarshal(out.Bytes(), &list); err != nil || list[0].TextLeftOut || !list[1].TextLeftOut || len(list[0].Subagents) != 1 || list[0].Subagents[0].Kind != "scout" {
				t.Errorf("got %+v, %v", list, err)
			}
		}

		out.Reset()
		notes.Reset()
		if err := listTo(&out, &notes, windows, asJSON, false, time.Now()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "evil") || !strings.Contains(out.String(), "sandboxed") || notes.Len() > 0 {
			t.Errorf("the user is told:\n%s%s", &out, &notes)
		}
	}
	if windows[1].Agent.Subagents[0].ID != "evil" {
		t.Error("the windows themselves were changed")
	}
}

// boxedJob says "evil" wherever a job in a sandbox has anything to say, and the user's in the
// two things that are floe's own.
func boxedJob(t *testing.T) domain.Job {
	t.Helper()
	var j domain.Job
	sayEvil(t, reflect.ValueOf(&j).Elem())
	j.ID, j.Sandbox, j.State, j.Why = 3, true, domain.JobPaused, "paused by you"
	at := time.Now().Add(-time.Hour)
	j.Begun, j.Since = at, at
	j.Criteria = append(j.Criteria, j.Criteria[0])
	j.Criteria[1].Name = ""
	for i := range j.Criteria {
		c := &j.Criteria[i]
		c.State, c.Before = domain.CheckFailed, domain.BeforeFails
		c.Trial, c.Run = evilRun(c.Trial, at), evilRun(c.Run, at)
	}
	j.Dropped[0].At, j.Answers[0].At, j.Answers[0].StuckAt = at, at, at
	j.Answers[0].Decided.How = domain.AppliedFile
	t1 := j.Tasks[0]
	j.Tasks = nil
	for i, state := range []domain.TaskState{domain.TaskStopped, domain.TaskStuck, domain.TaskDone, domain.TaskWorking, domain.TaskReviewing} {
		task := t1
		task.ID, task.Job, task.State, task.Since, task.Begun, task.Inside, task.Sandbox = domain.TaskID(40+i), 3, state, at, at, true, true
		task.Agent.Window, task.Run = 2, evilRun(task.Run, at)
		task.Looked.At, task.Breaches.Frozen = at, 1
		if state == domain.TaskWorking {
			task.RetryAt = at
		}
		task.Reviews.Outcome, task.Reviews.Counted, task.Reviews.Rounds, task.Reviews.At = domain.ReviewMissed, 1, 1, at
		task.Reviews.Findings[0].Run = evilRun(task.Reviews.Findings[0].Run, at)
		j.Tasks = append(j.Tasks, task)
	}
	return j
}

func evilRun(r domain.CheckRun, at time.Time) domain.CheckRun {
	r.Ended, r.Exited = at, false
	return r
}

// said is all that the commands about tasks and jobs print of a job, in each form.
func said(t *testing.T, j domain.Job, outsider bool) string {
	t.Helper()
	var b strings.Builder
	anyLeft := false
	tell := func(r domain.Result) (domain.Result, []domain.Job) {
		all := []domain.Job{j}
		if !outsider {
			return r, all
		}
		r, all, left := toldOutside(r, all)
		anyLeft = anyLeft || left
		return r, all
	}
	keep := func(text string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(text + "\n")
	}
	var w Words
	for _, asJSON := range []bool{false, true} {
		_, all := tell(domain.Result{})
		keep(w.Jobs(all, asJSON))
		keep(w.Tasks(all, asJSON))
		r, all := tell(domain.Result{Jobs: []domain.Job{j}})
		keep(w.Job(r, all, asJSON))
		for _, task := range j.Tasks {
			r, all := tell(domain.Result{Task: &task, Jobs: []domain.Job{j}})
			keep(w.Task(r, all, asJSON))
			if err := unfinished("task", *r.Task); err != nil {
				b.WriteString(err.Error() + "\n")
			}
		}
	}
	r, all := tell(domain.Result{Jobs: []domain.Job{j}})
	keep(w.Proof(r))
	if err := printHeld(&b, r.Jobs[0], tasksOf(all), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := jobOutcome(&b, r.Jobs[0]); err != nil {
		b.WriteString(err.Error() + "\n")
	}
	b.WriteString(r.Jobs[0].Outcome())
	if anyLeft != outsider {
		t.Errorf("it says that something is left out: %v", anyLeft)
	}
	return b.String()
}

func TestAnAgentOutsideIsToldNothingThatAJobInASandboxSays(t *testing.T) {
	t.Parallel()
	j := boxedJob(t)
	if out := said(t, j, true); strings.Contains(out, "evil") {
		for line := range strings.Lines(out) {
			if strings.Contains(line, "evil") {
				t.Errorf("an agent outside reads: %s", line)
			}
		}
	} else if !strings.Contains(out, "#3") || !strings.Contains(out, "#41") || !strings.Contains(out, "stuck") || !strings.Contains(out, leftOut) {
		t.Errorf("it is not told how the job is:\n%s", out)
	}
	if out := said(t, j, false); strings.Count(out, "evil") < 100 {
		t.Errorf("the user is told:\n%s", out)
	}
	if j.Tasks[0].Name != "evil" || j.Criteria[0].Says != "evil" || j.Dropped[0].Reviews.Findings[0].Problem != "evil" || j.Answers[0].Items[0].Text != "evil" {
		t.Error("the job itself was changed")
	}
}

// A job of the user's has an agent in a sandbox for one of its tasks, and a task that was given
// from inside. Only what those say is left out, and what the user wrote stays.
func TestAnAgentOutsideReadsTheRestOfAJobWithATaskInASandbox(t *testing.T) {
	t.Parallel()
	boxed := domain.Task{ID: 5, Job: 1, Name: "api", Prompt: "write the api", Check: "go test", State: domain.TaskDone, Sandbox: true,
		Agent: domain.Party{Pane: 7, Name: heard.From(7, "evil"), Session: "main", Window: 2}, Report: heard.From(7, "evil"),
		Run: domain.CheckRun{Ended: time.Now(), Exited: true, Sandbox: true, Output: "/evil"}}
	plain := domain.Task{ID: 6, Job: 1, Name: "page", Prompt: "write the page", State: domain.TaskDone, Agent: domain.Party{Pane: 1, Name: heard.Outside("pages"), Session: "main", Window: 1}, Report: heard.Outside("the page is there")}
	given := domain.Task{ID: 7, Job: 1, Name: "evil", Prompt: "evil", State: domain.TaskDone, Inside: true, Agent: boxed.Agent, Report: heard.From(7, "evil")}
	out := said(t, domain.Job{ID: 1, Name: "export", Goal: "CSV", Tasks: []domain.Task{boxed, plain, given}}, true)
	if strings.Contains(out, "evil") {
		t.Errorf("it reads what the sandbox says:\n%s", out)
	}
	for _, want := range []string{"export", "CSV", "api", "write the api", "go test", "main:2", "pages", "the page is there", "#7"} {
		if !strings.Contains(out, want) {
			t.Errorf("it is not told %q:\n%s", want, out)
		}
	}
	if _, left := withoutSandboxJobs([]domain.Job{{ID: 1, Name: "export", Tasks: []domain.Task{plain}}}); left {
		t.Error("something is left out of a job that has nothing from a sandbox")
	}
}

func TestWhatAnAgentInASandboxAsksIsLeftOutOfAWait(t *testing.T) {
	t.Parallel()
	a := claudeIn(domain.AgentBlocked)
	a.Message = heard.From(7, "evil")
	if err := blockedError(guarded(a)); strings.Contains(err.Error(), "evil") || !strings.Contains(err.Error(), "--sandbox-text") {
		t.Errorf("an agent outside is told: %v", err)
	}
	a.Message = heard.Outside("Run make?")
	if err := blockedError(guarded(a)); !strings.Contains(err.Error(), "Run make?") {
		t.Errorf("of an agent outside it is told: %v", err)
	}
}

func TestStepsInASandboxAreKeptFromAnAgentOutside(t *testing.T) {
	t.Parallel()
	windows := []domain.WindowInfo{{Pane: 1}, boxedWindow(t, domain.SandboxBorn, domain.MarkSandboxed)}
	for pane, want := range map[domain.PaneID]bool{1: true, 7: false, 0: false, 9: false} {
		if got := knownOutside(pane, windows); got != want {
			t.Errorf("pane %d is known to be outside: %v", pane, got)
		}
	}
}

func TestWhoReadsTheListIsKnown(t *testing.T) {
	t.Parallel()
	agents := []domain.WindowInfo{{Pane: 3, Agent: claudeIn(domain.AgentIdle)}, {Pane: 4}}
	apart := func() bool { return true }
	for what, tc := range map[string]struct {
		opts    Options
		conn    serverConn
		started bool
		want    bool
	}{
		"at the user's prompt":             {conn: serverConn{here: 4}, want: false},
		"outside of floe":                  {want: false},
		"from an agent outside of floe":    {started: true, want: true},
		"in an agent's window":             {conn: serverConn{here: 3}, want: true},
		"in an agent's window, unknown":    {conn: serverConn{lost: errors.New("lost")}, want: true},
		"in a sandbox that is not floe's":  {opts: Options{Apart: apart}, want: true},
		"in a sandbox that floe speaks to": {opts: Options{Gate: true, Apart: apart}, conn: serverConn{here: 3}, started: true, want: false},
	} {
		if got := (&App{opts: tc.opts}).forAgentOutside(&tc.conn, agents, func() bool { return tc.started }); got != tc.want {
			t.Errorf("%s: an agent outside reads it: %v", what, got)
		}
	}

	args := map[int][]string{
		1: {"-zsh"}, 2: {"/opt/homebrew/bin/claude", "--resume"}, 3: {"node", "/usr/lib/node_modules/@google/gemini-cli/bundle/gemini.js"},
		4: {"/opt/bin/floe", "server", "--ready-fd=3"}, 5: {"make", "agents"}, 6: nil,
	}
	for _, tc := range []struct {
		above []int
		want  bool
	}{
		{[]int{1, 5, 6}, false}, {[]int{1, 2}, true}, {[]int{1, 3, 1}, true}, {nil, false},
		// The server was started from an agent's shell, and this is a shell of the user's in it.
		{[]int{1, 4, 2}, false}, {[]int{2, 4}, true},
	} {
		var above []observed.Process
		for _, pid := range tc.above {
			above = append(above, observed.Process{PID: pid})
		}
		if got := belowAgent(above, func(pid int) []string { return args[pid] }); got != tc.want {
			t.Errorf("below %v: %v", tc.above, got)
		}
	}
}
