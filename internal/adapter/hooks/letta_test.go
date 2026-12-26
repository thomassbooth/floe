package hooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/observe"
)

// lettaRuntime is node or bun, or the one that FLOE_TEST_JS names.
func lettaRuntime(t *testing.T) string {
	t.Helper()
	for _, name := range []string{os.Getenv("FLOE_TEST_JS"), "node", "bun"} {
		if path, err := exec.LookPath(name); name != "" && err == nil {
			return path
		}
	}
	t.Skip("there is no node or bun to run the mod with")
	return ""
}

// playLetta plays a script of testdata/letta to the mod, and returns how it ran
// floe and what it wrote to it, which is "" if it does not listen.
func playLetta(t *testing.T, script, panels string, env ...string) (args, said string) {
	t.Helper()
	runtime, dir := lettaRuntime(t), t.TempDir()
	if _, err := lettaHarness.Install(dir); err != nil {
		t.Fatal(err)
	}
	floe, out := filepath.Join(dir, "floe"), filepath.Join(dir, "out")
	stub := fmt.Sprintf("#!/bin/sh\necho \"$@\" > '%s.args'\ncat > '%[1]s.part'\nmv '%[1]s.part' '%[1]s'\n", out)
	if err := os.WriteFile(floe, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(runtime, "testdata/letta/run.mjs", filepath.Join(dir, "floe.mjs"), "testdata/letta/"+script+".jsonl", panels)
	cmd.Env = append(append(os.Environ(), "FLOE_BIN="+floe), env...)
	printed, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, printed)
	}
	if string(printed) == "idle\n" {
		return "", ""
	}
	if len(printed) > 0 {
		t.Errorf("it printed %q", printed)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if data, err := os.ReadFile(out); err == nil {
			ran, _ := os.ReadFile(out + ".args")
			return string(ran), string(data)
		}
		if time.Now().After(deadline) {
			t.Fatal("the mod did not let go of floe")
		}
	}
}

// The events are shaped as src/mods/types.ts of letta-ai/letta-code 0.34.117.
func TestLettasModSaysWhatItDoes(t *testing.T) {
	t.Parallel()
	args, said := playLetta(t, "events", "true", "FLOE_PANE=1")
	if !strings.HasPrefix(args, "agent observe --quiet --kind letta --pid ") {
		t.Errorf("it ran floe %s", args)
	}
	saidAs(t, said, "events")
}

// saidAs checks what the mod said of a script against what it should have.
func saidAs(t *testing.T, said, script string) {
	t.Helper()
	want, err := os.ReadFile("testdata/letta/" + script + ".said.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if got := regexp.MustCompile(`,"at":"[^"]*"`).ReplaceAllString(said, ""); got != string(want) {
		t.Errorf("it said\n%s\nwant\n%s", got, want)
	}
	for _, line := range strings.Split(strings.TrimSpace(said), "\n") {
		if _, err := observe.Read([]byte(line), ""); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

// The list is shaped as SubagentLifecycleItem in src/agent/subagent-state.ts of
// letta-ai/letta-code 0.34.124, which no event tells of a change in.
func TestLettasSubagentsAreShown(t *testing.T) {
	t.Parallel()
	_, said := playLetta(t, "subagents", "true", "FLOE_PANE=1")
	saidAs(t, said, "subagents")
	want := []string{
		"idle turn 0",
		"working turn 1",
		"working turn 1, Survey the tests working turn 1",
		"working turn 1, Survey the tests working turn 1, Watch the build working turn 1",
		"working turn 1, Survey the tests working turn 1, Watch the build working turn 1, working turn 1",
		"working turn 1, Survey the tests exited turn 1, Watch the build working turn 1, working turn 1",
		// The window's agent rests, and those in the background go on.
		"idle turn 1, Survey the tests exited turn 1, Watch the build working turn 1, working turn 1",
		"idle turn 1, Survey the tests exited turn 1, Watch the build exited turn 1, working turn 1",
		"idle turn 1, Survey the tests exited turn 1, Watch the build exited turn 1, exited turn 1",
	}
	if got := showsOf(t, []byte(said)); !slices.Equal(got, want) {
		t.Errorf("it shows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLettasModDoesNothingElsewhere(t *testing.T) {
	for _, tt := range []struct {
		panels string
		env    []string
	}{
		{"true", []string{"FLOE_PANE="}},
		{"false", []string{"FLOE_PANE=1"}},
		{"true", []string{"FLOE_PANE=1", "LETTA_CODE_AGENT_ROLE=subagent"}},
	} {
		if args, _ := playLetta(t, "events", tt.panels, tt.env...); args != "" {
			t.Errorf("with %q and panels %s it ran floe %s", tt.env, tt.panels, args)
		}
	}
}

func TestLettasModComesAndGoes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mods")
	if ch, err := lettaHarness.Install(dir); err != nil || !ch.Changed {
		t.Fatalf("%+v, %v", ch, err)
	}
	if st, err := lettaHarness.Status(dir); err != nil || !st.Current() {
		t.Errorf("%+v, %v", st, err)
	}
	if ch, err := lettaHarness.Uninstall(dir); err != nil || ch.Removed != 1 {
		t.Errorf("%+v, %v", ch, err)
	}
}

func TestLettasModsDirCanMove(t *testing.T) {
	older := t.TempDir()
	if err := os.Mkdir(filepath.Join(older, "extensions"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LETTA_MODS_DIR": "/m", "LETTA_CONFIG_DIR": "/c"}, "/m"},
		{map[string]string{"LETTA_CONFIG_DIR": "/c"}, "/c/mods"},
		{map[string]string{"LETTA_CONFIG_DIR": older}, filepath.Join(older, "extensions")},
	} {
		if dir, err := LettaModsDir(func(name string) string { return tt.env[name] }); err != nil || dir != tt.want {
			t.Errorf("%v: %q, %v", tt.env, dir, err)
		}
	}
}
