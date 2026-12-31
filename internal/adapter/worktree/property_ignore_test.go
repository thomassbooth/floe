package worktree

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ignoreFiles are made in each folder that has rules, and what a rule can tell apart.
var ignoreFiles = []string{
	"a", "b", "ab", "a b", "#a", "!a", "a.log", "[a]", "*",
	"d/a", "d/b", "d/a.log", "d/d/a", "d/d/b", "e/a", "e/d/a", "e/d/b", "a.d/a", "a.d/b",
}

// ignoreCase is one folder with a file of rules, and maybe one more below it.
type ignoreCase struct {
	folder       string
	rules, below string
}

// gitTells returns which of the new files of dir git itself does not ignore by the
// .gitignore files on disk alone, which are those of the commit here.
func gitTells(t *testing.T, dir string) []string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "-c", "core.ignorecase=false", "ls-files", "--others", "--exclude-per-directory=.gitignore", "-z")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	paths := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	slices.Sort(paths)
	return paths
}

// ignoreDiffers says for each case in which files List and git disagree.
func ignoreDiffers(t *testing.T, root string, cases []ignoreCase) (differ []string) {
	t.Helper()
	dir := repo(t)
	write(t, dir, ".gitignore", root)
	for _, c := range cases {
		write(t, dir, c.folder+"/.gitignore", c.rules)
		if c.below != "" {
			write(t, dir, c.folder+"/d/.gitignore", c.below)
		}
	}
	run(t, dir, "add", "-A", "-f")
	base := commit(t, dir, "rules")
	for _, c := range cases {
		for _, f := range ignoreFiles {
			write(t, dir, c.folder+"/"+f, "new\n")
		}
	}
	want, got := gitTells(t, dir), changes(t, dir, base)
	for _, c := range cases {
		in := func(p string) bool { return strings.HasPrefix(p, c.folder+"/") }
		var less, more []string
		for _, p := range want {
			if in(p) && !slices.Contains(got, p) {
				less = append(less, strings.TrimPrefix(p, c.folder+"/"))
			}
		}
		for _, p := range got {
			if in(p) && !slices.Contains(want, p) {
				more = append(more, strings.TrimPrefix(p, c.folder+"/"))
			}
		}
		if len(less)+len(more) > 0 {
			differ = append(differ, fmt.Sprintf("%q with %q, and below d %q: hidden though new %q, counted though ignored %q", c.folder, c.rules, c.below, less, more))
		}
	}
	return differ
}

var ignoreTokens = []string{"a", "b", "d", "e", "*", "**", "?", "/", "/", "[ab]", "[!a]", ".log", `\`, " ", "#", "!", "\t", "."}

// partOfName is a "**/" that is not a folder by itself, as in "b**/*". What git makes of
// one goes by whether the name of the folder before it has to be escaped.
var partOfName = regexp.MustCompile(`[^/*!]\*\*+/|^!?\*\*\*+/|/\*\*\*+/`)

func randomRules(r *rand.Rand) string {
	var out strings.Builder
	for range r.IntN(3) + 1 {
		var rule strings.Builder
		if r.IntN(3) == 0 {
			rule.WriteString("!")
		}
		for range r.IntN(4) + 1 {
			rule.WriteString(ignoreTokens[r.IntN(len(ignoreTokens))])
		}
		if strings.TrimRight(rule.String(), " ") == "!" || partOfName.MatchString(rule.String()) {
			continue
		}
		out.WriteString(rule.String() + []string{"\n", "\n", "\n", "\r\n"}[r.IntN(4)])
	}
	return out.String()
}

// Folders whose names a rule would take for something else.
var ignoreFolders = []string{"p%d", "p %d", "p[%d]", "p*%d", "#%d", "!%d", "p%d ", `p\%d`, "é%d", "p?%d"}

// What the rules of a commit ignore is what git ignores by them, also those of folders
// further down, which floe writes anew as rules of the root.
//
// Left out are a "!" with nothing after it, two carriage returns at the end of a line and
// a folder with a line break in its name, which nobody has, a byte order mark, for which
// see TestFoundAByteOrderMarkHidesARule, and partOfName.
func TestTheRulesIgnoreWhatGitIgnores(t *testing.T) {
	t.Parallel()
	batches, size := uint64(1), 30
	if os.Getenv("FLOE_PROPERTY_LONG") != "" {
		batches, size = 40, 400
	}
	for seed := range batches {
		r := rand.New(rand.NewPCG(seed, 8))
		cases := []ignoreCase{
			{folder: "z1", rules: "/"}, {folder: "z2", rules: "*\n!d/\n!*.log"}, {folder: "z3", rules: "/d/**\n!/d/d/\n"},
			{folder: "z4", rules: "a\\ \n"}, {folder: "z5", rules: "a   \r\n"}, {folder: "z6", rules: "\\!a\n\\#a"}, {folder: "z7", rules: "*", below: "!a"},
			{folder: "z8", rules: "**/d/a"}, {folder: "z9", rules: "[[]a]"},
		}
		for i := range size {
			c := ignoreCase{folder: fmt.Sprintf(ignoreFolders[r.IntN(len(ignoreFolders))], i), rules: randomRules(r)}
			if r.IntN(3) == 0 {
				c.below = randomRules(r)
			}
			cases = append(cases, c)
		}
		if d := ignoreDiffers(t, "e/\n!b\n", cases); len(d) > 0 {
			slices.SortFunc(d, func(a, b string) int { return len(a) - len(b) })
			t.Fatalf("seed %d: %d of %d differ, such as\n%s", seed, len(d), len(cases), strings.Join(d[:min(len(d), 5)], "\n"))
		}
	}
}
