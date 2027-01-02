package store

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// randomValue fills whatever it is given by reflection, so that a field added later is
// covered from that day on. About a third of it stays zero.
type randomValue struct {
	r *rand.Rand
	// most is the highest value of each kind of number that has names in the file.
	most map[reflect.Type]int64
}

func (g randomValue) fill(v reflect.Value) {
	switch v.Type() {
	case reflect.TypeFor[time.Time]():
		if g.r.IntN(3) > 0 {
			v.Set(reflect.ValueOf(time.Unix(g.r.Int64N(4e9), g.r.Int64N(1e9)).UTC()))
		}
		return
	case reflect.TypeFor[heard.Text]():
		var text string
		g.fill(reflect.ValueOf(&text).Elem())
		v.Set(reflect.ValueOf(heard.From([]heard.Sandbox{heard.Nowhere, heard.Unknown, 7}[g.r.IntN(3)], text)))
		return
	case reflect.TypeFor[time.Duration]():
		// A run is saved to the millisecond.
		v.SetInt(g.r.Int64N(1e6) * int64(time.Millisecond))
		return
	}
	if most, ok := g.most[v.Type()]; ok {
		v.Set(reflect.ValueOf(g.r.Int64N(most + 1)).Convert(v.Type()))
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			g.fill(v.Field(i))
		}
	case reflect.Slice:
		if n := g.r.IntN(3); n > 0 {
			v.Set(reflect.MakeSlice(v.Type(), n, n))
			for i := range n {
				g.fill(v.Index(i))
			}
		}
	case reflect.Map:
		if n := g.r.IntN(3); n > 0 {
			v.Set(reflect.MakeMap(v.Type()))
			for range n {
				key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
				g.fill(key)
				g.fill(value)
				v.SetMapIndex(key, value)
			}
		}
	case reflect.String:
		for range g.r.IntN(4) {
			parts := []string{"a", " ", "\n", "\t", `"`, `\`, "é", "😀", "\u2028", "<&>", "null", "\x00", "\x1b", "/"}
			v.SetString(v.String() + parts[g.r.IntN(len(parts))])
		}
	case reflect.Bool:
		v.SetBool(g.r.IntN(2) == 0)
	case reflect.Int, reflect.Int64:
		if g.r.IntN(3) > 0 {
			v.SetInt(g.r.Int64N(2000) - 100)
		}
	default:
		if !v.CanUint() {
			panic(fmt.Sprintf("no random %s", v.Type()))
		}
		v.SetUint(g.r.Uint64N(1000))
	}
}

// firstDifference names the field in which two values differ, or is "".
func firstDifference(at string, got, want reflect.Value) string {
	if reflect.DeepEqual(got.Interface(), want.Interface()) {
		return ""
	}
	switch {
	case want.Kind() == reflect.Struct && want.Type() != reflect.TypeFor[time.Time]():
		for i := range want.NumField() {
			if d := firstDifference(at+"."+want.Type().Field(i).Name, got.Field(i), want.Field(i)); d != "" {
				return d
			}
		}
	case want.Kind() == reflect.Slice && got.Len() == want.Len():
		for i := range want.Len() {
			if d := firstDifference(at+"[]", got.Index(i), want.Index(i)); d != "" {
				return d
			}
		}
	}
	return fmt.Sprintf("%s: got %#v, want %#v", at, got, want)
}

func TestSessionsOfAnyKindComeBack(t *testing.T) {
	t.Parallel()
	f := New(filepath.Join(t.TempDir(), "sessions.json"))
	for seed := range uint64(20) {
		var saved []domain.SavedSession
		for range 20 {
			var s domain.SavedSession
			randomValue{r: rand.New(rand.NewPCG(seed, uint64(len(saved))))}.fill(reflect.ValueOf(&s).Elem())
			saved = append(saved, s)
		}
		if err := f.Save(saved); err != nil {
			t.Fatal(err)
		}
		got, err := f.Load()
		if err != nil {
			t.Fatal(err)
		}
		for i := range saved {
			for j := range saved[i].Windows {
				saved[i].Windows[j].Pane = 0 // which means nothing after a restart
			}
		}
		if d := firstDifference("sessions", reflect.ValueOf(got), reflect.ValueOf(saved)); d != "" {
			t.Fatalf("seed %d: %s", seed, d)
		}
	}
}

// asSaved is a job without what a restart ends: the runs, reviews and waits that were
// under way, which begin again, and the panes of windows.
func asSaved(j domain.Job) domain.Job {
	party := func(p domain.Party) domain.Party {
		if p.Pane == 0 {
			// Its window has closed, and its number may be another's by now.
			return domain.Party{Name: p.Name}
		}
		p.Pane, p.Left = 0, 0 // no sandbox outlives a restart
		return p
	}
	reviews := func(r domain.Reviews) domain.Reviews {
		if r.Rounds == 0 && r.Outcome == domain.ReviewOpen {
			return domain.Reviews{} // nothing is kept of a review before there was one
		}
		for i := range r.Findings {
			// Of who handed it in, only the pane says something.
			r.Findings[i].Run, r.Findings[i].By = runAsSaved(r.Findings[i].Run), domain.Party{}
		}
		return r
	}
	j.Leader = party(j.Leader)
	j.Recovering, j.LeaderCut, j.CheckID = false, false, 0
	for i := range j.Crew {
		j.Crew[i] = party(j.Crew[i])
	}
	for i := range j.Criteria {
		c := &j.Criteria[i]
		c.Trial, c.Run, c.Failure = runAsSaved(c.Trial), runAsSaved(c.Run), failureAsSaved(c.Failure)
		c.Queued = false // worked out for whoever lists jobs
	}
	for i := range j.Dropped {
		j.Dropped[i].Reviews = reviews(j.Dropped[i].Reviews)
	}
	for i := range j.Tasks {
		t := &j.Tasks[i]
		t.Job, t.Agent = j.ID, party(t.Agent)
		if !t.Retry.Set {
			t.Retry.Times = 0
		}
		t.Heard = t.Heard && t.Ended()
		t.Run, t.Failure, t.Reviews = runAsSaved(t.Run), failureAsSaved(t.Failure), reviews(t.Reviews)
		if t.Looked.At.IsZero() {
			t.Looked = domain.Looked{}
		}
		// A new reviewer begins, in a checkout of its own.
		t.Round = domain.ReviewRound{Reviewer: windowAsSaved(t.Round.Reviewer)}
		t.Finder, t.FinderDir, t.FinderLast, t.FinderRead = windowAsSaved(t.Finder), "", "", ""
		t.CheckID, t.Scoping, t.Checked, t.Failing, t.Pending = 0, false, false, false, domain.CheckFailure{}
		// A task that waited to be tried again carries on without the wait.
		t.FailedTurns, t.TurnFailure, t.RetryAt = 0, heard.Outside(""), time.Time{}
		// Its agent is told anew how things are.
		t.Untold, t.Reminded, t.Recovery, t.AgentSeen, t.AgentStarted = false, false, 0, false, time.Time{}
		t.NeedsYou, t.Queued, t.Quiet, t.AsksLeader = false, false, false, false // worked out for whoever lists tasks
	}
	return j
}

func runAsSaved(r domain.CheckRun) domain.CheckRun {
	if !r.Known() {
		return domain.CheckRun{}
	}
	return r
}

func failureAsSaved(f domain.CheckFailure) domain.CheckFailure {
	if !f.Failed() {
		return domain.CheckFailure{}
	}
	return f
}

func windowAsSaved(p domain.Party) domain.Party {
	if p.Pane == 0 {
		return domain.Party{}
	}
	p.Pane, p.Left = 0, 0
	return p
}

func TestJobsOfAnyKindComeBack(t *testing.T) {
	t.Parallel()
	most := map[reflect.Type]int64{
		reflect.TypeFor[domain.TaskState]():     int64(domain.TaskDone),
		reflect.TypeFor[domain.CheckState]():    int64(domain.CheckOver),
		reflect.TypeFor[domain.JobState]():      int64(domain.JobPaused),
		reflect.TypeFor[domain.Before]():        int64(domain.BeforePasses),
		reflect.TypeFor[domain.Author]():        int64(domain.ByAgent),
		reflect.TypeFor[domain.Decision]():      int64(domain.AppliedFile),
		reflect.TypeFor[domain.Settling]():      int64(domain.NeverPassed),
		reflect.TypeFor[domain.ReviewOutcome](): int64(domain.ReviewMissed),
	}
	f := NewJobs(filepath.Join(t.TempDir(), "sessions.json"))
	for seed := range uint64(20) {
		var jobs, want []domain.Job
		for i := range uint64(20) {
			// Twice the same, as asSaved changes what it is given.
			for _, to := range []*[]domain.Job{&jobs, &want} {
				var j domain.Job
				randomValue{rand.New(rand.NewPCG(seed, i)), most}.fill(reflect.ValueOf(&j).Elem())
				*to = append(*to, j)
			}
			want[i] = asSaved(want[i])
		}
		if err := f.Save(jobs); err != nil {
			t.Fatal(err)
		}
		got, err := f.Load()
		if err != nil {
			t.Fatal(err)
		}
		if d := firstDifference("jobs", reflect.ValueOf(got), reflect.ValueOf(want)); d != "" {
			t.Fatalf("seed %d: %s", seed, d)
		}
	}
}

// Saving "never replaces" a file "while it holds something that was neither loaded nor
// kept elsewhere", wherever it was cut off.
func TestAFileCutOffAnywhereIsKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	saved := []domain.SavedSession{{Name: "é", Windows: []domain.SavedWindow{{ID: 1, Name: "a\"b"}}}}
	if err := New(path).Save(saved); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for end := 0; end < len(whole)-2; end += 19 {
		if err := os.WriteFile(path, whole[:end], 0o600); err != nil {
			t.Fatal(err)
		}
		f := New(path)
		if got, err := f.Load(); err == nil {
			t.Fatalf("%q loads as %+v", whole[:end], got)
		}
		if err := f.Save(nil); err != nil {
			t.Fatal(err)
		}
		kept, err := filepath.Glob(path + ".backup-*")
		if err != nil || len(kept) != 1 {
			t.Fatalf("%d bytes are kept in %v, %v", end, kept, err)
		}
		requireContents(t, kept[0], string(whole[:end]))
		if err := os.Remove(kept[0]); err != nil {
			t.Fatal(err)
		}
	}
}
