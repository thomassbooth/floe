package domain

import (
	"errors"
	"testing"
)

func TestApplyActsOnTheFocusedWindowWhenNoneIsNamed(t *testing.T) {
	s := newSession(t, Right) // window 2 has focus
	before, _ := s.frame(2)
	changed, err := s.Apply(ResizeWindow{Dir: Left, Amount: 2})
	if err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	if after, _ := s.frame(2); after == before {
		t.Fatal("the focused window should have shrunk")
	}

	if changed, err := s.Apply(RenameWindow{ID: 1, Name: "logs"}); err != nil || !changed {
		t.Fatalf("renaming window 1: changed %v, err %v", changed, err)
	}
	if s.windows[1].Name != "logs" || s.windows[2].Name != "" {
		t.Fatal("only the named window should be renamed")
	}
}

func TestApplyRefusesAWindowThatIsNotThere(t *testing.T) {
	s := newSession(t)
	for _, cmd := range []Command{
		FocusWindow{ID: 9},
		MoveWindow{ID: 9, Dir: Left, Amount: 1},
		ToggleMaximize{ID: 9},
		MinimizeWindow{ID: 9},
		TogglePin{ID: 9},
		RenameWindow{ID: 9, Name: "x"},
	} {
		if _, err := s.Apply(cmd); !errors.Is(err, ErrUnknownWindow) {
			t.Errorf("%T: err = %v, want ErrUnknownWindow", cmd, err)
		}
	}
}

func TestApplyWithNoWindowsDoesNothing(t *testing.T) {
	s := NewSession(1, "empty")
	s.SetArea(screen)
	for _, cmd := range []Command{ToggleMaximize{}, MinimizeWindow{}, TogglePin{}, Tidy{}, CycleFocus{Delta: 1}} {
		if changed, err := s.Apply(cmd); changed || err != nil {
			t.Errorf("%T: changed %v, err %v", cmd, changed, err)
		}
	}
}

func TestApplyLeavesProgramsToTheService(t *testing.T) {
	s := newSession(t)
	if _, err := s.Apply(CloseWindow{}); err == nil {
		t.Fatal("closing a window stops a program, which a session cannot do")
	}
}

func TestAnEndingSessionTakesNoNewWindows(t *testing.T) {
	s := NewSession(1, "test")
	s.SetArea(screen)
	if s.Started() {
		t.Fatal("a session with no window yet has not started")
	}
	if _, err := s.OpenWindow("sh", 0, Right, 1); err != nil {
		t.Fatal(err)
	}
	if !s.Started() {
		t.Fatal("a session that has had a window has started")
	}
	s.End()
	if _, err := s.OpenWindow("sh", 0, Right, 2); !errors.Is(err, ErrSessionEnding) {
		t.Fatalf("split: err = %v, want ErrSessionEnding", err)
	}
	if _, err := s.OpenAt("sh", 3, screen); !errors.Is(err, ErrSessionEnding) {
		t.Fatalf("new window: err = %v, want ErrSessionEnding", err)
	}
}

func TestANewWindowWithNoFrameIsCentered(t *testing.T) {
	s := NewSession(1, "test")
	s.SetArea(Rect{W: 100, H: 29})
	w, err := s.OpenAt("sh", 1, Rect{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.Snapshot().Windows[0].Frame, (Rect{X: 25, Y: 7, W: 50, H: 14}); got != want || w.ID != 1 {
		t.Fatalf("frame = %+v, want %+v", got, want)
	}
}
