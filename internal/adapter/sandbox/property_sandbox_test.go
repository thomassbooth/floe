package sandbox

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// oneLine is what fsb does to a value that it shows in a line of --dry-run, as its
// core/policy.rs has it: control characters, the backslash and the two separators of
// lines as Rust escapes them, and all else as it is.
func oneLine(text string) string {
	var b strings.Builder
	for _, c := range text {
		switch {
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\\':
			b.WriteString(`\\`)
		case unicode.IsControl(c) || c == '\u2028' || c == '\u2029':
			fmt.Fprintf(&b, `\u{%x}`, c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Every folder comes back as it is named, whatever is in its name: floe compares what fsb says
// with what it is asked, and starts a run where fsb says its root is.
func TestAnyFolderThatFsbShowsIsReadBack(t *testing.T) {
	t.Parallel()
	alphabet := []rune{'a', '/', ' ', '\\', 'n', 'u', '{', '}', '0', '\n', '\t', '\r', '\x1b', '\x00', '\u2028', 'é', '🙂'}
	tried, failed := 0, 0
	var try func(prefix []rune, left int)
	try = func(prefix []rune, left int) {
		name := "/" + string(prefix)
		tried++
		got := parseDryRun("start    /bin/sh\nhome      " + oneLine(name+"/h") + "\nroot      " + oneLine(name) + "\n")
		if got != (project{home: name + "/h", root: name}) {
			if failed++; failed <= 5 {
				t.Errorf("%q is read back as %+v", name, got)
			}
		}
		if left == 0 {
			return
		}
		for _, c := range alphabet {
			try(append(slices.Clone(prefix), c), left-1)
		}
	}
	try(nil, 4)
	if failed > 0 || tried < 80000 {
		t.Errorf("%d of %d folders are not read back", failed, tried)
	}
}

// The file is the user's: floe adds its lines once, changes no other, and takes out only its own.
func TestFsbsOptionsKeepWhatTheUserWrote(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lines := []string{
		"", "# a comment", "--read ~/notes", "may --env EDITOR", "may --socket /run/other", "  may   --env   FLOE_GATE ", "may --env FLOE_PANE",
		"may --socket /run/floe/gates", "may --socket /run/floe/gates/x", marker, "--env FLOE_GATE", "é 🙂",
	}
	failed := 0
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 7))
		var own []string
		for range r.IntN(6) {
			own = append(own, lines[r.IntN(len(lines))])
		}
		text := strings.Join(own, "\n")
		if len(own) > 0 && r.IntN(3) > 0 {
			text += "\n"
		}
		g := Guests{Home: filepath.Join(dir, fmt.Sprint(seed)), Gates: "/run/floe/gates", Pass: []string{"FLOE_GATE", "FLOE_PANE"}}
		path := filepath.Join(g.Home, ".fsb", "options")
		fail := func(format string, args ...any) {
			if failed++; failed <= 5 {
				t.Errorf("seed %d, after %q: %s", seed, text, fmt.Sprintf(format, args...))
			}
		}
		if r.IntN(8) > 0 {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			text = ""
		}
		before, _ := g.Missing()
		added, err := g.Allow()
		if err != nil || !slices.Equal(added, before) {
			fail("it added %q of the missing %q: %v", added, before, err)
		}
		if missing, _ := g.Missing(); len(missing) != 0 || g.Options("/run/floe/gates/A") == "" {
			fail("%q is still missing", missing)
		}
		allowed, _ := os.ReadFile(path)
		if again, _ := g.Allow(); len(again) != 0 {
			fail("a second time it added %q", again)
		}
		if twice, _ := os.ReadFile(path); string(twice) != string(allowed) {
			fail("a second time the file changed to %q", twice)
		}
		if !strings.HasPrefix(string(allowed), text) {
			fail("the file is now %q", allowed)
		}
		if err := g.Forget(); err != nil {
			fail("%v", err)
		}
		// What is left is what the user wrote, without the lines that are as floe's own.
		ours := append(g.lines(), marker)
		var want []string
		for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
			if !slices.Contains(ours, strings.Join(strings.Fields(line), " ")) {
				want = append(want, line)
			}
		}
		left, _ := os.ReadFile(path)
		if got := strings.TrimSuffix(string(left), "\n"); got != strings.Join(want, "\n") {
			fail("floe took its lines out and left %q, want %q", left, strings.Join(want, "\n"))
		}
		if g.Options("/run/floe/gates/A") != "" {
			fail("a window still gets the options")
		}
	}
}

// A folder is in a root only if every name of its path from there is below the root, however
// the two are written: nothing that is named past the root by dots or beside it by its start
// counts as inside.
func TestAFolderIsInsideARootOnlyBelowIt(t *testing.T) {
	t.Parallel()
	parts := []string{"a", "ab", "..", ".", "", "a b"}
	var paths []string
	for _, x := range parts {
		for _, y := range parts {
			for _, z := range parts {
				paths = append(paths, "/"+x+"/"+y+"/"+z, "/"+x+"/"+y, "/"+x)
			}
		}
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	failed := 0
	for _, root := range paths {
		for _, dir := range paths {
			rel, err := filepath.Rel(root, dir)
			want := err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
			if got := inFolder(root, dir); got != want {
				if failed++; failed <= 5 {
					t.Errorf("%q in %q: %v, and the way from one to the other is %q", dir, root, got, rel)
				}
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d pairs", failed, len(paths)*len(paths))
	}
}
