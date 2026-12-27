package store

import (
	"encoding/json"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

type (
	jobsDataV1 struct {
		Jobs []fileJobV1 `json:"jobs"`
	}
	fileJobV1 struct {
		fileTask
		Task string `json:"task"`
		// Giver is missing for the user.
		Giver *fileParty  `json:"giver"`
		After fileAfterV1 `json:"after"`
	}
	// fileAfterV1 has the numbers of jobs. Floe up to 0.23 saved a single number.
	fileAfterV1 []domain.TaskID
)

func (a *fileAfterV1) UnmarshalJSON(raw []byte) error {
	var one domain.TaskID
	if json.Unmarshal(raw, &one) == nil {
		*a = fileAfterV1{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]domain.TaskID)(a))
}

// parseJobsV1 puts together what floe then showed together: what a giver gave until
// all it had given before was over.
func parseJobsV1(raw []byte) ([]domain.Job, error) {
	var d jobsDataV1
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	var jobs []domain.Job
	last := make(map[fileParty]int) // the newest job of each giver
	for _, v1 := range d.Jobs {
		v1.fileTask.Prompt, v1.fileTask.After = v1.Task, v1.After
		task, err := v1.fileTask.domain()
		if err != nil {
			return nil, err
		}
		var giver fileParty // zero for the user
		if v1.Giver != nil {
			giver = *v1.Giver
		}
		i, ok := last[giver]
		if !ok || overBefore(jobs[i].Tasks, task.Given) {
			i = len(jobs)
			last[giver] = i
			jobs = append(jobs, domain.Job{ID: domain.JobID(i + 1), Leader: giver.domain()})
		}
		task.Job = jobs[i].ID
		jobs[i].Tasks = append(jobs[i].Tasks, task)
	}
	return jobs, nil
}

func overBefore(tasks []domain.Task, at time.Time) bool {
	for _, t := range tasks {
		if !t.Over() || t.Since.After(at) {
			return false
		}
	}
	return true
}
