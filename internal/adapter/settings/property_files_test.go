package settings

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/thomassbooth/floe/internal/input"
)

// "If a line is wrong, floe says which in the status bar and keeps the keys it had, or the
// defaults when floe starts, until it is fixed", says docs/configuration.md, and the same of
// settings and themes. So each file counts as it last was without a mistake, whatever
// happens to the others.
func TestEachFileCountsAsItLastWasRight(t *testing.T) {
	t.Parallel()
	for seed := range uint64(60) {
		dir := t.TempDir()
		prefs, err := Open(filepath.Join(dir, "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		f := &Files{
			defaults: testDefaults, keymap: input.DefaultKeymap(), themes: themeFiles{}, prefs: prefs,
			keybindsPath: filepath.Join(dir, "keybinds.conf"), configPath: filepath.Join(dir, "floe.conf"), themesPath: filepath.Join(dir, ThemesDir),
		}
		if err := os.Mkdir(f.themesPath, 0o755); err != nil {
			t.Fatal(err)
		}
		r := rand.New(rand.NewPCG(seed, 1))
		// What each file holds now, or "" without it, whether that has a mistake, and what
		// it said when floe last read it without one.
		files := []struct {
			name, right, wrong string
			holds, says        string
			broken             bool
		}{
			{name: "keybinds.conf", right: "prefix ctrl+%c\n", wrong: "prefix ctrl+%c\nbind x nothing\n"},
			{name: "floe.conf", right: "fps %d\n", wrong: "fps %d\nfps fast\n"},
			{name: "settings.json", right: `{"theme":"t%d"}`, wrong: `{"theme":"t%d"`},
			{name: "themes/midnight.conf", right: "label Night %d\n", wrong: "label Night %d\naccent blue\n"},
		}
		var steps []string
		for range 12 {
			at, n := &files[r.IntN(len(files))], r.IntN(20)
			var say any = n + 1
			if at.name == "keybinds.conf" {
				say = 'c' + rune(n)
			}
			switch r.IntN(5) {
			case 0:
				_ = os.Remove(filepath.Join(dir, at.name))
				at.holds, at.broken = "", false
			case 1, 2:
				write(t, dir, at.name, fmt.Sprintf(at.wrong, say))
				at.broken = true
			default:
				write(t, dir, at.name, fmt.Sprintf(at.right, say))
				at.holds, at.broken = fmt.Sprintf(at.right, say), false
			}
			steps = append(steps, fmt.Sprintf("%s: %d, broken %v", at.name, n, at.broken))
			if r.IntN(4) == 0 {
				continue // two files saved at once
			}

			c := f.Load()
			got := []string{"prefix " + c.Keymap.Prefix.String() + "\n", fmt.Sprintf("fps %d\n", c.FPS), fmt.Sprintf(`{"theme":%q}`, c.Theme), ""}
			if len(c.Themes) > 0 {
				got[3] = "label " + c.Themes[0].Label + "\n"
			}
			problems := false
			for i, none := range []string{"prefix ctrl+b\n", "fps 60\n", `{"theme":""}`, ""} {
				if !files[i].broken {
					files[i].says = files[i].holds
				}
				want := files[i].says
				if want == "" {
					want = none
				}
				if got[i] != want {
					t.Fatalf("seed %d: after %q, %s counts as %q, want %q", seed, steps, files[i].name, got[i], want)
				}
				problems = problems || files[i].broken
			}
			if problems != (c.Notice != "") {
				t.Fatalf("seed %d: after %q the notice is %q", seed, steps, c.Notice)
			}
		}
	}
}
