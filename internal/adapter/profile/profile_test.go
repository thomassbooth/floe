package profile

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/stage"
)

func TestRecordWritesBothFiles(t *testing.T) {
	r := Record(t.Context(), t.TempDir(), "server", 20*time.Millisecond)
	if r.Err != "" || len(r.Files) != 2 || r.Took < 20*time.Millisecond {
		t.Fatalf("got %+v", r)
	}
	for _, f := range r.Files {
		if info, err := os.Stat(f); err != nil || info.Size() == 0 {
			t.Errorf("%s: %v, want something in it", f, err)
		}
	}
}

func TestOneRecordingAtATime(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	busy.Lock()
	r := Record(ctx, t.TempDir(), "server", time.Minute)
	busy.Unlock()
	if !strings.Contains(r.Err, "already recording") {
		t.Errorf("got %+v, want a refusal", r)
	}

	done := make(chan stage.Recording)
	go func() { done <- Record(ctx, t.TempDir(), "server", time.Minute) }()
	cancel()
	select {
	case r := <-done:
		if r.Err != "" {
			t.Errorf("a recording cut short failed: %s", r.Err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelling did not end the recording")
	}
}
