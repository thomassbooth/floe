package hooks

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func parseClaudeVersion(out string) Version { return parseVersion(out, claudeVersionLine) }

func TestParseClaudeVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		out, want string
	}{
		{"2.1.355 (Claude Code)\n", "2.1.355"},
		{"2.1.355 (Claude Code)\r\n", "2.1.355"},
		{"2.1.335-beta.1 (Claude Code)", "2.1.335-beta.1"},
		{"2.1.355+build.7 (Claude Code)", "2.1.355+build.7"},
		{"3 (Claude Code)", "3"},
		{"2.1.355.4 (Claude Code)", "2.1.355.4"},
		{"Now using node v24.1.0\n2.1.355 (Claude Code)\n", "2.1.355"},
		{"", ""},
		{"2.1.355", ""},
		{"2.1.355 (Something Else)", ""},
		{"v24.1.0", ""},
		{"(Claude Code)", ""},
		{"2..355 (Claude Code)", ""},
		{"2.1. (Claude Code)", ""},
		{"2.x.1 (Claude Code)", ""},
		{"-2.1.355 (Claude Code)", ""},
		{"2.1.99999999999999999999999 (Claude Code)", ""},
		{"error: 2.1.355 (Claude Code)", ""},
	} {
		v := parseClaudeVersion(tc.out)
		if v.String() != tc.want || v.Known() != (tc.want != "") {
			t.Errorf("%q: got %q, known %v; want %q", tc.out, v, v.Known(), tc.want)
		}
	}
}

func TestVersionAtLeast(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"2.1.335", true},
		{"2.1.336", true},
		{"2.1.1000", true},
		{"2.10.0", true},
		{"10.0.0", true},
		{"3", true},
		{"2.2", true},
		{"2.1.335.1", true},
		{"2.1.335+build.7", true},
		{"2.1.336-beta.1", true},
		{"2.1.335-beta.1", false},
		{"2.1.334", false},
		{"2.1.99", false},
		{"2.1", false},
		{"2", false},
		{"1.9.999", false},
	} {
		if got := parseClaudeVersion(tc.version + " (Claude Code)").atLeast(release(2, 1, 335)); got != tc.want {
			t.Errorf("%s at least 2.1.335: got %v", tc.version, got)
		}
	}
	if !parseClaudeVersion("2.1 (Claude Code)").atLeast(release(2, 1, 0)) {
		t.Error("2.1 should count as 2.1.0")
	}
}

// putClaude makes a shell script the only claude on PATH.
func putClaude(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	writeScript(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir)
}

func TestInstalledClaudeVersion(t *testing.T) {
	// A busy machine can take seconds to run a script for the first time.
	const patient = time.Minute
	putClaude(t, `[ "$*" = --version ] && echo "2.1.355 (Claude Code)"`)
	if v := claudeVersion(patient); v.String() != "2.1.355" {
		t.Errorf("got %q", v)
	}
	for name, script := range map[string]string{
		"it fails":          `echo "2.1.355 (Claude Code)"; exit 1`,
		"it prints no end":  `while :; do echo "2.1.355 (Claude Code)"; done`,
		"it prints nothing": `:`,
	} {
		putClaude(t, script)
		if v := claudeVersion(patient); v.Known() {
			t.Errorf("when %s, got %q", name, v)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if v := InstalledClaudeVersion(); v.Known() {
		t.Errorf("without a claude, got %q", v)
	}
}

func TestAClaudeThatHangsIsGivenUpOn(t *testing.T) {
	// The second leaves a child behind that holds the output open.
	for _, script := range []string{"exec /bin/sleep 20", "/bin/sleep 20"} {
		putClaude(t, `echo "2.1.355 (Claude Code)"; `+script)
		began := time.Now()
		if v := claudeVersion(200 * time.Millisecond); v.Known() {
			t.Errorf("%s: got %q", script, v)
		}
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%s: gave up only after %v", script, took)
		}
	}
}

func without(names ...string) []string {
	return slices.DeleteFunc(eventNames(), func(e string) bool { return slices.Contains(names, e) })
}

func onlyFloes(events []string) string {
	return "{\n  \"hooks\": {\n" + listEvents("    ", events) + "  }\n}\n"
}

func TestAddClaudeOnlyAddsEventsTheVersionKnows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		version string
		leftOut []string
	}{
		{"2.1.335", nil},
		{"2.1.334", []string{"Interrupt"}},
		{"2.1.99", []string{"Interrupt"}},
		{"2.1.335-beta.1", []string{"Interrupt"}},
		{"2.1.75", []string{"Interrupt", "Elicitation", "ElicitationResult"}},
		{"2.1.32", []string{"Interrupt", "TeammateIdle", "Elicitation", "ElicitationResult"}},
		{"2.0.45", []string{"Interrupt", "TeammateIdle", "Elicitation", "ElicitationResult"}},
		{"2.0.44", []string{"PermissionRequest", "Interrupt", "TeammateIdle", "Elicitation", "ElicitationResult"}},
		{"2.0.42", []string{"PermissionRequest", "Interrupt", "SubagentStart", "TeammateIdle", "Elicitation", "ElicitationResult"}},
		{"", []string{"PermissionRequest", "Interrupt", "SubagentStart", "TeammateIdle", "Elicitation", "ElicitationResult"}},
	} {
		v := parseClaudeVersion(tc.version + " (Claude Code)")
		got, err := AddClaude(Home{}, nil, v)
		if err != nil {
			t.Fatal(err)
		}
		if want := onlyFloes(without(tc.leftOut...)); string(got) != want {
			t.Errorf("%q: got:\n%s\nwant:\n%s", tc.version, got, want)
		}
		st, err := ClaudeStatus(Home{}, got, v)
		if err != nil || !st.Current() || !slices.Equal(st.LeftOut, tc.leftOut) {
			t.Errorf("%q: status = %+v, %v", tc.version, st, err)
		}
		if again, err := AddClaude(Home{}, got, v); err != nil || string(again) != string(got) {
			t.Errorf("%q: a second install changed the file: %v\n%s", tc.version, err, again)
		}
		if back, n, err := removeHooks(got, nil); err != nil || string(back) != "{}\n" || n != len(claudeEvents)-len(tc.leftOut) {
			t.Errorf("%q: uninstall removed %d, %v, leaving %s", tc.version, n, err, back)
		}
	}
}

func TestUpgradingClaudeCodeMakesTheHooksOutOfDate(t *testing.T) {
	t.Parallel()
	old, _ := AddClaude(Home{}, nil, parseClaudeVersion("2.1.300 (Claude Code)"))
	st, _ := ClaudeStatus(Home{}, old, newest)
	if st.Current() || st.None() || !slices.Equal(st.Missing, []string{"Interrupt"}) {
		t.Fatalf("status = %+v", st)
	}
	if got, err := AddClaude(Home{}, old, newest); err != nil || string(got) != onlyFloes(eventNames()) {
		t.Fatalf("got %v:\n%s", err, got)
	}
}

func TestDowngradingClaudeCodeTakesOutWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()
	// The user's own hook is theirs to take out.
	mine := `{"hooks": {"Interrupt": [{"hooks": [{"type": "command", "command": "mine"}]}]}}`
	installed, _ := AddClaude(Home{}, []byte(mine), newest)
	older := parseClaudeVersion("2.0.44 (Claude Code)")
	st, _ := ClaudeStatus(Home{}, installed, older)
	if st.Current() || !slices.Equal(st.Unsupported, []string{"PermissionRequest", "Interrupt", "TeammateIdle", "Elicitation", "ElicitationResult"}) {
		t.Fatalf("status = %+v", st)
	}
	got, err := AddClaude(Home{}, installed, older)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "PermissionRequest") || strings.Count(string(got), "Interrupt") != 1 || !strings.Contains(string(got), `"mine"`) {
		t.Fatalf("got:\n%s", got)
	}
	if st, _ := ClaudeStatus(Home{}, got, older); !st.Current() {
		t.Fatalf("status after install = %+v", st)
	}
}

func TestAnUnknownVersionKeepsTheNewerHooksThereAre(t *testing.T) {
	t.Parallel()
	var unknown Version
	some, _ := AddClaude(Home{}, nil, parseClaudeVersion("2.1.300 (Claude Code)"))
	st, _ := ClaudeStatus(Home{}, some, unknown)
	if !st.Current() || !slices.Equal(st.LeftOut, []string{"Interrupt"}) {
		t.Fatalf("status = %+v", st)
	}
	if got, err := AddClaude(Home{}, some, unknown); err != nil || string(got) != string(some) {
		t.Fatalf("an install changed the file: %v\n%s", err, got)
	}

	// They are kept, and brought up to date, when the install has to write.
	stale := strings.ReplaceAll(string(some), "--kind claude ", "")
	if st, _ := ClaudeStatus(Home{}, []byte(stale), unknown); st.Current() {
		t.Fatalf("status of stale hooks = %+v", st)
	}
	if got, err := AddClaude(Home{}, []byte(stale), unknown); err != nil || string(got) != string(some) {
		t.Fatalf("got %v:\n%s\nwant:\n%s", err, got, some)
	}
}
