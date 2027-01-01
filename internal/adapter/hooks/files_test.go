package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOwnFilesComeAndGo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fs := ownFiles{{"floe/a.js", []byte("// Installed by floe: a")}, {"floe/b.json", []byte(`{"description": "Installed by floe: b"}`)}}
	if st, err := fs.status(Home{}, dir); err != nil || !st.None() || st.Current() {
		t.Fatalf("before: %+v, %v", st, err)
	}
	if ch, err := fs.install(Home{}, dir); err != nil || !ch.Changed {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	if ch, err := fs.install(Home{}, dir); err != nil || ch.Changed {
		t.Errorf("a second install: %+v, %v", ch, err)
	}
	a := filepath.Join(dir, "floe", "a.js")
	if err := os.WriteFile(a, []byte("// Installed by floe: an older a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, _ := fs.status(Home{}, dir); st.Stale != 1 || st.Current() || st.None() {
		t.Errorf("with an older file: %+v", st)
	}
	if ch, err := fs.install(Home{}, dir); err != nil || !ch.Changed {
		t.Errorf("update: %+v, %v", ch, err)
	}
	if ch, err := fs.uninstall(Home{}, dir); err != nil || ch.Removed != 2 {
		t.Errorf("uninstall: %+v, %v", ch, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestAFileThatIsNotFloesIsLeftAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mine := filepath.Join(dir, "b.js")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := ownFiles{{"a.js", []byte("// Installed by floe: a")}, {"b.js", []byte("// Installed by floe: b")}}
	if _, err := fs.install(Home{}, dir); err == nil {
		t.Error("install went over it")
	}
	if _, err := fs.uninstall(Home{}, dir); err == nil {
		t.Error("uninstall took it")
	}
	if data, _ := os.ReadFile(mine); string(data) != "mine" {
		t.Errorf("it now holds %q", data)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("there are %v", left)
	}
}
