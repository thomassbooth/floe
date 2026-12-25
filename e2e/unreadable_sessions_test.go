package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A file from a newer floe, as after a downgrade, and one cut short.
func TestSavedSessionsThatCannotBeReadAreKept(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(string) string{
		"newer version": func(s string) string { return strings.Replace(s, `"version": 1`, `"version": 99`, 1) },
		"cut short":     func(s string) string { return s[:len(s)-10] },
	} {
		t.Run(name, func(t *testing.T) {
			state, runtime := t.TempDir(), runtimeDir(t)
			saved, damaged, _ := damagedSessions(t, state, runtime, damage)

			tm := launchWith(t, options{w: 240, h: 30, state: state, runtime: runtime})
			tm.waitPrompts(1)
			// The new session is saved over the old file.
			waitSaved(t, state, 1)

			kept := saved + ".backup-1"
			requireFile(t, kept, damaged)
			tm.waitFor("kept in " + kept)
			log, err := os.ReadFile(filepath.Join(state, "floe", "server.log"))
			if err != nil || !strings.Contains(string(log), kept) {
				t.Errorf("the server log should say where the file went: %v: %s", err, log)
			}
		})
	}
}

// The first to connect may be a script or an agent's hook, which shows no
// notices, so the message has to wait for someone who can see it.
func TestAScriptDoesNotSwallowTheNoticeAboutSavedSessions(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	saved, damaged, env := damagedSessions(t, state, runtime, func(string) string { return "{not json" })

	cmd := exec.Command(binary, "new", "-d", "-s", "scripted")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("floe new: %v: %s", err, out)
	}
	tm := launchWith(t, options{w: 240, h: 30, state: state, runtime: runtime})
	tm.waitFor("kept in " + saved + ".backup-1")
	requireFile(t, saved+".backup-1", damaged)
}

// damagedSessions saves two windows, stops the server and damages the file.
// env reaches a server started on the same state.
func damagedSessions(t *testing.T, state, runtime string, damage func(string) string) (path, contents string, env []string) {
	t.Helper()
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	waitSaved(t, state, 2)
	tm.killServer()
	tm.waitExit()

	path = filepath.Join(state, "floe", "sessions.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	contents = damage(string(raw))
	if contents == string(raw) {
		t.Fatalf("the file was not damaged: %s", raw)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, contents, tm.env
}

func requireFile(t *testing.T, path, want string) {
	t.Helper()
	if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
		t.Fatalf("%s should hold the file as it was: %v: %s", path, err, raw)
	}
}
