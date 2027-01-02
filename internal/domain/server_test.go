package domain

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/heard"
)

func mustCreate(t *testing.T, s *Server, name string) *Session {
	t.Helper()
	sess, err := s.CreateSession(name)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestServerNamesSessions(t *testing.T) {
	s := NewServer()
	if got := mustCreate(t, s, "").Name(); got != "1" {
		t.Fatalf("first auto name = %q", got)
	}
	work := mustCreate(t, s, "  work ")
	if work.Name() != "work" {
		t.Fatalf("names should be trimmed, got %q", work.Name())
	}
	if got := mustCreate(t, s, "").Name(); got != "2" {
		t.Fatalf("second auto name = %q", got)
	}

	if _, err := s.CreateSession("work"); !errors.Is(err, ErrSessionExists) {
		t.Errorf("duplicate name: got %v", err)
	}
	for _, bad := range []string{"   ", "tab\there", "this-name-is-far-too-long-for-the-status-bar"} {
		if _, err := s.CreateSession(bad); !errors.Is(err, ErrInvalidName) {
			t.Errorf("name %q: got %v", bad, err)
		}
	}

	if err := s.RenameSession(work.ID(), "work"); err != nil {
		t.Errorf("renaming to the same name should succeed: %v", err)
	}
	if err := s.RenameSession(work.ID(), "1"); !errors.Is(err, ErrSessionExists) {
		t.Errorf("rename onto a taken name: got %v", err)
	}
	if err := s.RenameSession(work.ID(), "play"); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.SessionByName("play"); !ok || got != work {
		t.Fatal("lookup by new name failed")
	}
}

func TestServerReusesFreedNumbers(t *testing.T) {
	s := NewServer()
	one := mustCreate(t, s, "")
	mustCreate(t, s, "")
	s.RemoveSession(one.ID())
	if got := mustCreate(t, s, "").Name(); got != "1" {
		t.Fatalf("got %q, want the freed name 1", got)
	}
}

func TestServerPaneIDsAreUniqueAcrossSessions(t *testing.T) {
	s := NewServer()
	a := mustCreate(t, s, "a")
	b := mustCreate(t, s, "b")
	a.SetArea(screen)
	b.SetArea(screen)
	pa, pb := s.NewPaneID(), s.NewPaneID()
	if pa == pb {
		t.Fatal("pane IDs collide")
	}
	a.OpenWindow("sh", 0, Right, pa)
	b.OpenWindow("sh", 0, Right, pb)

	if got, ok := s.SessionForPane(pb); !ok || got != b {
		t.Fatal("pane lookup across sessions failed")
	}
}

func TestServerAttachAndRecency(t *testing.T) {
	s := NewServer()
	a := mustCreate(t, s, "a")
	b := mustCreate(t, s, "b")
	s.AddClient(1)

	if got, _ := s.MostRecentSession(0); got != b {
		t.Fatal("newest session should be most recent")
	}
	if err := s.Attach(1, a.ID()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.MostRecentSession(0); got != a {
		t.Fatal("attaching should make a session most recent")
	}
	if got, _ := s.MostRecentSession(a.ID()); got != b {
		t.Fatal("exclude should skip a")
	}
	if c, _ := s.Client(1); c.Session != a.ID() {
		t.Fatal("client should be attached to a")
	}
	a.End()
	if got, _ := s.MostRecentSession(0); got != b {
		t.Errorf("got %v, want the one that is not ending", got)
	}

	if err := s.Attach(1, 99); !errors.Is(err, ErrUnknownSession) {
		t.Errorf("attach to unknown session: got %v", err)
	}
	if err := s.Attach(2, a.ID()); !errors.Is(err, ErrUnknownClient) {
		t.Errorf("attach unknown client: got %v", err)
	}

	s.RemoveSession(a.ID())
	if c, _ := s.Client(1); c.Session != 0 {
		t.Fatal("removing a session should detach its clients")
	}
	b.End()
	if got, ok := s.MostRecentSession(0); ok {
		t.Errorf("got %v, which is ending", got)
	}
}

func TestServerAreaFollowsMostRecentlyActiveClient(t *testing.T) {
	s := NewServer()
	sess := mustCreate(t, s, "a")
	if _, ok := s.AreaFor(sess.ID()); ok {
		t.Fatal("no clients, no area")
	}

	s.AddClient(1)
	s.AddClient(2)
	s.Attach(1, sess.ID())
	s.Attach(2, sess.ID())
	s.SetClientSize(1, Size{W: 80, H: 24})
	if got, _ := s.AreaFor(sess.ID()); got != (Size{W: 80, H: 24}) {
		t.Fatalf("only client 1 has a size, got %+v", got)
	}

	s.SetClientSize(2, Size{W: 200, H: 50})
	if got, _ := s.AreaFor(sess.ID()); got != (Size{W: 200, H: 50}) {
		t.Fatalf("client 2 attached last, got %+v", got)
	}

	s.Touch(1)
	if got, _ := s.AreaFor(sess.ID()); got != (Size{W: 80, H: 24}) {
		t.Fatalf("client 1 is now most active, got %+v", got)
	}

	if ids := s.ClientsOf(sess.ID()); len(ids) != 2 || ids[0] != 1 || ids[1] != 2 {
		t.Fatalf("clients of session = %v", ids)
	}
	if infos := s.Infos(); len(infos) != 1 || infos[0].Clients != 2 {
		t.Fatalf("infos = %+v", infos)
	}

	s.RemoveClient(1)
	if got, _ := s.AreaFor(sess.ID()); got != (Size{W: 200, H: 50}) {
		t.Fatalf("after client 1 leaves, got %+v", got)
	}
}

func TestServerSaveAndRestoreRoundTrip(t *testing.T) {
	s := NewServer()
	work := mustCreate(t, s, "work")
	work.SetArea(screen)
	work.OpenWindow("vim", 0, Right, s.NewPaneID())
	work.OpenWindow("sh", 0, Right, s.NewPaneID())
	work.OpenWindow("top", 0, Down, s.NewPaneID())
	work.Minimize(3)
	work.Snap(2, ZoneRight)
	work.Focus(2)
	work.TogglePin(0)
	work.RenameWindow(2, "build")
	work.NameHeard(2, heard.Unknown)
	work.TitleHeard(work.windows[2].Pane, heard.Unknown)
	work.windows[1].Sandbox = Sandbox{Kind: SandboxBorn}
	work.windows[3].Sandbox = Sandbox{Kind: SandboxBorn, By: work.windows[1].Pane}
	work.Focus(1)
	other := mustCreate(t, s, "other")
	other.SetArea(Rect{W: 100, H: 30})
	by, _ := other.OpenWindow("sh", 0, Right, s.NewPaneID())
	work.windows[2].Leader = by.Pane

	saved := s.Save()
	if len(saved) != 2 || saved[0].Name != "work" || len(saved[0].Windows) != 3 {
		t.Fatalf("saved = %+v", saved)
	}
	// The caller fills in Dir and Conversation; panes are never carried over.
	requireEveryFieldSet(t, saved[0].Windows, "Dir", "Conversation", "Pane")

	fresh := NewServer()
	for _, ss := range saved {
		if _, err := fresh.RestoreSession(ss, "sh"); err != nil {
			t.Fatal(err)
		}
	}
	fresh.RestoreLeaders(saved)
	got, ok := fresh.SessionByName("work")
	if !ok {
		t.Fatal("work was not restored")
	}
	// Saving again gives back what was saved, apart from the new panes.
	resaved := fresh.Save()[0]
	for i := range resaved.Windows {
		resaved.Windows[i].Pane = saved[0].Windows[i].Pane
	}
	if !reflect.DeepEqual(resaved, saved[0]) {
		t.Fatalf("saved    %+v\nrestored %+v", saved[0], resaved)
	}
	after := got.Snapshot()
	// Programs are not restored, so neither are their titles.
	if after.Windows[1].Title != "sh" {
		t.Fatalf("restored title = %q, want the shell's", after.Windows[1].Title)
	}
	// Restored windows get new panes, never ones shown elsewhere.
	if a, b := after.Windows[0].Pane, after.Windows[1].Pane; a == b || a == 0 {
		t.Fatalf("panes %d and %d", a, b)
	}
	if _, err := fresh.RestoreSession(saved[0], "sh"); err == nil {
		t.Fatal("a name already in use cannot be restored twice")
	}
	// New windows continue the numbering.
	w, _ := got.OpenWindow("sh", 0, Down, fresh.NewPaneID())
	if w.ID != 4 {
		t.Fatalf("next window = %d, want 4", w.ID)
	}

	bad := SavedSession{Name: "bad", Windows: []SavedWindow{{ID: 1}, {ID: 1}}}
	if _, err := fresh.RestoreSession(bad, "sh"); err == nil {
		t.Fatal("duplicate window numbers should be refused")
	}
	if _, ok := fresh.SessionByName("bad"); ok {
		t.Fatal("a refused session must not be left behind")
	}
}

func TestARestoredSessionHasFocusWhereTheFileSays(t *testing.T) {
	for _, focused := range []WindowID{1, 2, 3} {
		saved := SavedSession{Name: "work", Area: screen}
		for id := WindowID(1); id <= 3; id++ {
			saved.Windows = append(saved.Windows, SavedWindow{ID: id, Page: 1, Frame: screen, Focused: id == focused})
		}
		sess, err := NewServer().RestoreSession(saved, "sh")
		if err != nil {
			t.Fatal(err)
		}
		if w, ok := sess.Focused(); !ok || w.ID != focused {
			t.Errorf("window %d has focus, want %d", w.ID, focused)
		}
	}
}

func TestRestoredWindowsScaleAsIfTheServerHadNotStopped(t *testing.T) {
	for _, small := range []Rect{{W: 80}, {W: 5, H: 2}, {W: 33, H: 7}} {
		s := NewServer()
		sess := mustCreate(t, s, "work")
		sess.SetArea(screen)
		for _, dir := range []Direction{Right, Down, Right} {
			sess.OpenWindow("sh", 0, dir, s.NewPaneID())
		}
		sess.ToggleMaximize(0)
		sess.SetArea(small)

		restored, err := NewServer().RestoreSession(s.Save()[0], "sh")
		if err != nil {
			t.Fatal(err)
		}
		for _, area := range []Rect{small, screen, {W: 123, H: 37}} {
			sess.SetArea(area)
			restored.SetArea(area)
			want, got := sess.Snapshot().Windows, restored.Snapshot().Windows
			for i := range want {
				if got[i].Frame != want[i].Frame || got[i].Restore != want[i].Restore {
					t.Errorf("saved in %+v, shown in %+v: window %d is at %+v, back to %+v, want %+v, %+v",
						small, area, want[i].ID, got[i].Frame, got[i].Restore, want[i].Frame, want[i].Restore)
				}
			}
		}
	}
}

func TestAnOldOrEditedSavedFrameIsWhereAWindowGoes(t *testing.T) {
	frame := Rect{X: 10, Y: 5, W: 30, H: 10}
	for name, spot := range map[string]Spot{
		"no spot":         {},
		"another's place": spotAt(Rect{W: 40, H: 24}, screen),
	} {
		sess, err := NewServer().RestoreSession(SavedSession{Name: "work", Area: screen, Windows: []SavedWindow{
			{ID: 1, Frame: frame, Restore: frame, Spot: spot, RestoreSpot: spot},
		}}, "sh")
		if err != nil {
			t.Fatal(err)
		}
		if w := sess.Snapshot().Windows[0]; w.Frame != frame || w.Restore != frame {
			t.Errorf("%s: window at %+v, back to %+v, want %+v", name, w.Frame, w.Restore, frame)
		}
	}
}

// requireEveryFieldSet fails unless each field of T, apart from skip, is set
// in some item, so a field added later cannot pass a round trip as zero.
func requireEveryFieldSet[T any](t *testing.T, items []T, skip ...string) {
	t.Helper()
	typ := reflect.TypeFor[T]()
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		if slices.Contains(skip, name) {
			continue
		}
		set := false
		for _, item := range items {
			set = set || !reflect.ValueOf(item).Field(i).IsZero()
		}
		if !set {
			t.Errorf("no %s in the test sets %s; give one a value so the round trip covers it", typ.Name(), name)
		}
	}
}

func TestSessionAfterWrapsAround(t *testing.T) {
	s := NewServer()
	a, b, c := mustCreate(t, s, "a"), mustCreate(t, s, "b"), mustCreate(t, s, "c")
	for _, tc := range []struct {
		from  *Session
		delta int
		want  *Session
	}{
		{a, 1, b}, {c, 1, a}, {a, -1, c}, {b, -1, a}, {b, 3, b},
	} {
		if got, ok := s.SessionAfter(tc.from.ID(), tc.delta); !ok || got != tc.want {
			t.Errorf("%s %+d = %v, want %s", tc.from.Name(), tc.delta, got, tc.want.Name())
		}
	}
	if _, ok := s.SessionAfter(99, 1); ok {
		t.Error("there is no session 99 to start from")
	}
}
