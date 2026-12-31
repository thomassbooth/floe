package domain

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// chained has tasks that come after each other as after says, by their index.
func chained(after [][]int) JobSpec {
	spec := JobSpec{Name: "x", Goal: "y"}
	for i, firsts := range after {
		t := TaskSpec{Name: fmt.Sprint("t", i), Agent: []string{"checker"}, Prompt: "do it"}
		for _, f := range firsts {
			t.After = append(t.After, fmt.Sprint("t", f))
		}
		spec.Tasks = append(spec.Tasks, t)
	}
	return spec
}

// startable has the tasks that can start one after the other, as floe hands them out.
func startable(after [][]int) int {
	done := make([]bool, len(after))
	for again := true; again; {
		again = false
		for i, firsts := range after {
			if !done[i] && !slices.ContainsFunc(firsts, func(f int) bool { return !done[f] }) {
				done[i], again = true, true
			}
		}
	}
	n := 0
	for _, d := range done {
		if d {
			n++
		}
	}
	return n
}

// A file is taken exactly if all of its tasks can come to their turn. What it is refused for
// is so: each circle that is named is one, and no task is in two. That two circles without a
// task in common are both named is not so: see TestFoundACircleIsHiddenByAnotherThatItOnlyLeadsTo.
func TestPropertyAFileIsTakenIfAllItsTasksCanStart(t *testing.T) {
	t.Parallel()
	check := func(after [][]int) {
		t.Helper()
		mistakes := chained(after).Validate()
		if (len(mistakes) == 0) != (startable(after) == len(after)) {
			t.Fatalf("%v: %d of them can start, and the mistakes are %+v", after, startable(after), mistakes)
		}
		seen := make(map[string]bool)
		for _, m := range mistakes {
			_, circle, ok := strings.Cut(m.Text, "none can start: ")
			if !ok {
				t.Fatalf("%v: %q", after, m.Text)
			}
			circle, _, _ = strings.Cut(circle, ". ")
			names := strings.Split(circle, " after ")
			if len(names) < 3 || names[0] != names[len(names)-1] {
				t.Fatalf("%v: %q is no circle", after, circle)
			}
			for i, name := range names[1:] {
				var from, to int
				fmt.Sscanf(names[i], `"t%d"`, &from)
				fmt.Sscanf(name, `"t%d"`, &to)
				if !slices.Contains(after[from], to) || seen[name] {
					t.Fatalf("%v: %s does not come after %s, or is in two circles", after, names[i], name)
				}
				seen[name] = true
			}
		}
	}
	// All that three tasks can come after, and then more at random.
	others := [][][]int{{{}, {1}, {2}, {1, 2}, {2, 1}}, {{}, {0}, {2}, {0, 2}, {2, 0}}, {{}, {0}, {1}, {0, 1}, {1, 0}}}
	for _, a := range others[0] {
		for _, b := range others[1] {
			for _, c := range others[2] {
				check([][]int{a, b, c})
			}
		}
	}
	for seed := range propertySeeds(3000) {
		r := rand.New(rand.NewPCG(seed, 4))
		after := make([][]int, 2+r.IntN(7))
		for i := range after {
			for range r.IntN(3) {
				if f := r.IntN(len(after)); f != i {
					after[i] = append(after[i], f)
				}
			}
		}
		check(after)
	}
}
