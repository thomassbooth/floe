package stage

import (
	"testing"
	"time"
)

func TestStagesAreTimedOnlyWhileRecording(t *testing.T) {
	Paint.Begin().End()
	Start()
	for range 3 {
		Paint.Begin().End()
	}
	slow := Fetch.Begin()
	time.Sleep(2 * time.Millisecond)
	slow.End()
	got := Stop()
	Paint.Begin().End()

	if len(got) != 2 || got[0].Name != "fetch" || got[1].Name != "paint" {
		t.Fatalf("got %+v, want fetch and paint", got)
	}
	if got[1].Count != 3 {
		t.Errorf("%d paints, want the 3 while recording", got[1].Count)
	}
	if f := got[0]; f.Count != 1 || f.Max < 2*time.Millisecond || f.Total != f.Max {
		t.Errorf("fetch was %+v, want one of at least 2ms", f)
	}

	Start()
	if again := Stop(); len(again) != 0 {
		t.Errorf("a new recording began with %+v", again)
	}
}

// Every read of a program's output passes through a stage.
func TestAStageCostsNoMemoryWhenNotRecording(t *testing.T) {
	if n := testing.AllocsPerRun(100, func() { Parse.Begin().End() }); n != 0 {
		t.Errorf("%v allocations, want none", n)
	}
}

func BenchmarkIdleStage(b *testing.B) {
	for b.Loop() {
		Parse.Begin().End()
	}
}
