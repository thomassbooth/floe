package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A sandbox that keeps floe from its server would keep it from a second one too.
func TestNewInASandboxSaysSoAndStartsNoServer(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root may connect to anything")
	}
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	sock := filepath.Join(tm.runtime(), "floe", "default.sock")
	if err := os.Chmod(sock, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(sock, 0o600)
	r := tm.floe("", "new", "-d", "-s", "work")
	if r.code != 1 || !strings.Contains(r.stderr, "not allowed to reach the floe server") {
		t.Fatalf("floe new: %+v", r)
	}
	// This is what it says once it gave up on a server of its own.
	if strings.Contains(r.stderr, "connect to the floe server") {
		t.Errorf("it tried to start a server first: %q", r.stderr)
	}
}
