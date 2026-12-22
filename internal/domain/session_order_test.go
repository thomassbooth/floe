package domain

import (
	"errors"
	"strings"
	"testing"
)

func listed(s *Server) string {
	var names []string
	for _, info := range s.Infos() {
		names = append(names, info.Name)
	}
	return strings.Join(names, " ")
}

func TestMoveSession(t *testing.T) {
	for _, tc := range []struct{ move, before, want string }{
		{"b", "a", "b a c"},
		{"c", "a", "c a b"},
		{"a", "c", "b a c"},
		{"a", "", "b c a"},
		{"a", "b", "a b c"},
		{"c", "", "a b c"},
		{"b", "b", "a b c"},
	} {
		s := NewServer()
		ids := map[string]SessionID{"": 0}
		for _, name := range []string{"a", "b", "c"} {
			ids[name] = mustCreate(t, s, name).ID()
		}
		if err := s.MoveSession(ids[tc.move], ids[tc.before]); err != nil {
			t.Fatal(err)
		}
		if got := listed(s); got != tc.want {
			t.Errorf("%s before %q: %s, want %s", tc.move, tc.before, got, tc.want)
		}
	}
}

func TestMovingAnUnknownSessionChangesNothing(t *testing.T) {
	s := NewServer()
	a := mustCreate(t, s, "a")
	mustCreate(t, s, "b")
	for _, ids := range [][2]SessionID{{99, 0}, {99, a.ID()}, {a.ID(), 99}, {0, 0}} {
		if err := s.MoveSession(ids[0], ids[1]); !errors.Is(err, ErrUnknownSession) {
			t.Errorf("moving %d before %d: %v, want ErrUnknownSession", ids[0], ids[1], err)
		}
	}
	if got := listed(s); got != "a b" {
		t.Errorf("listed %s", got)
	}
}

func TestSessionsKeepTheirOrder(t *testing.T) {
	s := NewServer()
	a, b := mustCreate(t, s, "a"), mustCreate(t, s, "b")
	if err := s.MoveSession(b.ID(), a.ID()); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, s, "c")
	if got := listed(s); got != "b a c" {
		t.Fatalf("a new session goes last, got %s", got)
	}
	if next, _ := s.SessionAfter(b.ID(), 1); next != a {
		t.Fatalf("after b comes %s, want a", next.Name())
	}

	restored := NewServer()
	for _, saved := range s.Save() {
		if _, err := restored.RestoreSession(saved, "sh"); err != nil {
			t.Fatal(err)
		}
	}
	if got := listed(restored); got != "b a c" {
		t.Fatalf("restored as %s", got)
	}

	if err := s.RemoveSession(a.ID()); err != nil {
		t.Fatal(err)
	}
	if got := listed(s); got != "b c" {
		t.Fatalf("without a: %s", got)
	}
}
