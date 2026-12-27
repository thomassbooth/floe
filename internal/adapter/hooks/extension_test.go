package hooks

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observe"
	"github.com/thomassbooth/floe/internal/observed"
)

// runtimeEnv names a JavaScript runtime for the tests, where neither node nor
// bun is on the path.
const runtimeEnv = "FLOE_TEST_JS"

func jsRuntime(t *testing.T) string {
	t.Helper()
	if path := os.Getenv(runtimeEnv); path != "" {
		return path
	}
	for _, name := range []string{"node", "bun"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skip("there is no node or bun to run the extension with")
	return ""
}

func writeExtension(t *testing.T, h Harness) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := h.Install(dir); err != nil {
		t.Fatal(err)
	}
	found, _ := filepath.Glob(filepath.Join(dir, "*.js"))
	if len(found) != 1 {
		t.Fatalf("installed %v", found)
	}
	return found[0]
}

// runExtension plays a script to the extension of an agent, with env on top.
func runExtension(t *testing.T, h Harness, script string, env ...string) {
	t.Helper()
	if !filepath.IsAbs(script) {
		script = filepath.Join("testdata", "extensions", script)
	}
	cmd := exec.Command(jsRuntime(t), filepath.Join("testdata", "extensions", "run.mjs"), writeExtension(t, h), script)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
}

// extensionSays plays a script to the extension of an agent and returns what that
// writes to floe.
func extensionSays(t *testing.T, h Harness, script string) string {
	t.Helper()
	dir := t.TempDir()
	floe, said := filepath.Join(dir, "floe"), filepath.Join(dir, "said")
	// It appends "end" once the extension lets go of it.
	program := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> '%s.args'\ncat >> '%[1]s'\necho end >> '%[1]s.ends'\n", said)
	if err := os.WriteFile(floe, []byte(program), 0o755); err != nil {
		t.Fatal(err)
	}
	artifacts, err := filepath.Abs(filepath.Join("testdata", "extensions", strings.TrimSuffix(filepath.Base(script), ".jsonl")))
	if err != nil {
		t.Fatal(err)
	}
	runExtension(t, h, script, "FLOE_PANE=1", "FLOE_BIN="+floe, "ARTIFACTS="+artifacts)
	var args []byte
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		args, _ = os.ReadFile(said + ".args")
		ends, _ := os.ReadFile(said + ".ends")
		if starts := bytes.Count(args, []byte("\n")); starts > 0 && starts == bytes.Count(ends, []byte("\n")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a floe still runs after the agent: started %q, ended %q", args, ends)
		}
	}
	if !regexp.MustCompile(`^agent observe --kind ` + h.Name + ` --pid \d+ --quiet\n`).Match(args) {
		t.Errorf("it ran floe with %q", args)
	}
	data, err := os.ReadFile(said)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ownIDs are those the extension makes up, and when it said something.
var ownIDs = regexp.MustCompile(`\d+-\d{10,}-|,"at":"[^"]*"`)

func saidAt(line string) string {
	_, at, _ := strings.Cut(line, `"at":"`)
	return at
}

// The .said.jsonl files have what the extensions write for the .jsonl scripts,
// which are shaped as Pi's docs/extensions.md and types.d.ts and as OMP's
// extensibility/extensions/types.ts and task/session-observer-registry.ts say.
// OMP 19.8.14 was seen to say what is in its script, and can be answered, and so
// was Pi 1.11.0 with the package pi-subagents 0.91.0, whose runs Pi has no word for.
// The script of the package @tintinweb/pi-subagents is shaped as its README's
// "Events" and src/subagent-info.ts say.
func TestExtensionsSayWhatTheAgentDoes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		h      Harness
		script string
	}{{piHarness, "pi-1.11.0"}, {piHarness, "pi-subagents-0.91.0"}, {piHarness, "pi-subagents-tintinweb-0.27.0"}, {ompHarness, "omp-19.8.12"}, {ompHarness, "omp-19.8.14"}} {
		t.Run(tt.script, func(t *testing.T) {
			data := extensionSays(t, tt.h, tt.script+".jsonl")
			// One floe may still write when the next, for another session, does.
			lines := strings.SplitAfter(data, "\n")
			slices.SortStableFunc(lines, func(a, b string) int { return cmp.Compare(saidAt(a), saidAt(b)) })
			got := ownIDs.ReplaceAllString(strings.Join(lines, ""), "")
			golden := filepath.Join("testdata", "extensions", tt.script+".said.jsonl")
			want, _ := os.ReadFile(golden)
			if got != string(want) {
				t.Errorf("%s differs from what it wrote:\n%s", golden, got)
			}
		})
	}
}

func TestExtensionsLeaveTheAgentAloneWithoutFloe(t *testing.T) {
	for _, h := range []Harness{piHarness, ompHarness} {
		script := map[string]string{"pi": "pi-1.11.0.jsonl", "omp": "omp-19.8.12.jsonl"}[h.Name]
		for name, env := range map[string][]string{
			"outside floe":    {"FLOE_PANE=", "FLOE_BIN=/no/such/floe"},
			"floe is missing": {"FLOE_PANE=1", "FLOE_BIN=/no/such/floe"},
			"floe goes away":  {"FLOE_PANE=1", "FLOE_BIN=/usr/bin/true"},
			"floe fails":      {"FLOE_PANE=1", "FLOE_BIN=/usr/bin/false"},
		} {
			t.Run(h.Name+" when "+name, func(t *testing.T) { runExtension(t, h, script, env...) })
		}
	}
}

// The package pi-subagents runs its background agents in a Pi of their own, which
// loads Pi's extensions in the window of the Pi that started them.
func TestPiSaysNothingOfItselfAsASubagent(t *testing.T) {
	notes := filepath.Join(t.TempDir(), "notes")
	runExtension(t, piHarness, "pi-1.11.0.jsonl", "FLOE_PANE=1", "FLOE_BIN=/usr/bin/true", "PI_SUBAGENT_CHILD=1", "NOTES="+notes)
	if got, err := os.ReadFile(notes); err == nil {
		t.Errorf("it took the session for the window's:\n%s", got)
	}
}

func TestPiIsToldOfFloeOnceASession(t *testing.T) {
	dir := t.TempDir()
	on := func(in, event, more string) string {
		return fmt.Sprintf(`{"in":"%s",%s"on":"%s","event":{"messageType":"user","prompt":"Go"}}`, in, more, event)
	}
	start, prompt, end := on("a", "session_start", ""), on("a", "before_agent_start", ""), on("a", "session_shutdown", "")
	const old, note = `"old":true,`, `{"type":"custom_message","customType":"floe","content":"You are in a window of floe","display":false}`
	for name, tt := range map[string]struct {
		lines []string
		want  int
	}{
		"several prompts":           {[]string{start, prompt, prompt, prompt}, 1},
		"after compaction":          {[]string{start, prompt, on("a", "session_compact", `"entries":[],`), prompt, prompt}, 2},
		"compaction that keeps it":  {[]string{start, prompt, on("a", "session_compact", ""), prompt}, 1},
		"no session of its":         {[]string{prompt}, 0},
		"resumed or reloaded":       {[]string{start, prompt, end, on("b", "session_start", ""), on("b", "before_agent_start", "")}, 1},
		"resumed after compaction":  {[]string{start, prompt, end, on("b", "session_start", `"entries":[],`), on("b", "before_agent_start", "")}, 2},
		"forked":                    {[]string{on("a", "session_start", `"id":"s2","entries":[`+note+`],`), on("a", "before_agent_start", `"id":"s2",`)}, 0},
		"back to before it":         {[]string{start, prompt, on("a", "session_tree", `"entries":[],`), prompt}, 2},
		"a Pi that keeps it unseen": {[]string{on("a", "session_start", old), on("a", "before_agent_start", old), on("a", "before_agent_start", old), on("a", "session_compact", old), on("a", "before_agent_start", old)}, 2},
		// Another agent runs it so, in a window that is not its own.
		"without a screen": {[]string{start, `{"in":"a","mode":"print","on":"before_agent_start","event":{"prompt":"Go"}}`}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			script, notes := filepath.Join(t.TempDir(), "script"), filepath.Join(t.TempDir(), "notes")
			if err := os.WriteFile(script, []byte(strings.Join(tt.lines, "\n")), 0o644); err != nil {
				t.Fatal(err)
			}
			runExtension(t, piHarness, script, "FLOE_PANE=1", "FLOE_BIN=/usr/bin/true", "NOTES="+notes)
			got, _ := os.ReadFile(notes)
			if n := strings.Count(string(got), `"content":"You are in a window of floe`); n != tt.want || strings.Count(string(got), `"display":false`) != n {
				t.Errorf("told %d times, want %d:\n%s", n, tt.want, got)
			}
		})
	}
	outside := filepath.Join(dir, "outside")
	runExtension(t, piHarness, "pi-1.11.0.jsonl", "FLOE_PANE=", "NOTES="+outside)
	if _, err := os.Stat(outside); err == nil {
		t.Error("Pi was told of floe outside it")
	}
}

// Both can be in one directory, as PI_CODING_AGENT_DIR is for either agent.
func TestExtensionsKeepOutOfTheOtherAgent(t *testing.T) {
	for _, tt := range []struct {
		h      Harness
		script string
	}{{piHarness, "omp-19.8.12.jsonl"}, {ompHarness, "pi-1.11.0.jsonl"}} {
		said := filepath.Join(t.TempDir(), "said")
		floe := said + ".sh"
		if err := os.WriteFile(floe, []byte("#!/bin/sh\necho ran > '"+said+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		runExtension(t, tt.h, tt.script, "FLOE_PANE=1", "FLOE_BIN="+floe)
		if _, err := os.Stat(said); err == nil {
			t.Errorf("%s's extension spoke up in the other agent", tt.h.Name)
		}
	}
}

// replaySaid plays what an extension writes, and returns each change in what
// shows of the agent.
func replaySaid(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "extensions", name+".said.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	l := lifecycle.New()
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	var out []string
	last := ""
	for lines := bufio.NewScanner(f); lines.Scan(); {
		ev, err := observe.Read(lines.Bytes(), "")
		if err != nil {
			t.Fatalf("%s: %v", lines.Text(), err)
		}
		at = at.Add(time.Second)
		for _, o := range ev.Observations {
			o.At, o.Who.Process, o.Who.Window = at, observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Fatalf("%s: %v", lines.Text(), err)
			}
		}
		if now := shows(l); now != last {
			said, _, _ := strings.Cut(strings.TrimPrefix(regexp.MustCompile(`"event":"\w+"`).FindString(lines.Text()), `"event":"`), `"`)
			out = append(out, said+": "+now)
			last = now
		}
	}
	return out
}

func TestWhatExtensionsSayShowsWhatTheAgentDoes(t *testing.T) {
	for name, want := range map[string][]string{
		"pi-1.11.0": {
			"started: idle turn 0",
			"turn_started: working turn 1",
			"asked: permission turn 1",
			"settled: working turn 1",
			"asked: input turn 1",
			"settled: working turn 1",
			"turn_ended: idle turn 1",
			"turn_started: working turn 2",
			"turn_ended: failed turn 2",
			"turn_started: working turn 3",
			"turn_ended: idle turn 3",
			"turn_started: working turn 4",
			"turn_ended: idle turn 4",
			"turn_started: working turn 5",
		},
		"pi-subagents-0.91.0": {
			"started: idle turn 0",
			"turn_started: working turn 1",
			"child_started: working turn 1, Count the domain working turn 1",
			"child_ended: working turn 1, Count the domain exited turn 1",
			"child_started: working turn 1, Count the domain exited turn 1, Count the domain working turn 1",
			"child_started: working turn 1, Count the domain exited turn 1, Count the domain working turn 1, Count the agent working turn 1",
			"turn_ended: idle turn 1, Count the domain exited turn 1, Count the domain working turn 1, Count the agent working turn 1",
			"child_ended: idle turn 1, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent working turn 1",
			"child_ended: idle turn 1, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1",
			"turn_started: working turn 2, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1",
			"child_started: working turn 2, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1, Read the docs working turn 1",
			"child_started: working turn 2, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1, Read the docs working turn 1, Read the tests working turn 1",
			"child_ended: working turn 2, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1, Read the docs working turn 1, Read the tests exited turn 1",
			"child_ended: working turn 2, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1",
			"turn_ended: idle turn 2, Count the domain exited turn 1, Count the domain exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1",
		},
		"pi-subagents-tintinweb-0.27.0": {
			"started: idle turn 0",
			"turn_started: working turn 1",
			"child_started: working turn 1, Count the domain working turn 1",
			"child_started: working turn 1, Count the domain working turn 1, Count its tests working turn 1",
			"child_ended: working turn 1, Count the domain working turn 1, Count its tests exited turn 1",
			"child_ended: working turn 1, Count the domain exited turn 1, Count its tests exited turn 1",
			"child_started: working turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent working turn 1",
			"child_started: working turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent working turn 1, Read the docs working turn 1",
			"turn_ended: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent working turn 1, Read the docs working turn 1",
			"child_started: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent working turn 1, Read the docs working turn 1, Read the tests working turn 1",
			"child_started: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent working turn 1, Read the docs working turn 1, Read the tests working turn 1, Survey the hooks working turn 1",
			"child_ended: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent working turn 1, Read the docs working turn 1, Read the tests working turn 1, Survey the hooks exited turn 1",
			"child_ended: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs working turn 1, Read the tests working turn 1, Survey the hooks exited turn 1",
			"child_ended: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests working turn 1, Survey the hooks exited turn 1",
			"child_ended: idle turn 1, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1, Survey the hooks exited turn 1",
			"turn_started: working turn 2, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1, Survey the hooks exited turn 1",
			"child_started: working turn 2, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests working turn 1, Survey the hooks exited turn 1",
			"child_ended: working turn 2, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1, Survey the hooks exited turn 1",
			"child_started: working turn 2, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1, Survey the hooks exited turn 1, Read the changelog working turn 1",
			"child_ended: working turn 2, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1, Survey the hooks exited turn 1, Read the changelog exited turn 1",
			"turn_ended: idle turn 2, Count the domain exited turn 1, Count its tests exited turn 1, Count the agent exited turn 1, Read the docs exited turn 1, Read the tests exited turn 1, Survey the hooks exited turn 1, Read the changelog exited turn 1",
		},
		"omp-19.8.12": {
			"started: idle turn 0",
			"turn_started: working turn 1",
			"asked: permission turn 1",
			"settled: working turn 1",
			"asked: input turn 1",
			"tool_ended: working turn 1",
			"child_started: working turn 1, Survey the tests working turn 1",
			"child_started: working turn 1, Survey the tests working turn 1, Read the docs working turn 1",
			"child_ended: working turn 1, Survey the tests working turn 1, Read the docs exited turn 1",
			"child_ended: working turn 1, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_ended: idle turn 1, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_started: working turn 2, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_ended: idle turn 2, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_started: working turn 3, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_ended: failed turn 3, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_started: working turn 4, Survey the tests exited turn 1, Read the docs exited turn 1",
			"asked: input turn 4, Survey the tests exited turn 1, Read the docs exited turn 1",
			"settled: working turn 4, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_ended: idle turn 4, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_started: working turn 5, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_ended: idle turn 5, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_started: working turn 6, Survey the tests exited turn 1, Read the docs exited turn 1",
			"turn_ended: idle turn 6, Survey the tests exited turn 1, Read the docs exited turn 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := replaySaid(t, name); !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestExtensionsGoWhereTheAgentLooks(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for _, tt := range []struct {
		h    Harness
		env  map[string]string
		want string
	}{
		{piHarness, nil, "/home/me/.pi/agent/extensions"},
		{piHarness, map[string]string{"PI_CODING_AGENT_DIR": "~/pi"}, "/home/me/pi/extensions"},
		{piHarness, map[string]string{"PI_CODING_AGENT_DIR": "/etc/pi"}, "/etc/pi/extensions"},
		{ompHarness, nil, "/home/me/.omp/agent/extensions"},
		{ompHarness, map[string]string{"PI_CONFIG_DIR": ".omp2"}, "/home/me/.omp2/agent/extensions"},
		{ompHarness, map[string]string{"PI_CODING_AGENT_DIR": "/etc/pi"}, "/etc/pi/extensions"},
		{ompHarness, map[string]string{"PI_CODING_AGENT_DIR": "/etc/pi", "OMP_PROFILE": "work"}, "/home/me/.omp/profiles/work/agent/extensions"},
		{ompHarness, map[string]string{"OMP_PROFILE": "default"}, "/home/me/.omp/agent/extensions"},
	} {
		got, err := tt.h.SettingsPath(func(name string) string { return tt.env[name] })
		if err != nil || got != tt.want {
			t.Errorf("%s with %v: %q, %v; want %q", tt.h.Name, tt.env, got, err, tt.want)
		}
	}
	if got, err := OMPExtensionsPath(func(string) string { return "../x" }); err == nil {
		t.Errorf("a profile that is none gave %q", got)
	}
}

func TestExtensionsOfTwoAgentsShareADirectory(t *testing.T) {
	dir := t.TempDir()
	for _, h := range []Harness{piHarness, ompHarness} {
		if ch, err := h.Install(dir); err != nil || !ch.Changed {
			t.Fatalf("install %s: %+v, %v", h.Name, ch, err)
		}
	}
	if ch, err := piHarness.Uninstall(dir); err != nil || ch.Removed != 1 {
		t.Fatalf("uninstall: %+v, %v", ch, err)
	}
	if st, err := piHarness.Status(dir); err != nil || !st.None() {
		t.Errorf("Pi's is %+v, %v", st, err)
	}
	if st, err := ompHarness.Status(dir); err != nil || !st.Current() {
		t.Errorf("OMP's is %+v, %v", st, err)
	}
}
