package e2e

import (
	"slices"
	"strings"
	"testing"
)

// Programs such as Claude Code draw long lines with CSI b, which repeats the
// character before it.
func TestRepeatedCharacterIsTheOneBefore(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, printf, want string
	}{
		{"ascii", `t=\033[10b`, "t" + strings.Repeat("=", 11)},
		{"line", `t\342\224\200\033[10b`, "t" + strings.Repeat("─", 11)},
		{"wide", `t\344\270\226\033[10b`, "t" + strings.Repeat("世", 11)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tm := launch(t, 80, 24)
			tm.waitFor(" 1 sh ")
			tm.waitPrompts(1)
			tm.typeLine(`printf '` + tc.printf + `\nend\n'`)

			// Only a whole row can match, never the command line.
			var rows []string
			end := -1
			tm.waitUntil("the output to end", func(string) bool {
				rows = tm.lines()
				for i, row := range rows {
					rows[i] = strings.TrimRight(strings.Trim(row, "│"), " ")
				}
				end = slices.Index(rows, "end")
				return end > 0
			})
			if got := rows[end-1]; got != tc.want {
				t.Errorf("printf '%s' shows %q, want %q. Screen:\n%s", tc.printf, got, tc.want, tm.screen())
			}
		})
	}
}
