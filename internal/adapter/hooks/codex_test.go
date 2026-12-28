package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const floeCodexHandler = `{"type": "command", "command": "\"${FLOE_BIN:-floe}\" agent report --hook --kind codex 2>/dev/null || true", "timeout": 5}`

func addCodex(t *testing.T, in string) string {
	t.Helper()
	got, err := AddCodex([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

// handlers returns the commands for an event, a group each.
func handlers(t *testing.T, data, event string) [][]string {
	t.Helper()
	_, hooks, err := parseSettings([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	groups, ok := hooks.get(event)
	if !ok {
		return nil
	}
	var out [][]string
	for _, g := range groups.items {
		var commands []string
		for _, h := range mustGet(g, "hooks").items {
			command, _ := mustGet(h, "command").str()
			commands = append(commands, command)
		}
		out = append(out, commands)
	}
	return out
}

func sameHandlers(a, b [][]string) bool { return slices.EqualFunc(a, b, slices.Equal[[]string]) }

// Codex asks the user to trust hooks again if this changes.
func TestTheHooksThatCodexTrustsStayTheSame(t *testing.T) {
	want := parse(t, `{"hooks": [`+floeCodexHandler+`]}`)
	if got := commandGroup(CodexCommand).encode(); string(got) != string(want.encode()) {
		t.Errorf("got\n%s\nwant\n%s", got, want.encode())
	}
}

func parse(t *testing.T, data string) *node {
	t.Helper()
	n, err := parseJSON([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCodexGetsAHookForEachEventThatSaysSomething(t *testing.T) {
	t.Parallel()
	for _, event := range codexEvents {
		// The one after a request to the model says something only of a failure.
		if len(CodexObservations(CodexInput{Event: event, SessionID: "c1", Status: "failed"})) == 0 {
			t.Errorf("%s says nothing", event)
		}
	}
	for _, empty := range []string{"", " \n", "{}", `{"hooks": {}}`} {
		got := addCodex(t, empty)
		_, hooks, _ := parseSettings([]byte(got))
		var events []string
		for _, m := range hooks.members {
			events = append(events, m.key)
			if h := handlers(t, got, m.key); !sameHandlers(h, [][]string{{CodexCommand}}) {
				t.Errorf("from %q, %s has %q", empty, m.key, h)
			}
		}
		if !slices.Equal(events, codexEvents) {
			t.Errorf("from %q: got %q, want %q", empty, events, codexEvents)
		}
	}
}

func TestAddCodexKeepsTheUsersHooks(t *testing.T) {
	t.Parallel()
	got := addCodex(t, userHooks)
	if h := handlers(t, got, "Stop"); !sameHandlers(h, [][]string{{"say done && echo '<ok>'"}, {CodexCommand}}) {
		t.Errorf("Stop has %q", h)
	}
	if again := addCodex(t, got); again != got {
		t.Errorf("a second install gave\n%s", again)
	}
	back, n, err := removeHooks([]byte(got), nil)
	if err != nil || n != len(codexEvents) || string(back) != userHooks {
		t.Errorf("uninstall took out %d, %v, and left\n%s", n, err, back)
	}
}

// Codex trusts a hook by its place, so the user's must not move.
func TestAddCodexUpdatesAnOlderHookInItsPlace(t *testing.T) {
	t.Parallel()
	const old = `{"type": "command", "command": "[ -z \"$FLOE_PANE\" ] || floe agent report --hook --kind codex"}`
	in := `{"hooks": {
		"Stop": [{"hooks": [` + old + `, {"type": "command", "command": "mine"}]}, {"hooks": [{"type": "command", "command": "last"}, ` + old + `]}],
		"PreCompact": [{"hooks": [` + old + `]}]
	}}`
	st, err := CodexStatus([]byte(in))
	if err != nil || st.Current() || st.None() || st.Stale != 3 {
		t.Fatalf("status = %+v, %v; want three stale hooks", st, err)
	}
	got := addCodex(t, in)
	if h := handlers(t, got, "Stop"); !sameHandlers(h, [][]string{{CodexCommand, "mine"}, {"last"}}) {
		t.Errorf("Stop has %q", h)
	}
	if h := handlers(t, got, "PreCompact"); h != nil {
		t.Errorf("an event that floe does not listen to has %q", h)
	}
	if st, err := CodexStatus([]byte(got)); err != nil || !st.Current() {
		t.Errorf("status = %+v, %v", st, err)
	}
}

func TestABrokenCodexFileIsLeftAlone(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`{"hooks": `, `[1]`, `{"hooks": []}`, `{"hooks": {"Stop": {}}}`, `{} {}`, "hooks = 1"} {
		path := filepath.Join(t.TempDir(), "hooks.json")
		if err := os.WriteFile(path, []byte(in), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallCodex(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%q: got %v, want an error that names the file", in, err)
		}
		if got, _ := os.ReadFile(path); string(got) != in {
			t.Errorf("%q became %q", in, got)
		}
		if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
			t.Errorf("%q: left behind %v", in, files)
		}
	}
}

func TestInstallCodexKeepsALinkALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	real, link := filepath.Join(dir, "dotfiles.json"), filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(real, []byte(userHooks), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, op := range []func(string) (Change, error){InstallCodex, Uninstall} {
		ch, err := op(link)
		if err != nil || !ch.Changed {
			t.Fatalf("got %+v, %v", ch, err)
		}
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the link should stay a link: %v", err)
		}
	}
	if got, _ := os.ReadFile(real); string(got) != userHooks {
		t.Errorf("after uninstall:\n%s", got)
	}
}

func TestCodexHooksPath(t *testing.T) {
	t.Parallel()
	got, err := CodexHooksPath(func(k string) string { return map[string]string{"CODEX_HOME": "/x/codex"}[k] })
	if err != nil || got != "/x/codex/hooks.json" {
		t.Errorf("got %q, %v", got, err)
	}
	got, err = CodexHooksPath(func(string) string { return "" })
	if err != nil || !strings.HasSuffix(got, filepath.Join(".codex", "hooks.json")) {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestCodexShared(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"/home/me/.codex/packages/app-server-daemon/current/bin/codex", "app-server", "--listen", "unix://"}, true},
		{[]string{"codex"}, false},
		{[]string{"codex", "--no-daemon"}, false},
		{[]string{"codex", "exec", "fix the app-server"}, false},
		{nil, false},
	} {
		if got := CodexShared(tc.args); got != tc.want {
			t.Errorf("%q: got %v", tc.args, got)
		}
	}
}
