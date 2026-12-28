package store

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// Jobs is the file with the jobs that agents were given. It is not safe for
// concurrent use.
type Jobs struct {
	kept
}

// NewJobs returns the jobs file that goes with the sessions file at path,
// without reading it.
func NewJobs(sessions string) *Jobs {
	return &Jobs{kept{path: filepath.Join(filepath.Dir(sessions), "jobs.json"), what: "jobs"}}
}

// jobsVersion is that of the file of jobs. In version 1 what is a task now was a
// job, and which of them belonged together was not saved. In version 2 a job had one
// check at most, and no criteria.
const jobsVersion = 3

type (
	jobsData struct {
		Version int       `json:"version"`
		Jobs    []fileJob `json:"jobs"`
	}
	fileJob struct {
		ID   int    `json:"id"`
		Name string `json:"name,omitempty"`
		Goal string `json:"goal,omitempty"`
		// Leader is missing for a job without one.
		Leader   *fileParty      `json:"leader,omitempty"`
		Criteria []fileCriterion `json:"criteria,omitempty"`
		// Check, CheckState and Failure are only read, from version 2.
		Check      string       `json:"check,omitempty"`
		CheckState string       `json:"check_state,omitempty"`
		Failure    *fileFailure `json:"check_failure,omitempty"`
		// Told is missing in files from before it was saved. A job that was over counts as told then.
		Told   *bool    `json:"told,omitempty"`
		Dir    string   `json:"dir,omitempty"`
		Frozen []string `json:"frozen,omitempty"`
		// Decisions are what was settled before the work.
		Decisions []string `json:"decisions,omitempty"`
		// SetBy is missing for a job that has none of the three, and for one from before it was saved.
		SetBy *fileAuthors `json:"set_by,omitempty"`
		// Bases are the commits that tasks which were dropped began from, by worktree.
		Bases []fileBase `json:"bases,omitempty"`
		Tasks []fileTask `json:"tasks"`
	}
	fileBase struct {
		Worktree string `json:"worktree"`
		Dir      string `json:"dir,omitempty"`
		Base     string `json:"base"`
	}
	// fileAuthors says who last set each, "user" or "agent".
	fileAuthors struct {
		Criteria  string `json:"criteria,omitempty"`
		Frozen    string `json:"frozen,omitempty"`
		Decisions string `json:"decisions,omitempty"`
	}
	fileTask struct {
		ID     int             `json:"id"`
		Name   string          `json:"name"`
		Prompt string          `json:"prompt"`
		State  string          `json:"state"`
		Agent  fileParty       `json:"agent"`
		After  []domain.TaskID `json:"after,omitempty"`
		Since  time.Time       `json:"since"`
		Given  time.Time       `json:"given,omitzero"`
		Begun  time.Time       `json:"begun,omitzero"`
		Report string          `json:"report,omitempty"`
		// The rest are of a task from a job file. Retry is missing if that left it out.
		Filed    string       `json:"filed,omitempty"`
		Command  []string     `json:"command,omitempty"`
		Worktree string       `json:"worktree,omitempty"`
		Dir      string       `json:"dir,omitempty"`
		Check    string       `json:"check,omitempty"`
		Retry    *int         `json:"retry,omitempty"`
		Tries    int          `json:"tries,omitempty"`
		Failure  *fileFailure `json:"check_failure,omitempty"`
		Touches  []string     `json:"touches,omitempty"`
		// Base is the commit that its worktree was at when it began.
		Base string `json:"base,omitempty"`
		// First is the commit that the work in its worktree began from, if a task before it did.
		First string `json:"first,omitempty"`
		// Tip is the commit that its branch was at when floe found it done.
		Tip string `json:"tip,omitempty"`
	}
	fileCriterion struct {
		Name   string `json:"name,omitempty"`
		Says   string `json:"says,omitempty"`
		Check  string `json:"check,omitempty"`
		Before string `json:"before,omitempty"`
		// CheckState is missing for a check that is still to run, or that no floe ran.
		CheckState string       `json:"check_state,omitempty"`
		Failure    *fileFailure `json:"check_failure,omitempty"`
	}
	// fileFailure is missing for a check that did not fail.
	fileFailure struct {
		How    string `json:"how"`
		Output string `json:"output,omitempty"`
		Scope  bool   `json:"scope,omitempty"`
	}
	// fileParty has no session or window once that has closed.
	fileParty struct {
		Name    string `json:"name"`
		Session string `json:"session,omitempty"`
		Window  int    `json:"window,omitempty"`
	}
)

var checkStates = map[domain.CheckState]string{
	domain.CheckRunning: "running", domain.CheckFailed: "failed", domain.CheckOver: "over",
}

func parseCheckState(s string) (domain.CheckState, error) {
	if s == "" {
		return domain.CheckDue, nil
	}
	for state, name := range checkStates {
		if name == s {
			return state, nil
		}
	}
	return 0, fmt.Errorf("unknown check state %q", s)
}

func toFileFailure(f domain.CheckFailure) *fileFailure {
	if !f.Failed() {
		return nil
	}
	return &fileFailure{How: f.How, Output: f.Output, Scope: f.Scope}
}

func (f *fileFailure) domain() domain.CheckFailure {
	if f == nil {
		return domain.CheckFailure{}
	}
	return domain.CheckFailure{How: f.How, Output: f.Output, Scope: f.Scope}
}

func toFileParty(p domain.Party) fileParty {
	if p.Pane == 0 {
		return fileParty{Name: p.Name}
	}
	return fileParty{Name: p.Name, Session: p.Session, Window: int(p.Window)}
}

func (p fileParty) domain() domain.Party {
	return domain.Party{Name: p.Name, Session: p.Session, Window: domain.WindowID(p.Window)}
}

func toFileAuthors(a domain.Authors) *fileAuthors {
	if a == (domain.Authors{}) {
		return nil
	}
	return &fileAuthors{Criteria: a.Criteria.String(), Frozen: a.Frozen.String(), Decisions: a.Decisions.String()}
}

func (a *fileAuthors) domain() (domain.Authors, error) {
	if a == nil {
		return domain.Authors{}, nil
	}
	var out domain.Authors
	into := []*domain.Author{&out.Criteria, &out.Frozen, &out.Decisions}
	for i, name := range []string{a.Criteria, a.Frozen, a.Decisions} {
		by, ok := domain.ParseAuthor(name)
		if !ok {
			return domain.Authors{}, fmt.Errorf("unknown author %q", name)
		}
		*into[i] = by
	}
	return out, nil
}

// toFileLeader is nil for the user.
func toFileLeader(p domain.Party) *fileParty {
	if p.IsUser() {
		return nil
	}
	leader := toFileParty(p)
	return &leader
}

func (p *fileParty) leader() domain.Party {
	if p == nil {
		return domain.Party{}
	}
	return p.domain()
}

func (t fileTask) domain() (domain.Task, error) {
	state, err := domain.ParseTaskState(t.State)
	var retry domain.Retry
	if t.Retry != nil {
		retry = domain.Retry{Set: true, Times: *t.Retry}
	}
	return domain.Task{
		ID: domain.TaskID(t.ID), Name: t.Name, Prompt: t.Prompt, State: state,
		Agent: t.Agent.domain(), After: t.After,
		Since: t.Since, Given: t.Given, Begun: t.Begun, Report: t.Report,
		Filed: t.Filed, Command: t.Command, Worktree: t.Worktree, Dir: t.Dir, Check: t.Check, Retry: retry,
		Tries: t.Tries, Failure: t.Failure.domain(), Touches: t.Touches, Base: t.Base, First: t.First, Tip: t.Tip,
	}, err
}

// Load reads the saved jobs. A missing file means there were none.
func (f *Jobs) Load() ([]domain.Job, error) {
	var out []domain.Job
	_, err := f.load(func(raw []byte) error {
		var d struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			return err
		}
		var err error
		switch d.Version {
		case 1:
			out, err = parseJobsV1(raw)
		case 2, jobsVersion:
			out, err = parseJobs(raw)
		default:
			err = fmt.Errorf("unknown version %d", d.Version)
		}
		return err
	})
	return out, err
}

func parseJobs(raw []byte) ([]domain.Job, error) {
	var d jobsData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	jobs := make([]domain.Job, len(d.Jobs))
	for i, j := range d.Jobs {
		if j.Check != "" && len(j.Criteria) == 0 {
			j.Criteria = []fileCriterion{{Check: j.Check, CheckState: j.CheckState, Failure: j.Failure}}
		}
		jobs[i] = domain.Job{
			ID: domain.JobID(j.ID), Name: j.Name, Goal: j.Goal, Leader: j.Leader.leader(), Dir: j.Dir,
			Told: j.Told == nil || *j.Told, Frozen: j.Frozen, Decisions: j.Decisions,
		}
		var err error
		if jobs[i].Authors, err = j.SetBy.domain(); err != nil {
			return nil, err
		}
		for _, b := range j.Bases {
			jobs[i].Bases = append(jobs[i].Bases, domain.TreeBase(b))
		}
		for _, c := range j.Criteria {
			state, err := parseCheckState(c.CheckState)
			if err != nil {
				return nil, err
			}
			before, ok := domain.ParseBefore(c.Before)
			if !ok && c.Before != "" {
				return nil, fmt.Errorf("unknown before %q", c.Before)
			}
			jobs[i].Criteria = append(jobs[i].Criteria, domain.Criterion{
				CriterionSpec: domain.CriterionSpec{Name: c.Name, Says: c.Says, Check: c.Check, Before: before},
				State:         state, Failure: c.Failure.domain(),
			})
		}
		for _, t := range j.Tasks {
			task, err := t.domain()
			if err != nil {
				return nil, err
			}
			task.Job = jobs[i].ID
			jobs[i].Tasks = append(jobs[i].Tasks, task)
		}
	}
	return jobs, nil
}

// Save replaces the saved jobs.
func (f *Jobs) Save(jobs []domain.Job) error {
	d := jobsData{Version: jobsVersion, Jobs: make([]fileJob, len(jobs))}
	for i, j := range jobs {
		d.Jobs[i] = fileJob{
			ID: int(j.ID), Name: j.Name, Goal: j.Goal, Leader: toFileLeader(j.Leader), Dir: j.Dir, Tasks: make([]fileTask, len(j.Tasks)),
			Told: &jobs[i].Told, Frozen: j.Frozen, Decisions: j.Decisions, SetBy: toFileAuthors(j.Authors),
		}
		for _, b := range j.Bases {
			d.Jobs[i].Bases = append(d.Jobs[i].Bases, fileBase(b))
		}
		for _, c := range j.Criteria {
			d.Jobs[i].Criteria = append(d.Jobs[i].Criteria, fileCriterion{
				Name: c.Name, Says: c.Says, Check: c.Check, Before: c.Before.String(),
				CheckState: checkStates[c.State], Failure: toFileFailure(c.Failure),
			})
		}
		for k, t := range j.Tasks {
			d.Jobs[i].Tasks[k] = fileTask{
				ID: int(t.ID), Name: t.Name, Prompt: t.Prompt, State: t.State.String(),
				Agent: toFileParty(t.Agent), After: t.After,
				Since: t.Since, Given: t.Given, Begun: t.Begun, Report: t.Report,
				Filed: t.Filed, Command: t.Command, Worktree: t.Worktree, Dir: t.Dir, Check: t.Check,
				Tries: t.Tries, Failure: toFileFailure(t.Failure), Touches: t.Touches, Base: t.Base, First: t.First, Tip: t.Tip,
			}
			if t.Retry.Set {
				d.Jobs[i].Tasks[k].Retry = &t.Retry.Times
			}
		}
	}
	return f.save(d)
}
