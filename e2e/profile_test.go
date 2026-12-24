package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileRecordsTheRunningServerAndClient(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.typeLine("while :; do echo busy; sleep 0.05; done")
	tm.waitFor("busy")

	dir := filepath.Join(t.TempDir(), "new", "dir")
	out := tm.mustFloe("profile", "500ms", "--out", dir)
	for _, want := range []string{"server: ", "client-", "parse", "copy", "compare", "patch", "paint", "render"} {
		if !strings.Contains(out, want) {
			t.Errorf("the summary has no %q:\n%s", want, out)
		}
	}
	for _, pattern := range []string{"server.cpu.pprof", "server.trace", "client-*.cpu.pprof", "client-*.trace"} {
		found, _ := filepath.Glob(filepath.Join(dir, pattern))
		if len(found) != 1 {
			t.Errorf("%d files match %s, want 1", len(found), pattern)
			continue
		}
		if info, err := os.Stat(found[0]); err != nil || info.Size() == 0 {
			t.Errorf("%s: %v, want something in it", found[0], err)
		}
	}

	tm.expectExit(1, "file exists", "profile", "100ms", "--out", dir)
	tm.expectExit(2, "is not a duration up to 1m", "profile", "2h")
}
