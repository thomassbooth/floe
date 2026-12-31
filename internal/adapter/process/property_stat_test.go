package process

import "testing"

// Whatever a program is called, the rest of its line is read the same.
func TestPropertyAProgramsNameDoesNotChangeItsStat(t *testing.T) {
	t.Parallel()
	parts := []string{"a", " ", ")", "(", "\n", "é", ") Z 1 "}
	const length = 4
	total := 1
	for range length {
		total *= len(parts)
	}
	want := state{parent: 42, started: 987654}
	for n := range total {
		var name string
		for i := n; i > 0; i /= len(parts) {
			name += parts[i%len(parts)]
		}
		raw := "17 (" + name + ") S 42 17 17 0 -1 4194304 1 0 0 0 1 2 0 0 20 0 1 0 987654 1000 10\n"
		if got, err := parseStat(raw); err != nil || got != want {
			t.Fatalf("a program called %q is read as %+v, %v, want %+v", name, got, err, want)
		}
	}
}
