package handover

import (
	"reflect"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// notPassedOn are the fields of a job and its tasks that the next server does without.
var notPassedOn = map[string]string{
	"CheckID":   "the check begins again",
	"Finder":    "the windows of reviewers close",
	"FinderDir": "the windows of reviewers close", "FinderLast": "the windows of reviewers close", "FinderRead": "the windows of reviewers close",
	"Scoping":  "git is asked again",
	"Checked":  "the check begins again",
	"Failing":  "the check begins again",
	"Pending":  "the check begins again",
	"Round":    "the review begins again",
	"NeedsYou": "it is worked out from the agent", "Quiet": "it is worked out from the agent", "AsksLeader": "it is worked out from the agent",
	"Queued": "it is worked out from the checks that run",
}

// fill sets all there is in v to something, and the pane of each party to this one.
func fill(v reflect.Value, pane domain.PaneID) {
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Unix(1000, 0).UTC()))
			return
		}
		if v.Type() == reflect.TypeFor[heard.Text]() {
			v.Set(reflect.ValueOf(heard.From(7, "x")))
			return
		}
		if v.Type() == reflect.TypeFor[domain.Party]() {
			v.Set(reflect.ValueOf(domain.Party{Pane: pane, Name: heard.From(7, "x"), Session: "x", Window: 1, Left: 7}))
			return
		}
		for i := range v.NumField() {
			if v.Field(i).CanSet() {
				fill(v.Field(i), pane)
			}
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), pane)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), pane)
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int:
		v.SetInt(1)
	case reflect.Int64:
		v.SetInt(int64(time.Second))
	case reflect.Uint, reflect.Uint64:
		v.SetUint(1)
	}
}

// What the file of the jobs leaves out has to be passed on beside it.
func TestTheNextServerKnowsAllOfAJob(t *testing.T) {
	t.Parallel()
	job := func(pane domain.PaneID) domain.Job {
		var j domain.Job
		fill(reflect.ValueOf(&j).Elem(), pane)
		j.Tasks[0].State = domain.TaskDone // or nobody would have heard of its end
		j.Criteria[0].Queued = false       // worked out from the checks that run
		j.Tasks[0].Reviews.Findings[0].By = domain.Party{}
		j.Dropped[0].Reviews.Findings[0].By = domain.Party{}
		return j
	}
	raw, err := encode(State{Handover: domain.Handover{Jobs: domain.HeldJobs{Jobs: []domain.Job{job(1)}}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	j := job(0) // A pane is found again by its session and window.
	compare := func(got, want reflect.Value) {
		for i := range want.NumField() {
			name := want.Type().Field(i).Name
			if name != "Tasks" && notPassedOn[name] == "" && !reflect.DeepEqual(got.Field(i).Interface(), want.Field(i).Interface()) {
				t.Errorf("%s.%s is %+v and was %+v", want.Type().Name(), name, got.Field(i), want.Field(i))
			}
		}
	}
	compare(reflect.ValueOf(got.Jobs.Jobs[0]), reflect.ValueOf(j))
	compare(reflect.ValueOf(got.Jobs.Jobs[0].Tasks[0]), reflect.ValueOf(j.Tasks[0]))
}
