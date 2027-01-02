package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Settings as the documentation of Kimi Code 2.11.0 shows them, and what else
// TOML allows that could be taken for a hook.
const kimiSettings = `# mine
default_model = "k3" # the good one
notes = """
[[hooks]]
command = "$FLOE_BIN agent report --hook"
\"""" # a quote before the end
raw = '''
[[hooks]]'''''
allow = [
  "a]", # [[hooks]]
  { path = "x}", 'odd "key"' = 1 },
]

[providers."moonshot.ai"]
api_key = 'C:\keys\'
since = 1979-05-27 07:32:00

[[hooks]]
event = "PreToolUse"
matcher = "Bash"
command = "node ~/.kimi-code/hooks/check-bash.mjs"
timeout = 5

[[permission.rules]]
decision = "allow"
`

func TestInstallingInKimiLeavesTheRestOfItsSettings(t *testing.T) {
	t.Parallel()
	for name, mine := range map[string]string{
		"nothing":            "",
		"settings":           kimiSettings,
		"no line at the end": strings.TrimSuffix(kimiSettings, "\n"),
		"one line":           `a = "b"`,
		"space at the end":   kimiSettings + "\n\n# the end\n\n",
		"empty containers":   "hook = []\nx = {}\n[a]\n\n[b.c]\n[[d]]\n\n[[hooks]]\n",
		"Windows' lines":     strings.ReplaceAll(kimiSettings, "\n", "\r\n"),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := AddKimi(Home{}, []byte(mine))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(got), mine) {
				t.Fatalf("got:\n%s", got)
			}
			if strings.Contains(mine, "\r\n") && strings.Count(string(got), "\n") != strings.Count(string(got), "\r\n") {
				t.Errorf("the lines end in two ways:\n%q", got)
			}
			st, err := KimiStatus(Home{}, got)
			if err != nil || !st.Current() || !slices.Equal(st.Installed, kimiEvents) {
				t.Errorf("status %+v, %v", st, err)
			}
			if again, err := AddKimi(Home{}, got); err != nil || string(again) != string(got) {
				t.Errorf("a second install made of it, %v:\n%s", err, again)
			}
			back, n, err := RemoveKimi(got)
			if err != nil || n != len(kimiEvents) || string(back) != mine {
				t.Errorf("uninstalling took out %d, %v, and left:\n%q", n, err, back)
			}
			if back, n, err := RemoveKimi([]byte(mine)); err != nil || n != 0 || string(back) != mine {
				t.Errorf("uninstalling nothing took out %d, %v, and left:\n%q", n, err, back)
			}
		})
	}
}

func TestWhatFollowsFloesHooksInKimiStays(t *testing.T) {
	t.Parallel()
	installed, err := AddKimi(Home{}, []byte("a = 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	const later = "\n# about the theme\n[theme]\nname = \"dark\"\n"
	got, _, err := RemoveKimi(append(installed, later...))
	if want := "a = 1\n" + later; err != nil || string(got) != want {
		t.Errorf("got %v:\n%s\nwant:\n%s", err, got, want)
	}
}

// Kimi Code keeps what a string says when it writes its settings, but not
// always how it is written, nor comments.
func TestOlderHooksInKimiAreReplaced(t *testing.T) {
	t.Parallel()
	const old = `a = 1

[[hooks]]
command = "[ -z \"$FLOE_PANE\" ] || floe agent report --hook --kind kimi"
event = "Stop"

[[hooks]]
event = "Stop"
command = "say 'done'"
`
	st, err := KimiStatus(Home{}, []byte(old))
	if err != nil || st.Stale != 1 || st.Current() || st.None() {
		t.Fatalf("status %+v, %v", st, err)
	}
	got, err := AddKimi(Home{}, []byte(old))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(got), "agent report --hook"); n != len(kimiEvents) {
		t.Errorf("%d hooks in\n%s", n, got)
	}
	back, _, _ := RemoveKimi(got)
	if want := "a = 1\n\n[[hooks]]\nevent = \"Stop\"\ncommand = \"say 'done'\"\n"; string(back) != want {
		t.Errorf("left:\n%s", back)
	}

	current, _ := AddKimi(Home{}, nil)
	written := strings.ReplaceAll(string(current), "command = '"+KimiCommand+"'",
		`"command" = "`+strings.ReplaceAll(KimiCommand, `"`, `\u0022`)+`"`)
	if st, err := KimiStatus(Home{}, []byte(written)); err != nil || !st.Current() {
		t.Errorf("written another way: %+v, %v", st, err)
	}
	limited := strings.Replace(string(current), "event = \"Stop\"\n", "event = \"Stop\"\nmatcher = \"x\"\n", 1)
	if st, _ := KimiStatus(Home{}, []byte(limited)); st.Current() {
		t.Error("a hook that runs only at times counts as installed")
	}
}

func TestSettingsOfKimiThatFloeCannotAddTo(t *testing.T) {
	t.Parallel()
	for text, why := range map[string]string{
		"hooks = []\n":           "[[hooks]]",
		"hooks.x = 1\n":          "[[hooks]]",
		"[hooks]\nx = 1\n":       "[[hooks]]",
		"[hooks.env]\nA = 1\n":   "not written as [[hooks]]",
		"[[hooks.env]]\nA = 1\n": "not written as [[hooks]]",
		"[[hooks]]\n[hooks]\n":   "not written as [[hooks]]",
		"[[hooks]]\nevent = 'Stop'\n\n[hooks.env]\nA = 1\n": "line 4 of the settings has [hooks.env], a table within a hook",
		"a = \n":                        "line 1: a value is missing",
		"a = 1\n\nb = \"x\n":            "line 3: a string does not end",
		"a = \"\"\"x\n":                 "a string does not end",
		"a = \"\"\"\\":                  "a string does not end",
		"a = '''":                       "a string does not end",
		"a = [1, 2\n":                   "a list does not end",
		"a = { b = 1\n":                 "an inline table does not end",
		"[a\nb = 1\n":                   "a table's name does not end",
		"a\n":                           `a key has no "="`,
		"= 1\n":                         "a key is missing",
		`a = "\q"`:                      "unknown escape",
		`a = "\ud800"`:                  "no character",
		"a = \"x\" y\n":                 `unexpected 'y'`,
		"<<<<<<< HEAD\n[[hooks]]\n":     "a key is missing",
		"\"hooks\" = [{event = 'x'}]\n": "[[hooks]]",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := InstallKimi(Home{}, path)
		if why == "" {
			continue // Kimi Code will say
		}
		if err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), path) {
			t.Errorf("%q: %v", text, err)
		}
		if after, _ := os.ReadFile(path); string(after) != text {
			t.Errorf("%q became %q", text, after)
		}
	}
}

func FuzzKimiSettings(f *testing.F) {
	f.Add(kimiSettings)
	f.Add("\ufeffa = \"\\\n  b\"\n")
	f.Fuzz(func(t *testing.T, mine string) {
		if strings.Contains(mine, "agent report --hook") && !strings.Contains(kimiSettings, mine) {
			t.Skip()
		}
		got, err := AddKimi(Home{}, []byte(mine))
		if err != nil {
			return
		}
		if !strings.HasPrefix(string(got), mine) {
			t.Fatalf("%q became %q", mine, got)
		}
		if back, _, err := RemoveKimi(got); err != nil || string(back) != mine {
			t.Fatalf("%q came back as %q, %v", mine, back, err)
		}
	})
}

func TestInstallingInKimiGoesByItsVersion(t *testing.T) {
	put := func(script string) string {
		dir := t.TempDir()
		writeScript(t, filepath.Join(dir, "kimi"), script)
		t.Setenv("PATH", dir)
		// The first run of a script can take longer than floe waits.
		programVersion("kimi", kimiVersionLine, time.Minute)
		return filepath.Join(t.TempDir(), "config.toml")
	}
	path := put("echo 2.11.0")
	if ch, err := kimiHarness.Install(path); err != nil || !ch.Changed || ch.Note != "" {
		t.Errorf("2.11.0: %+v, %v", ch, err)
	}
	path = put("echo 2.10.1")
	if ch, err := kimiHarness.Install(path); err == nil || !strings.Contains(err.Error(), "need Kimi Code 2.11.0 or later, and this is 2.10.1") || ch.Changed {
		t.Errorf("2.10.1: %+v, %v", ch, err)
	}
	// What the older kimi-cli, another program, prints.
	path = put("echo kimi, version 1.9.0")
	if ch, err := kimiHarness.Install(path); err != nil || !ch.Changed || !strings.Contains(ch.Note, "2.11.0 or later") {
		t.Errorf("unknown: %+v, %v", ch, err)
	}
}

func TestKimiConfigPath(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for dir, want := range map[string]string{"": "/home/me/.kimi-code/config.toml", "/elsewhere": "/elsewhere/config.toml"} {
		got, err := KimiConfigPath(func(name string) string { return map[string]string{"KIMI_CODE_HOME": dir}[name] })
		if err != nil || got != want {
			t.Errorf("%q: %s, %v", dir, got, err)
		}
	}
}
