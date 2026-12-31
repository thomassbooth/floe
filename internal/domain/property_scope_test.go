package domain

import (
	"math/rand/v2"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// globPattern is an independent reading of what docs/jobs.md says of paths: a regular
// expression for the same paths. It knows a [ only as [a-z] and the like.
func globPattern(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	parts := strings.Split(strings.TrimSuffix(glob, "/"), "/")
	for i, part := range parts {
		last := i == len(parts)-1
		if part == "**" {
			if last {
				b.WriteString(".*$")
				// "e2e/**" is the same as "e2e".
				return regexp.MustCompile(strings.Replace(b.String(), "/.*$", "(?:/.*)?$", 1))
			}
			b.WriteString("(?:[^/]+/)*")
			continue
		}
		for _, r := range part {
			switch r {
			case '*':
				b.WriteString("[^/]*")
			case '?':
				b.WriteString("[^/]")
			case '[', ']', '-':
				b.WriteRune(r)
			default:
				b.WriteString(regexp.QuoteMeta(string(r)))
			}
		}
		if !last {
			b.WriteString("/")
		}
	}
	return regexp.MustCompile(b.String() + "(?:/.*)?$")
}

// propertySeeds is how many random cases a property is tried with, FLOE_PROPERTY_TIMES as
// many if that is set.
func propertySeeds(n int) uint64 {
	if times, err := strconv.Atoi(os.Getenv("FLOE_PROPERTY_TIMES")); err == nil && times > 0 {
		n *= times
	}
	return uint64(n)
}

// combined has every list of up to max of the words, the shortest first, joined.
func combined(words []string, max int, sep string) []string {
	var out []string
	last := []string{""}
	for n := range max {
		var next []string
		for _, l := range last {
			for _, w := range words {
				if n == 0 {
					next = append(next, w)
				} else {
					next = append(next, l+sep+w)
				}
			}
		}
		out, last = append(out, next...), next
	}
	return out
}

func TestPropertyAGlobIsForThePathsThatTheDocsSay(t *testing.T) {
	t.Parallel()
	globs := combined([]string{"**", "*", "a", "a*", "?b", "[a-b]", "*.é"}, 3, "/")
	paths := combined([]string{"a", "ab", "b", "é.é", "*"}, 4, "/")
	bad := 0
	for _, glob := range globs {
		if text := globMistake("frozen", glob); text != "" {
			t.Fatalf("%q is refused: %s", glob, text)
		}
		// "**/**" has no part of its own to be at the end of a path.
		simple := glob
		for strings.Contains(simple, "**/**") {
			simple = strings.ReplaceAll(simple, "**/**", "**")
		}
		re := globPattern(simple)
		for _, p := range paths {
			if got, want := GlobMatches(glob, p), re.MatchString(p); got != want {
				if bad++; bad <= 5 {
					t.Errorf("%q for %q: %v, and by the docs %v", glob, p, got, want)
				}
			}
			for _, same := range []string{glob + "/", glob + "/**"} {
				if GlobMatches(same, p) != GlobMatches(glob, p) {
					if bad++; bad <= 5 {
						t.Errorf("%q and %q differ for %q", glob, same, p)
					}
				}
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d in all", bad)
	}
}

// No glob that is accepted is one that matches nothing because it cannot be read, which
// would leave what it was to freeze open without a word.
func TestPropertyAGlobThatCannotBeReadIsRefused(t *testing.T) {
	t.Parallel()
	for _, glob := range combined([]string{"[", "]", "a", "-", "^", "*", "/"}, 6, "") {
		if globMistake("frozen", glob) != "" {
			continue
		}
		for part := range strings.SplitSeq(strings.TrimSuffix(glob, "/"), "/") {
			for _, name := range []string{"", "a", "-", "]", "a-a", "[a]"} {
				if part == "**" {
					continue
				}
				if _, err := path.Match(part, name); err != nil {
					t.Fatalf("%q is accepted, and matching %q with %q says %v", glob, part, name, err)
				}
			}
		}
	}
}

// Each path that changed has a line exactly if it may not have: frozen, a link to a folder
// or outside what the task touches, and not another task's work, which spares it for all
// but what is frozen. A line with a job's name is for a path that only that one froze.
func TestPropertyABreachIsEachPathThatMayNotHaveChanged(t *testing.T) {
	t.Parallel()
	globs := []string{"a", "a/**", "b/*", "**/x", "*.go", "c"}
	paths := combined([]string{"a", "b", "x", "m.go"}, 2, "/")
	some := func(r *rand.Rand, from []string, max int) []string {
		var out []string
		for range r.IntN(max + 1) {
			if s := from[r.IntN(len(from))]; !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		return out
	}
	for seed := range propertySeeds(3000) {
		r := rand.New(rand.NewPCG(seed, 3))
		own, other := some(r, globs, 2), some(r, globs, 2)
		// What both froze is told as the other's: see TestFoundWhatAJobFrozeItselfIsSaidToBeAnothers.
		// So no path here is frozen by both.
		changed := slices.DeleteFunc(some(r, paths, 8), func(p string) bool { return matchesAny(own, p) && matchesAny(other, p) })
		other = slices.DeleteFunc(other, func(g string) bool { return slices.Contains(own, g) })
		scope := ScopeIn(Task{Job: 2, Worktree: "w", Dir: "/w", Touches: some(r, globs, 2)}, []Job{
			{ID: 1, Name: "other", Frozen: other, Bases: []TreeBase{{Worktree: "w", Dir: "/w", Base: "c"}}},
			{ID: 2, Name: "own", Frozen: own},
			{ID: 3, Name: "elsewhere", Frozen: []string{"**"}, Bases: []TreeBase{{Worktree: "v", Dir: "/v", Base: "c"}}},
		})
		links, merged := some(r, orNone(changed), 2), some(r, orNone(changed), 3)
		want := make(map[string]string)
		for _, p := range changed {
			switch frozen := matchesAny(own, p) || matchesAny(other, p); {
			case !frozen && slices.Contains(merged, p):
			case slices.Contains(links, p):
				want[p] = "(a link to a folder"
			case matchesAny(own, p):
				want[p] = "(frozen)"
			case frozen:
				want[p] = `(frozen by the job "other")`
			case len(scope.Touches) > 0 && !matchesAny(scope.Touches, p):
				want[p] = "(not in its touches)"
			}
		}
		is := func(p string) bool { return slices.Contains(merged, p) }
		lines := strings.Split(scope.Breach(changed, links, is), "\n")
		if lines[0] == "" {
			lines = nil
		}
		// With the same commit to hold what is frozen against, both ways say the same paths.
		since := scope.BreachSince(changed, links, changed, "first", is)
		if len(lines) != len(want) || (since == "") != (len(want) == 0) || since != "" && strings.Count(since, "\n")+1 != len(want) {
			t.Fatalf("seed %d: %+v\nchanged %q, links %q, merged %q\ngot %q\nsince %q\nwant %q", seed, scope, changed, links, merged, lines, since, want)
		}
		for _, line := range lines {
			p, why, _ := strings.Cut(line, " ")
			if want[p] == "" || !strings.HasPrefix(why, want[p]) || !strings.Contains("\n"+since, "\n"+p+" (") {
				t.Fatalf("seed %d: %q, want %q, since %q", seed, line, want[p], since)
			}
		}
	}
}

// orNone is paths, or one that did not change if there are none.
func orNone(paths []string) []string {
	if len(paths) == 0 {
		return []string{"zz"}
	}
	return paths
}

// What a reviewer names is taken as floe compares paths, so naming it so changes nothing,
// and no way of writing a path gets one past what is frozen. A name that ends in a space
// is left out, as only a slash after that keeps it.
func TestPropertyAPathThatAFindingNamesIsOneFromTheRoot(t *testing.T) {
	t.Parallel()
	taken := 0
	for _, p := range combined([]string{"a", ".", "/", "a b", "..", "é"}, 6, "") {
		got, err := namedPaths([]string{p, p})
		if err != nil {
			continue
		}
		taken++
		again, err := namedPaths(got)
		if len(got) != 1 || err != nil || !slices.Equal(got, again) {
			t.Fatalf("%q is taken as %q, and that as %q, %v", p, got, again, err)
		}
		if parts := strings.Split(got[0], "/"); got[0] != "." && (slices.Contains(parts, "") || slices.Contains(parts, ".") || slices.Contains(parts, "..")) {
			t.Fatalf("%q is taken as %q", p, got[0])
		}
	}
	if taken < 1000 {
		t.Errorf("only %d were taken", taken)
	}
}
