package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
)

// Each step is what a user types, in a home folder made up for the test.
func TestInstallForSandboxesIsApartFromTheUsersOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv(PaneEnv, "")
	// fsb passes on none of the variables that move an agent's settings.
	t.Setenv("QWEN_HOME", filepath.Join(home, "elsewhere"))
	notRunning := errors.New("not running")
	app := New(Options{Dial: func() (Server, error) { return nil, notRunning }, NotRunning: notRunning})
	floe := func(args ...string) string {
		t.Helper()
		var err error
		out := printed(t, func() { err = app.Run(append([]string{"agent"}, args...)) })
		if err != nil {
			t.Fatalf("floe agent %s: %v", args, err)
		}
		return strings.Join(strings.Fields(out), " ")
	}
	wants := func(out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("no %q in\n%s", w, out)
			}
		}
	}
	setup := filepath.Join(home, ".fsb", "setup")
	inSetup, skill := filepath.Join(setup, ".qwen", "settings.json"), filepath.Join(setup, ".agents", "skills", "floe", "SKILL.md")
	own := filepath.Join(home, "elsewhere", "settings.json")

	wants(floe("status"), "from "+setup+": nothing, until \"floe agent install NAME --sandbox\"")
	wants(floe("install", "qwen", "--sandbox"), "Added floe's hooks to "+inSetup, "Added floe's skill in "+skill, "from the next run of fsb")
	if _, err := os.Stat(own); err == nil {
		t.Error("it also installed the hooks for outside")
	}
	_, sandboxes, _ := strings.Cut(floe("status"), "For agents in a sandbox")
	wants(sandboxes, "qwen hooks: installed in "+inSetup, "skill: installed in "+skill+" (qwen)")

	floe("install", "qwen")
	outside, _, _ := strings.Cut(floe("status"), "For agents in a sandbox")
	wants(outside, "qwen hooks: installed in "+own)
	wants(floe("uninstall", "qwen", "--sandbox"), "Removed floe's hooks from "+inSetup, "Removed floe's skill from "+skill)
	outside, sandboxes, _ = strings.Cut(floe("status"), "For agents in a sandbox")
	wants(outside, "qwen hooks: installed in "+own)
	wants(sandboxes, "nothing, until")

	// What brings old ones up to date has to be typed with --sandbox too.
	if err := os.WriteFile(inSetup, []byte(strings.ReplaceAll(string(readFile(t, own)), "|| true", "|| :")), 0o600); err != nil {
		t.Fatal(err)
	}
	wants(floe("status"), "out of date in "+inSetup+"; floe agent install qwen --sandbox updates it")

	if err := app.Run([]string{"agent", "install", "qwen", "--sandbox", "--settings", own}); ExitCode(err) != exitUsage {
		t.Errorf("--sandbox with --settings: %v", err)
	}
	for _, h := range hooks.Harnesses() {
		out := floe("install", h.Name, "--sandbox")
		wants(out, setup+"/", "from the next run of fsb")
	}
	if _, sandboxes, _ = strings.Cut(floe("status"), "For agents in a sandbox"); strings.Count(sandboxes, ": installed in") < len(hooks.Harnesses()) {
		t.Errorf("not all are installed:\n%s", sandboxes)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
