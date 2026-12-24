package remote

import (
	"context"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/stage"
)

func fakeRecord(process string) Record {
	return func(_ context.Context, dir string, d time.Duration) stage.Recording {
		return stage.Recording{Process: process, Took: d, Files: []string{dir}}
	}
}

func (r *rig) waitRecorders(n int) {
	r.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		r.server.mu.Lock()
		got := len(r.server.recorders)
		r.server.mu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%d clients can record, want %d", got, n)
		}
	}
}

func TestAProfileCoversTheServerAndItsClients(t *testing.T) {
	r := newRig(t, "build-1")
	for _, name := range []string{"client-2", "client-1"} {
		c, _ := r.attach()
		c.OfferRecording(name, fakeRecord(name))
	}
	asking, _ := r.attach()
	r.waitRecorders(2)

	all, err := asking.RecordProfiles("dir", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, rec := range all {
		names = append(names, rec.Process)
		if rec.Err != "" || rec.Took != time.Second || len(rec.Files) != 1 || rec.Files[0] != "dir" {
			t.Errorf("got %+v", rec)
		}
	}
	if len(names) != 3 || names[0] != "server" || names[1] != "client-1" || names[2] != "client-2" {
		t.Errorf("recorded %v, want the server and then both clients", names)
	}
}

func TestAClientThatDetachesDoesNotHoldUpAProfile(t *testing.T) {
	r := newRig(t, "build-1")
	leaving, _ := r.attach()
	started, never := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(never) })
	leaving.OfferRecording("client-1", func(context.Context, string, time.Duration) stage.Recording {
		close(started)
		<-never
		return stage.Recording{}
	})
	r.waitRecorders(1)
	go func() {
		<-started
		leaving.Close()
	}()

	asking, _ := r.attach()
	all, err := asking.RecordProfiles("dir", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[1].Process != "client-1" || all[1].Err != "detached while recording" {
		t.Errorf("got %+v, want the server's, and why the client's is missing", all)
	}
}
