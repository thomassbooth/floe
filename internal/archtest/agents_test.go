package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/harness"
)

// Floe's model of agents has to fit any of them, so it may not know one.
func TestTheAgentModelNamesNoHarness(t *testing.T) {
	var files []string
	for _, dir := range []string{"agent", "lifecycle", "observe", "observed"} {
		found, err := filepath.Glob("../" + dir + "/*.go")
		if err != nil || len(found) == 0 {
			t.Fatalf("found %d files in %s: %v", len(found), dir, err)
		}
		files = append(files, found...)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(src))
		for _, h := range harness.All() {
			if !strings.Contains(lower, h.Name) {
				continue // the expression below is slow over a whole file
			}
			// A word, or one of those in an identifier: "example" holds "amp", and
			// "picks" begins with "pi".
			capital := strings.ToUpper(h.Name[:1]) + h.Name[1:]
			if m := regexp.MustCompile(`(?i:\b` + h.Name + `\b)|\b` + h.Name + `[A-Z_]|` + capital + `(?:[A-Z_]|\b)`).Find(src); m != nil {
				t.Errorf("%s names %s: %s", f, h.Name, m)
			}
		}
	}
}
