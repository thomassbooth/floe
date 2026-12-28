package e2e

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMsgActsOnTheWindowItRunsInNotTheFocusedOne(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	// Window 2 waits for a signal, then renames whichever window it runs
	// in. By then window 1 has focus, so the message must not go there.
	signal := filepath.Join(t.TempDir(), "go")
	tm.typeLine("while [ ! -e " + signal + " ]; do sleep 0.1; done; " + binary + " msg rename-window logs")
	tm.prefix("h")
	tm.typeLine("echo focused-left; touch " + signal)
	tm.waitFor("focused-left")
	for _, l := range tm.lines() {
		if column(l, "focused-left") > 50 {
			t.Fatalf("window 1 should have focus: %q", l)
		}
	}

	tm.waitFor(" 2 logs ")
	if s := tm.screen(); strings.Contains(s, " 1 logs ") {
		t.Fatalf("only window 2 should be renamed:\n%s", s)
	}
}

func TestMsgSplitsTheWindowItRunsIn(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(binary + " msg split-right")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	if l := tm.lines()[0]; !strings.HasPrefix(l, "╭─ ") || !strings.Contains(l, "┬─ 2 sh ") {
		t.Fatalf("expected windows 1 and 2 side by side: %q", l)
	}
}

func TestMsgOpensANewWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(binary + " msg new-window")
	tm.waitFor(" 2 sh ")
	tm.waitCell(25, 7, "╭") // centered, as ctrl+b c opens it
}

func TestMsgCannotSwitchSessions(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(binary + " msg next-session; echo code=$?")
	tm.waitFor("code=2")
	tm.waitFor("next-session only works from the keyboard")
}

func TestMsgReportsMistakesWithAnExitCode(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.typeLine(binary + " msg bogus; echo code=$?")
	tm.waitFor("code=2")
	tm.waitFor(`unknown command "bogus"`)
}

func TestMsgFromOutsideFloeActsOnTheFocusedWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")

	msg := exec.Command(binary, "msg", "rename-window", "outside")
	msg.Env = tm.env
	if out, err := msg.CombinedOutput(); err != nil {
		t.Fatalf("floe msg: %v: %s", err, out)
	}
	tm.waitFor(" 2 outside ")
}

func TestMsgWithoutAServerSaysSoAndStartsNone(t *testing.T) {
	t.Parallel()
	runtime := runtimeDir(t)
	env := []string{"FLOE_RUNTIME_DIR=" + runtime, "XDG_STATE_HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir()}

	msg := exec.Command(binary, "msg", "tidy")
	msg.Env = env
	out, err := msg.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "no floe server is running") {
		t.Fatalf("expected no server, got %v: %s", err, out)
	}

	kill := exec.Command(binary, "kill-server")
	kill.Env = env
	if out, err := kill.CombinedOutput(); err == nil || !strings.Contains(string(out), "no floe server is running") {
		t.Fatalf("floe msg should not have started a server: %v: %s", err, out)
	}
}
