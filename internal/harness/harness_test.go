package harness

import (
	"slices"
	"strings"
	"testing"
)

func TestEveryHarnessCanBeToldFromTheOthers(t *testing.T) {
	seen := map[string]string{}
	for _, h := range All() {
		if h.Name == "" || h.Product == "" || len(h.programs) == 0 {
			t.Errorf("%+v lacks a name, a product or a program", h)
		}
		for _, id := range append([]string{"name " + h.Name, "product " + h.Product}, h.programs...) {
			if other, taken := seen[id]; taken {
				t.Errorf("%s and %s share %q", h.Name, other, id)
			}
			seen[id] = h.Name
		}
		if h.shared != nil && (h.shared.fit([]string{"notes.txt"}) || !h.shared.fit([]string{"--resume"})) {
			t.Errorf("%s takes a file for its own, or no option", h.Name)
		}
		progs := slices.Concat(h.programs, h.packages)
		for _, p := range h.packages {
			progs = append(progs, "/usr/lib/node_modules/"+p+"/dist/cli.js")
		}
		for _, end := range h.installs {
			progs = append(progs, "/home/me/"+strings.NewReplacer("[0-9]*", "1.2.3", "*", "1.2.3").Replace(end))
		}
		for _, prog := range progs {
			if got, ok := OfProgram(prog); !ok || got.Name != h.Name {
				t.Errorf("%q is taken for %q, want %s", prog, got.Name, h.Name)
			}
		}
	}
}

func TestAnUnknownHarnessKeepsItsName(t *testing.T) {
	if got := Product(Gemini); got != "Gemini CLI" {
		t.Errorf("Gemini's product is %q", got)
	}
	if got := Product("mystery"); got != "mystery" {
		t.Errorf("an unknown harness is called %q", got)
	}
	for _, prog := range []string{"", "mystery", "/bin/zsh"} {
		if h, ok := OfProgram(prog); ok {
			t.Errorf("%q is taken for %s", prog, h.Name)
		}
	}
}
