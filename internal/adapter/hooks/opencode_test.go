package hooks

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observe"
)

var record = flag.Bool("record", false, "write what floe's plugins say to testdata")

// opencodeRecordings are what the plugins hear. OpenCode 2 was recorded; there is
// no recording of OpenCode 1 and Kilo Code, only what their source says.
var opencodeRecordings = []struct {
	dir, side string
	// shows is what floe shows as the plugin speaks.
	shows map[string][]string
}{
	{"opencode-2.5.1", "tui", map[string][]string{
		"interrupt-with-a-subagent": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey slow 25 working turn 1",
			"idle turn 1, Survey slow 25 working turn 1",
			"working turn 2, Survey slow 25 working turn 1",
			"idle turn 2, Survey slow 25 working turn 1",
			"idle turn 2, Survey slow 25 exited turn 1",
			"working turn 3, Survey slow 25 exited turn 1",
			"idle turn 3, Survey slow 25 exited turn 1",
		},
		"leave-and-return": {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2"},
		"nested-subagent-asks": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey delegate(please run) working turn 1",
			"working turn 1, Survey delegate(please run) working turn 1, Survey please run working turn 1",
			"idle turn 1, Survey delegate(please run) working turn 1, Survey please run working turn 1",
			"idle turn 1, Survey delegate(please run) working turn 1, Survey please run permission turn 1",
			"idle turn 1, Survey delegate(please run) exited turn 1, Survey please run permission turn 1",
			"working turn 2, Survey delegate(please run) exited turn 1, Survey please run permission turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run permission turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run working turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
			"idle turn 2, Survey delegate(please run) working turn 1, Survey please run exited turn 1",
			"idle turn 2, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
			"working turn 3, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
			"idle turn 3, Survey delegate(please run) exited turn 1, Survey please run exited turn 1",
		},
		"question-answered-then-dismissed": {"idle turn 0", "working turn 1", "input turn 1", "working turn 1", "idle turn 1", "working turn 2", "input turn 2", "working turn 2", "idle turn 2"},
		"turn-fails":                       {"idle turn 0", "working turn 1", "failed turn 1"},
	}},
	{"opencode-1-by-source", "server", map[string][]string{
		"another-session-prompted":  {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "idle turn 2", "working turn 3", "idle turn 3"},
		"fails-after-a-recovery":    {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "failed turn 2"},
		"interrupted-at-a-question": {"idle turn 0", "working turn 1", "input turn 1", "idle turn 1"},
		"permission-given":          {"idle turn 0", "working turn 1", "permission turn 1", "working turn 1", "idle turn 1"},
		"question-after-the-turn":   {"idle turn 0", "working turn 1", "idle turn 1", "working turn 2", "input turn 2", "working turn 2", "idle turn 2"},
		"subagent-asks": {
			"idle turn 0",
			"working turn 1",
			"working turn 1, Survey the tests working turn 1",
			"working turn 1, Survey the tests input turn 1",
			"working turn 1, Survey the tests working turn 1",
			"working turn 1, Survey the tests exited turn 1",
			"idle turn 1, Survey the tests exited turn 1",
		},
	}},
}

// said is the file with what a plugin said on hearing a recording.
func said(recording string) string { return strings.TrimSuffix(recording, ".jsonl") + ".said" }

func recordings(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", dir, "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no recordings in %s: %v", dir, err)
	}
	return files
}

func TestWhatOpenCodesPluginsSayShowsWhatItDoes(t *testing.T) {
	for _, r := range opencodeRecordings {
		for _, file := range recordings(t, r.dir) {
			name := strings.TrimSuffix(filepath.Base(file), ".jsonl")
			t.Run(r.dir+"/"+name, func(t *testing.T) {
				data, err := os.ReadFile(said(file))
				if err != nil {
					t.Fatal(err)
				}
				if got := showsOf(t, data); !slices.Equal(got, r.shows[name]) {
					t.Errorf("got\n%q,\nwant\n%q", got, r.shows[name])
				}
			})
		}
	}
}

// showsOf gives a lifecycle the lines that a plugin wrote.
func showsOf(t *testing.T, lines []byte) []string {
	t.Helper()
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	l := lifecycle.New()
	var out []string
	last := ""
	for line := range bytes.Lines(lines) {
		ev, err := observe.Read(line, "")
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		at = at.Add(time.Second)
		for _, o := range ev.Observations {
			o.At, o.Who.Process, o.Who.Window = at, lifecycle.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil {
				t.Errorf("%s: %v", line, err)
			}
		}
		if now := shows(l); now != last {
			out = append(out, now)
			last = now
		}
	}
	return out
}

// javascript is a runtime for the plugins: one there is, or the one within
// OpenCode, which is Bun.
func javascript(t *testing.T) []string {
	t.Helper()
	for _, name := range []string{"node", "bun"} {
		if path, err := exec.LookPath(name); err == nil {
			return []string{path}
		}
	}
	path, err := exec.LookPath("opencode")
	if err != nil {
		t.Skip("there is no node, bun or opencode to run the plugins with")
	}
	return []string{"/usr/bin/env", "BUN_BE_BUN=1", path}
}

// hosted is how a plugin is run.
type hosted struct {
	harness         Harness
	side, recording string
	// floe is what it runs, or else one that notes what it is told.
	floe string
	env  []string
	args []string
	// silent is for one that may not run floe.
	silent bool
}

// run returns what the plugin told floe.
func (h hosted) run(t *testing.T) []byte {
	t.Helper()
	js := javascript(t)
	dir := t.TempDir()
	if _, err := h.harness.Install(filepath.Join(dir, "plugins")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "said")
	floe := h.floe
	if floe == "" {
		floe = filepath.Join(dir, "floe")
		// The last word is only there once all others are.
		script := "#!/bin/sh\ncat > '" + out + "'\necho \"$*\" > '" + out + ".all'\n"
		if err := os.WriteFile(floe, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	driver, err := filepath.Abs(filepath.Join("testdata", "opencode.js"))
	if err != nil {
		t.Fatal(err)
	}
	recording, err := filepath.Abs(h.recording)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	args := append(js[1:], driver, filepath.Join(dir, "plugins"), h.side, recording)
	cmd := exec.CommandContext(ctx, js[0], append(args, h.args...)...)
	cmd.Env = append(os.Environ(), "HOME="+dir, "FLOE_PANE=1", "FLOE_BIN="+floe)
	cmd.Env = append(cmd.Env, h.env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if printed, err := cmd.Output(); err != nil || string(printed) != "heard all\n" {
		t.Fatalf("the plugin printed %q and %q: %v", printed, stderr.String(), err)
	}
	if h.silent {
		// It would have started floe before it heard all.
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the plugin ran floe: %v", err)
		}
		return nil
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if args, err := os.ReadFile(out + ".all"); err == nil && len(args) > 0 {
			if want := "agent observe --quiet --kind " + h.harness.Name + " --pid "; !strings.HasPrefix(string(args), want) {
				t.Errorf("the plugin ran floe %s, want %s", args, want)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the plugin's floe does not end with it")
		}
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOpenCodesPluginsSayWhatTheyHear(t *testing.T) {
	for _, r := range opencodeRecordings {
		for _, file := range recordings(t, r.dir) {
			t.Run(file, func(t *testing.T) {
				got := hosted{harness: opencodeHarness, side: r.side, recording: file}.run(t)
				if *record {
					if err := os.WriteFile(said(file), got, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(said(file))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("the plugin said\n%s\nwant\n%s", got, want)
				}
				if r.side == "server" {
					if kilo := (hosted{harness: kiloHarness, side: r.side, recording: file}).run(t); !bytes.Equal(kilo, want) {
						t.Errorf("Kilo Code's said\n%s", kilo)
					}
				}
			})
		}
	}
}

func TestOpenCodesPluginsDoNothingWhereTheyHaveNothingToSay(t *testing.T) {
	v1 := filepath.Join("testdata", "opencode-1-by-source", "permission-given.jsonl")
	for name, h := range map[string]hosted{
		"OpenCode 2 outside floe":     {side: "tui", recording: filepath.Join("testdata", "opencode-2.5.1", "turn-fails.jsonl"), env: []string{"FLOE_PANE="}},
		"OpenCode 1 outside floe":     {side: "server", recording: v1, env: []string{"FLOE_PANE="}},
		"a server that windows share": {side: "server", recording: v1, args: []string{"serve"}},
	} {
		t.Run(name, func(t *testing.T) {
			h.harness, h.silent = opencodeHarness, true
			h.run(t)
		})
	}
}

func TestOpenCodesPluginsDoWithoutFloe(t *testing.T) {
	for _, r := range opencodeRecordings {
		h := hosted{harness: opencodeHarness, side: r.side, recording: recordings(t, r.dir)[0], silent: true}
		h.floe = filepath.Join(t.TempDir(), "missing")
		h.run(t)
		// One that ends at once breaks the pipe.
		h.floe = "/usr/bin/true"
		h.run(t)
	}
}

// While OpenCode's server is gone, its windows hear nothing.
func TestWhatNoEventToldIsSeenInTheEnd(t *testing.T) {
	recording := filepath.Join(t.TempDir(), "lost.jsonl")
	if err := os.WriteFile(recording, []byte(`{"lost":true,"type":"session.created","data":{"sessionID":"a","location":{"directory":"/"}}}
{"lost":true,"type":"session.execution.started","data":{"sessionID":"a"}}
{"lost":true,"type":"permission.asked","data":{"id":"p","sessionID":"a","action":"shell","resources":["make"]}}
{"route":{"type":"session","sessionID":"a"}}
{"lost":true,"type":"permission.replied","data":{"sessionID":"a","requestID":"p"},"looks":8}
{"lost":true,"type":"session.execution.succeeded","data":{"sessionID":"a"},"looks":8}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := showsOf(t, hosted{harness: opencodeHarness, side: "tui", recording: recording}.run(t))
	if want := []string{"idle turn 0", "working turn 1", "permission turn 1", "working turn 1", "idle turn 1"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWhereThePluginsOfOpenCodeGo(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for _, c := range []struct {
		harness Harness
		env     map[string]string
		want    string
	}{
		{opencodeHarness, nil, "/home/me/.config/opencode/plugins"},
		{opencodeHarness, map[string]string{"XDG_CONFIG_HOME": "/xdg"}, "/xdg/opencode/plugins"},
		{opencodeHarness, map[string]string{"XDG_CONFIG_HOME": "/xdg", "OPENCODE_CONFIG_DIR": "/oc"}, "/oc/plugins"},
		{kiloHarness, map[string]string{"OPENCODE_CONFIG_DIR": "/oc"}, "/home/me/.config/kilo/plugins"},
		{kiloHarness, map[string]string{"KILO_CONFIG_DIR": "/k"}, "/k/plugins"},
	} {
		got, err := c.harness.SettingsPath(func(name string) string { return c.env[name] })
		if err != nil || got != c.want {
			t.Errorf("%s with %v: %s, %v, want %s", c.harness.Name, c.env, got, err, c.want)
		}
	}
}

func TestInstallingInOpenCodeLeavesTheUsersPluginsAlone(t *testing.T) {
	for _, h := range []Harness{opencodeHarness, kiloHarness} {
		dir := t.TempDir()
		mine := filepath.Join(dir, "mine.js")
		if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, f := range []func(string) (Change, error){h.Install, h.Uninstall} {
			if ch, err := f(dir); err != nil || !ch.Changed {
				t.Fatalf("%s: %+v, %v", h.Name, ch, err)
			}
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "*")); !slices.Equal(left, []string{mine}) {
			t.Errorf("%s: left %v", h.Name, left)
		}
	}
	if !bytes.Contains(kiloPlugins[1].text, []byte(`KIND = "kilo"`)) {
		t.Error("Kilo Code's plugin says that it is another agent")
	}
}
