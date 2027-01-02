package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestWhatFsbPrintsIsRead(t *testing.T) {
	t.Parallel()
	for out, want := range map[string][3]int{"fsb 0.1.0\n": {0, 1, 0}, "fsb 12.3.45-rc1 (abc)": {12, 3, 45}} {
		if got, ok := parseVersion(out); !ok || got != want {
			t.Errorf("%q is read as %v, %v", out, got, ok)
		}
	}
	for _, out := range []string{"", "fsb", "fsb one.2.3", "other 1.2.3", "fsb 1.2", "--version"} {
		if got, ok := parseVersion(out); ok {
			t.Errorf("%q is read as the version %v", out, got)
		}
	}
	got := parseDryRun("start    /bin/sh\nproject  floe\nroot     /src/a b\nhome     /h/.fsb/projects/a\\nb\\\\c\\u{1b}\nlater    x\nnoise\n")
	if want := (project{home: "/h/.fsb/projects/a\nb\\c\x1b", root: "/src/a b"}); got != want {
		t.Errorf("read %+v, want %+v", got, want)
	}
}

// trial is a Runs with a home of its own, and what it was asked for and told.
type trial struct {
	*Runs
	home, program string
	dirs          map[domain.PaneID]string
	dropped       []domain.PaneID
	told          map[domain.PaneID]string
	// sandboxes and gates are the sandbox and the gate that each pane was told to have.
	sandboxes, gates map[domain.PaneID]domain.PaneID
}

func newTrial(t *testing.T, program string) *trial {
	t.Helper()
	// fsb keeps a socket for each run under the home, and a socket's path is short.
	home, err := os.MkdirTemp("/tmp", "fs")
	if err != nil {
		home = t.TempDir()
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if home, err = filepath.EvalSymlinks(home); err != nil {
		t.Fatal(err)
	}
	tr := &trial{home: home, program: program, dirs: map[domain.PaneID]string{}, told: map[domain.PaneID]string{}, sandboxes: map[domain.PaneID]domain.PaneID{}, gates: map[domain.PaneID]domain.PaneID{}}
	tr.Runs = New(Options{
		Program: func() string { return tr.program },
		Self:    "/opt/floe/bin/floe", Shell: "/bin/zsh", Home: home,
		Gate: func(pane domain.PaneID) (string, bool, error) {
			return filepath.Join("/gates", strings.Repeat("G", int(pane))), true, nil
		},
		Drop: func(pane domain.PaneID) { tr.dropped = append(tr.dropped, pane) },
		Dir:  func(pane domain.PaneID) (string, bool) { return tr.dirs[pane], tr.dirs[pane] != "" },
		Told: func(pane, sandbox, gate domain.PaneID, run string) {
			tr.told[pane], tr.sandboxes[pane], tr.gates[pane] = run, sandbox, gate
		},
		GateEnv: "FLOE_GATE", BinEnv: "FLOE_BIN", Pass: []string{"FLOE_PANE"}, Unset: []string{"FLOE"},
	})
	return tr
}

func (tr *trial) folder(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(tr.home, name, "sub")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(dir)
}

func (tr *trial) env() []string {
	return []string{"HOME=" + tr.home, "PATH=/usr/bin:/bin", "FLOE=/run/floe/default.sock", "FSB_OPTIONS=--read /", "FLOE_PANE=1"}
}

// Never another way to run the program: it would be outside, and taken to be inside.
func TestWithoutAnFsbThatWillDoNothingStarts(t *testing.T) {
	t.Parallel()
	for program, says := range map[string]string{
		filepath.Join(t.TempDir(), "fsb"): "there is no such program",
		"bin/fsb":                         "absolute path",
		// A program that is no fsb, as one that is too old is not the one floe needs.
		"/bin/echo": "too old for floe",
	} {
		tr := newTrial(t, program)
		// It looks without holding up whoever asks, so the first answer can be none yet.
		var err error
		for end := time.Now().Add(10 * time.Second); err == nil && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			err = tr.Ready()
		}
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("with %s it is ready: %v", program, err)
		}
		start, err := tr.Start(1, tr.folder(t, "work"), domain.Program{Sandbox: true}, tr.env())
		if err == nil || len(start.Args) != 0 {
			t.Errorf("with %s it starts %q", program, start.Args)
		}
		if _, err := tr.Inside(1, tr.home, domain.Program{}); err == nil {
			t.Errorf("with %s a window can be opened from inside", program)
		}
	}
	if !strings.Contains(ErrMissing.Error(), "install") || !strings.Contains(tooOld("/x", "y").Error(), "install") {
		t.Error("it does not say what to install")
	}
}

// realFsb is the fsb to try with, which is never the user's own.
func realFsb(t *testing.T) string {
	t.Helper()
	fsb := os.Getenv("FLOE_TEST_FSB")
	if info, err := os.Stat(fsb); fsb == "" || err != nil || info.IsDir() {
		t.Skip("no fsb to try with: set FLOE_TEST_FSB to the path of one that is built")
	}
	return fsb
}

func TestAProgramStartsThroughFsbWithItsGateAlone(t *testing.T) {
	t.Parallel()
	tr := newTrial(t, realFsb(t))
	tr.opts.Fit = func(command []string) []string { return append(command, "--fitted") }
	work := tr.folder(t, "work")
	start, err := tr.Start(3, work, domain.Program{Sandbox: true, Args: []string{"claude", "--resume"}}, tr.env())
	if err != nil {
		t.Fatal(err)
	}
	run := tr.told[3]
	want := []string{tr.program, "--own-terminal", "--name", run, "--socket", "/gates/GGG", "--env", "FLOE_GATE", "--env", "FLOE_BIN", "--env", "FLOE_PANE", "--read", "/opt/floe/bin/floe", "--", "claude", "--resume", "--fitted"}
	if !slices.Equal(start.Args, want) || !strings.HasPrefix(run, "floe-") || start.Dir != work {
		t.Errorf("it starts %q in %s, want %q", start.Args, start.Dir, want)
	}
	for _, v := range start.Env {
		if strings.HasPrefix(v, "FLOE=") || strings.HasPrefix(v, "FSB_OPTIONS=") {
			t.Errorf("the environment has %s", v)
		}
	}
	if !slices.Contains(start.Env, "FLOE_GATE=/gates/GGG") || !slices.Contains(start.Env, "FLOE_BIN=/opt/floe/bin/floe") {
		t.Errorf("the environment is %q", start.Env)
	}
	// A shell is the user's own, as a login shell.
	shell, err := tr.Start(4, tr.folder(t, "other"), domain.Program{Sandbox: true}, tr.env())
	if err != nil || !slices.Equal(shell.Args[len(shell.Args)-3:], []string{"--", "/bin/zsh", "-l"}) || tr.told[4] == run {
		t.Errorf("a shell in another project starts as %q in the run %s: %v", shell.Args, tr.told[4], err)
	}

	if !tr.Over(3) || len(tr.dropped) != 1 || tr.dropped[0] != 3 {
		t.Errorf("with its only window gone the run's gate stays: dropped %v", tr.dropped)
	}
	if tr.Over(9) {
		t.Error("a pane that was in no run counts as one that was")
	}
}

func TestOnlyAFolderOfTheProjectIsOpenedFromInside(t *testing.T) {
	tr := newTrial(t, realFsb(t))
	work, other := tr.folder(t, "work"), tr.folder(t, "other")
	// The folders of one git repository are one project.
	if out, err := exec.Command("git", "init", "-q", work).CombinedOutput(); err != nil {
		t.Skipf("no git to make a project with: %s", out)
	}
	// The server asks fsb with its own environment, and fsb goes by the home in it.
	t.Setenv("HOME", tr.home)
	if _, err := tr.Start(3, work, domain.Program{Sandbox: true}, tr.env()); err != nil {
		t.Fatal(err)
	}
	// Pane 7 is a shell of the user's, in which a sandbox was started by hand.
	tr.dirs[7] = work
	for _, group := range []domain.PaneID{3, 7} {
		if prog, err := tr.Inside(group, filepath.Join(work, "sub"), domain.Program{Args: []string{"vim"}}); err != nil || !prog.Sandbox || prog.Join != group {
			t.Errorf("a folder of the project of %d: %+v, %v", group, prog, err)
		}
		for _, dir := range []string{other, tr.home, "/", filepath.Join(work, "none")} {
			if _, err := tr.Inside(group, dir, domain.Program{}); err != errOutside {
				t.Errorf("%s from the sandbox of %d: %v", dir, group, err)
			}
		}
	}
	// One that nobody knows the folder of opens nothing.
	if _, err := tr.Inside(8, work, domain.Program{}); err != errOutside {
		t.Errorf("from a window that is in no folder: %v", err)
	}
}

func TestFsbOptionsAreOfferedOnlyOnceTheUsersFileAllowsThem(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	g := Guests{Home: home, Gates: "/run/floe/gates", Pass: []string{"FLOE_GATE", "FLOE_PANE"}}
	lines := []string{"may --socket /run/floe/gates", "may --env FLOE_GATE", "may --env FLOE_PANE"}
	if missing, err := g.Missing(); err != nil || !slices.Equal(missing, lines) {
		t.Fatalf("missing %q, %v", missing, err)
	}
	if got := g.Options("/run/floe/gates/ABC"); got != "" {
		t.Errorf("before the file allows it, a window gets %q: fsb would not start there", got)
	}
	path := filepath.Join(home, ".fsb", "options")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	own := "# mine\n--read ~/notes\nmay   --env   FLOE_GATE"
	if err := os.WriteFile(path, []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := g.Options("/run/floe/gates/ABC"); got != "" {
		t.Errorf("with one line of three, a window gets %q", got)
	}
	added, err := g.Allow()
	if err != nil || !slices.Equal(added, []string{lines[0], lines[2]}) {
		t.Fatalf("added %q, %v", added, err)
	}
	if again, err := g.Allow(); err != nil || len(again) != 0 {
		t.Errorf("a second time it added %q, %v", again, err)
	}
	if got, want := g.Options("/run/floe/gates/ABC"), "--socket /run/floe/gates/ABC\n--env FLOE_GATE\n--env FLOE_PANE"; got != want {
		t.Errorf("a window gets %q, want %q", got, want)
	}
	for _, gate := range []string{"/run/floe/default.sock", "/run/floe/gates/a/b", "/run/floe/gates/a\n--read /", "/elsewhere/ABC"} {
		if got := g.Options(gate); got != "" {
			t.Errorf("for %q a window gets %q", gate, got)
		}
	}
	if err := g.Forget(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); string(after) != "# mine\n--read ~/notes\n" {
		t.Errorf("after floe took its lines out the file is %q", after)
	}
}
