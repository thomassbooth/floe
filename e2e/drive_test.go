package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// runDrive runs the command that agents try floe with, as from a window of floe.
func runDrive(t *testing.T, args ...string) (out, errs string, ok bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e tests are slow")
	}
	cmd := exec.Command("go", append([]string{"run", "../internal/drive/cmd"}, args...)...)
	cmd.Env = append(os.Environ(), "FLOE=/nowhere/floe.sock", "FLOE_PANE=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err == nil
}

func TestDriveShowsTheScreenAfterEachStep(t *testing.T) {
	t.Parallel()
	out, errs, ok := runDrive(t, "-size", "70x12", "-set", "sidebar off",
		"ctrl+b", "%", "wait: 2 sh ", "text:echo $((40+2))", "enter", "wait:42", "click:5,3", "resize:60x10", "up")
	if !ok {
		t.Fatalf("it failed: %s\n%s", errs, out)
	}
	screens := strings.Split(out, "== ")[1:]
	if len(screens) != 10 {
		t.Fatalf("got %d screens, want one at the start and one for each step:\n%s", len(screens), out)
	}
	if strings.Contains(screens[0], " 2 sh ") || !strings.Contains(screens[3], " 2 sh ") {
		t.Errorf("the split should show after its step only:\n%s", out)
	}
	if !strings.Contains(screens[6], "42") {
		t.Errorf("what was typed should have run:\n%s", out)
	}
	if rows := strings.Split(strings.TrimSpace(screens[9]), "\n"); len(rows) != 11 { // with the name of the step
		t.Errorf("got %d rows after the resize, want 10:\n%s", len(rows)-1, screens[9])
	}
}

func TestDriveFailsWhenWhatItWaitsForNeverComes(t *testing.T) {
	t.Parallel()
	out, errs, ok := runDrive(t, "-last", "wait:no such text")
	if ok || !strings.Contains(errs, "not on the screen") {
		t.Errorf("it should fail and say so, got: %s", errs)
	}
	if strings.Count(out, "== ") != 1 || !strings.Contains(out, " 1 sh ") {
		t.Errorf("it should show the last screen:\n%s", out)
	}
}
