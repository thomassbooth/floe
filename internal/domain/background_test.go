package domain

import (
	"slices"
	"testing"
)

func TestSessionBackgroundKeepsFocusOnTheWindowThatHadIt(t *testing.T) {
	s := newSession(t, Right) // windows 1 and 2; 2 focused
	s.Focus(1)
	w, err := s.OpenAt("sh", 3, Rect{})
	if err != nil {
		t.Fatal(err)
	}
	if !s.Background(w.ID, 1) {
		t.Fatal("backgrounding a new window should change the session")
	}
	if got := focusedID(t, s); got != 1 {
		t.Fatalf("focus = %d, want 1", got)
	}
	// It sits just behind window 1, in front of the rest.
	if o := order(s); !slices.Equal(o, []WindowID{2, 3, 1}) {
		t.Fatalf("order = %v, want [2 3 1]", o)
	}
	// Focus falls back to it last.
	if err := s.CloseWindow(1); err != nil {
		t.Fatal(err)
	}
	if got := focusedID(t, s); got != 2 {
		t.Fatalf("after closing 1, focus = %d, want 2", got)
	}
	if s.Background(3, 3) || s.Background(3, 99) || s.Background(99, 2) {
		t.Fatal("backgrounding needs two different windows that exist")
	}
}

func TestStackLower(t *testing.T) {
	s := NewStack()
	for id := WindowID(1); id <= 4; id++ {
		s.Add(id, Rect{W: 10, H: 5})
	}
	if !s.Lower(4, 2) || !slices.Equal(s.IDs(), []WindowID{1, 4, 2, 3}) {
		t.Fatalf("after lowering 4 behind 2: %v", s.IDs())
	}
	if !s.Lower(1, 3) || !slices.Equal(s.IDs(), []WindowID{4, 2, 1, 3}) {
		t.Fatalf("after lowering 1 behind 3: %v", s.IDs())
	}
	if s.Lower(1, 3) || s.Lower(1, 1) || s.Lower(9, 1) || s.Lower(1, 9) {
		t.Fatal("lowering a window already there, or one unknown, changes nothing")
	}
}

func TestDetachedAreaFollowsTheLastTerminalUsed(t *testing.T) {
	s := NewServer()
	if got := s.DetachedArea(); got != DefaultArea {
		t.Fatalf("with no clients: %v, want %v", got, DefaultArea)
	}
	s.AddClient(1)
	s.AddClient(2)
	s.SetClientSize(1, Size{W: 120, H: 40})
	s.SetClientSize(2, Size{W: 100, H: 30})
	s.Touch(1)
	if got := s.DetachedArea(); got != (Size{W: 120, H: 40}) {
		t.Fatalf("got %v, want the size of client 1, used last", got)
	}
}
