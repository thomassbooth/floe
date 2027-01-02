package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	f := New(filepath.Join(t.TempDir(), "floe", "sessions.json"))
	if got, err := f.Load(); err != nil || got != nil {
		t.Fatalf("a missing file is no sessions: %v, %v", got, err)
	}
	saved := []domain.SavedSession{
		{
			Name: "work",
			Area: domain.Rect{W: 80, H: 23},
			Page: 3, JobPages: map[domain.JobID]domain.PageID{2: 3},
			Windows: []domain.SavedWindow{
				{ID: 2, Frame: domain.Rect{X: 40, W: 40, H: 23}, Minimized: true, Pinned: true, Name: "build", NameFrom: 7, TitleFrom: 8, Dir: "/tmp", Conversation: domain.Conversation{Kind: "claude", ID: "c1"}, Leader: domain.SavedPlace{Session: "main", Window: 1},
					Sandboxed: true, OpenedBy: domain.SavedPlace{Session: "main", Window: 1}},
				{ID: 1, Page: 3, Frame: domain.Rect{W: 40, H: 23}, Restore: domain.Rect{X: 5, Y: 5, W: 20, H: 8}, Focused: true,
					Spot:        domain.Spot{Left: domain.Edge{At: 1, Of: 100}, Top: domain.Edge{At: 2, Of: 30}, Right: domain.Edge{At: 3, Of: 101}, Bottom: domain.Edge{At: 4, Of: 31}},
					RestoreSpot: domain.Spot{Left: domain.Edge{At: 5, Of: 102}, Top: domain.Edge{At: 6, Of: 32}, Right: domain.Edge{At: 7, Of: 103}, Bottom: domain.Edge{At: 8, Of: 33}}},
			},
		},
		{Name: "empty", Area: domain.Rect{W: 10, H: 10}},
	}
	// Pane means nothing after a restart, so it is not written down.
	requireEveryFieldSet(t, saved[0].Windows, "Pane")
	if err := f.Save(saved); err != nil {
		t.Fatal(err)
	}
	got, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got[0], saved[0]) || got[1].Name != "empty" || len(got[1].Windows) != 0 {
		t.Fatalf("got %+v\nwant %+v", got, saved)
	}
}

func TestSessionsSavedBeforeThereWerePagesOpenAsOnePage(t *testing.T) {
	f := New(filepath.Join("testdata", "sessions-before-pages.json"))
	saved, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := domain.NewServer().RestoreSession(saved[0], "sh")
	if err != nil {
		t.Fatal(err)
	}
	snap := sess.Snapshot()
	if len(snap.Windows) != 3 || snap.Focused != 4 {
		t.Fatalf("restored %+v", snap)
	}
	for _, w := range snap.Windows {
		if w.Page != snap.Page || w.Minimized != (w.ID == 2) || snap.Shows(w) == w.Minimized {
			t.Errorf("window %d is on page %d of a session on page %d, minimized %v", w.ID, w.Page, snap.Page, w.Minimized)
		}
	}
}

func TestAFileThatDoesNotLoadIsKeptUnderANameOfItsOwn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	for n, body := range []string{`{not json`, `{"version": 99, "sessions": []}`} {
		write(t, path, body)
		f := New(path)
		kept := fmt.Sprintf("%s.backup-%d", path, n+1)
		if _, err := f.Load(); err == nil || !strings.Contains(err.Error(), kept) {
			t.Fatalf("the error should name %s: %v", kept, err)
		}
		if err := f.Save(nil); err != nil {
			t.Fatal(err)
		}
		requireContents(t, kept, body)
	}
	requireContents(t, path+".backup-1", `{not json`)
}

func TestSaveRefusesToReplaceAFileThatCouldNotBeKept(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions.json")
	write(t, path, `{not json`)
	chmod(t, dir, 0o500)
	f := New(path)
	if _, err := f.Load(); err == nil {
		t.Fatal("junk should not load")
	}
	// Even once it could be written.
	chmod(t, dir, 0o700)
	if err := f.Save(nil); err == nil {
		t.Fatal("Save replaced the only copy")
	}
	requireContents(t, path, `{not json`)
}

func TestSaveRefusesToReplaceAFileThatCouldNotBeRead(t *testing.T) {
	skipIfRoot(t)
	path := filepath.Join(t.TempDir(), "sessions.json")
	good := `{"version": 1, "sessions": []}`
	write(t, path, good)
	chmod(t, path, 0)
	f := New(path)
	if _, err := f.Load(); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("got %v", err)
	}
	chmod(t, path, 0o600)
	if err := f.Save(nil); err == nil {
		t.Fatal("Save replaced a file it never read")
	}
	requireContents(t, path, good)

	if err := os.Rename(path, path+".mine"); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(nil); err != nil {
		t.Fatalf("with the file moved away there is nothing to lose: %v", err)
	}
}

// The file can be read by then, as one can that only its copy failed for.
func TestTheNextServerRefusesToReplaceTheFileToo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "sessions.json")
	write(t, path, "precious")
	before, after := New(path), New(path)
	before.refused = errors.New("disk full")
	after.Refuse(before.Refused())
	if err := after.Save(nil); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("saving over it: %v", err)
	}
	requireContents(t, path, "precious")

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if why := before.Refused(); why != "" {
		t.Errorf("without the file it still refuses: %s", why)
	}
	if err := after.Save(nil); err != nil {
		t.Errorf("without the file: %v", err)
	}
}

func TestBackupLeavesTheFileInPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	good := `{"version": 1, "sessions": []}`
	write(t, path, good)
	kept, err := New(path).Backup()
	if err != nil {
		t.Fatal(err)
	}
	requireContents(t, kept, good)
	requireContents(t, path, good)
}

// skipIfRoot skips tests that rely on permissions, which root ignores.
func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// chmod gives access back at the end, so t.TempDir can clean up.
func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
}

func requireContents(t *testing.T, path, want string) {
	t.Helper()
	if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
		t.Fatalf("%s holds %q (%v), want %q", path, raw, err, want)
	}
}

func TestDefaultPathHonorsXDGStateHome(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/tmp/state")
	if got, _ := DefaultPath(); got != "/tmp/state/floe/sessions.json" {
		t.Fatalf("got %q", got)
	}
}

// requireEveryFieldSet stops a field added later from passing the round
// trip just by being zero on both sides.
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
