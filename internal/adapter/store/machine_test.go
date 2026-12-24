package store

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func machine(t *testing.T, path, osPath string) domain.MachineID {
	t.Helper()
	id, err := machineAt(path, osPath)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAMachineIsTheSameEveryTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "floe", "machine")
	var wg sync.WaitGroup
	ids := make([]domain.MachineID, 16)
	for i := range ids {
		wg.Go(func() { ids[i], _ = machineAt(path, "") })
	}
	wg.Wait()
	for _, id := range ids {
		if !id.Same(ids[0]) {
			t.Fatalf("asked at once: %q", ids)
		}
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
}

func TestMachinesDifferByWhatFloeKeepsAndBySystem(t *testing.T) {
	dir := t.TempDir()
	system := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	home, other := filepath.Join(dir, "home"), filepath.Join(dir, "other")
	a, b := system("system-a"), system("system-b")
	if machine(t, home, a).Same(machine(t, home, b)) {
		t.Error("a home directory on two machines makes them one")
	}
	if machine(t, home, a).Same(machine(t, other, a)) {
		t.Error("containers of one system are one machine")
	}
	if strings.Contains(string(machine(t, home, a)), "system-a") {
		t.Error("gives away the system's own ID")
	}
}

func TestAMachineThatCannotSayIsLikeNoOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "machine")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := machineAt(path, "")
	if err == nil || id.Same(id) {
		t.Fatalf("id %q, %v", id, err)
	}
}
