package main

import (
	"slices"
	"strings"
	"testing"
)

// A license with anything added is not taken for the one it was made from, wherever that
// is and whatever it looks like. The exceptions are what essence leaves out on purpose: a
// title, a copyright line and "All rights reserved.".
func TestNoClauseGoesUnseen(t *testing.T) {
	clauses := []string{"Not for sale.", "4. Not for sale.", "- Not for sale.", "not", "*  no", "THE MIT LICENSE IS NOT THIS", "Copyright holders must be paid.", "All rights reserved by nobody."}
	t.Parallel()
	for kind, body := range map[string]string{"MIT": mitText, "BSD-3-Clause": goText, "Apache-2.0": apacheText} {
		if got, _ := kindOf(body); got != kind {
			t.Fatalf("%s as it is counts as %q", kind, got)
		}
		lines := strings.Split(strings.Trim(body, "\n"), "\n")
		for at := range len(lines) + 1 {
			// One at each line, as reading a license takes a while with the race detector.
			clause := clauses[at%len(clauses)]
			changed := strings.Join(slices.Insert(slices.Clone(lines), at, clause), "\n")
			if got, ok := kindOf(changed); ok {
				t.Errorf("%s with %q as line %d counts as %s", kind, clause, at+1, got)
			}
			if at < len(lines) && strings.TrimSpace(lines[at]) != "" && essence(lines[at]) != "" {
				if got, ok := kindOf(strings.Join(slices.Delete(slices.Clone(lines), at, at+1), "\n")); ok {
					t.Errorf("%s without line %d counts as %s", kind, at+1, got)
				}
			}
		}
	}
}
