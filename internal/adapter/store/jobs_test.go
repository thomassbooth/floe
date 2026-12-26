package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestJobsRoundTrip(t *testing.T) {
	f := NewJobs(filepath.Join(t.TempDir(), "sessions.json"))
	if got, err := f.Load(); err != nil || got != nil {
		t.Fatalf("a missing file is no jobs: %v, %v", got, err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := []domain.Job{
		{ID: 1, Name: "api", Task: "build\nit", State: domain.JobDone, Since: at, Given: at, Begun: at, Report: "ok",
			Agent: domain.Party{Pane: 2, Name: "server", Session: "work", Window: 2}},
		{ID: 2, Name: "button", Task: "add it", State: domain.JobWaiting, After: 1, Since: at,
			Giver: domain.Party{Pane: 1, Name: "export", Session: "work", Window: 1},
			// Its window has closed, and its number may be another's by now.
			Agent: domain.Party{Name: "css", Session: "work", Window: 3}},
	}
	if err := f.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	want[0].Agent.Pane, want[1].Giver.Pane = 0, 0
	want[1].Agent = domain.Party{Name: "css"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestJobsThatMakeNoSenseAreKeptAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jobs.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"jobs":[{"state":"odd"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewJobs(filepath.Join(dir, "sessions.json"))
	if got, err := f.Load(); err == nil || got != nil || !strings.Contains(err.Error(), path+".backup-1") {
		t.Fatalf("got %v, %v", got, err)
	}
	if err := f.Save(nil); err != nil {
		t.Fatal(err)
	}
}
