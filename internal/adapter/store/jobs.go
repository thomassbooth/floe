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

type (
	jobsData struct {
		Version int       `json:"version"`
		Jobs    []fileJob `json:"jobs"`
	}
	fileJob struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Task  string `json:"task"`
		State string `json:"state"`
		// Giver is missing for the user.
		Giver  *fileParty `json:"giver,omitempty"`
		Agent  fileParty  `json:"agent"`
		After  fileAfter  `json:"after,omitempty"`
		Since  time.Time  `json:"since"`
		Given  time.Time  `json:"given,omitzero"`
		Begun  time.Time  `json:"begun,omitzero"`
		Report string     `json:"report,omitempty"`
	}
	// fileAfter has the numbers of jobs. Floe up to 0.23 saved a single number.
	fileAfter []domain.JobID
	// fileParty has no session or window once that has closed.
	fileParty struct {
		Name    string `json:"name"`
		Session string `json:"session,omitempty"`
		Window  int    `json:"window,omitempty"`
	}
)

func (a *fileAfter) UnmarshalJSON(raw []byte) error {
	var one domain.JobID
	if json.Unmarshal(raw, &one) == nil {
		*a = fileAfter{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]domain.JobID)(a))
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

// Load reads the saved jobs. A missing file means there were none.
func (f *Jobs) Load() ([]domain.Job, error) {
	var out []domain.Job
	_, err := f.load(func(raw []byte) error {
		var d jobsData
		if err := json.Unmarshal(raw, &d); err != nil {
			return err
		}
		if d.Version != version {
			return fmt.Errorf("unknown version %d", d.Version)
		}
		jobs := make([]domain.Job, len(d.Jobs))
		for i, j := range d.Jobs {
			state, err := domain.ParseJobState(j.State)
			if err != nil {
				return err
			}
			jobs[i] = domain.Job{
				ID: domain.JobID(j.ID), Name: j.Name, Task: j.Task, State: state,
				Agent: j.Agent.domain(), After: j.After,
				Since: j.Since, Given: j.Given, Begun: j.Begun, Report: j.Report,
			}
			if j.Giver != nil {
				jobs[i].Giver = j.Giver.domain()
			}
		}
		out = jobs
		return nil
	})
	return out, err
}

// Save replaces the saved jobs.
func (f *Jobs) Save(jobs []domain.Job) error {
	d := jobsData{Version: version, Jobs: make([]fileJob, len(jobs))}
	for i, j := range jobs {
		d.Jobs[i] = fileJob{
			ID: int(j.ID), Name: j.Name, Task: j.Task, State: j.State.String(),
			Agent: toFileParty(j.Agent), After: j.After,
			Since: j.Since, Given: j.Given, Begun: j.Begun, Report: j.Report,
		}
		if !j.Giver.IsUser() {
			giver := toFileParty(j.Giver)
			d.Jobs[i].Giver = &giver
		}
	}
	return f.save(d)
}
