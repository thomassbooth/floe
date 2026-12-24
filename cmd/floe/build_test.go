package main

import (
	"runtime/debug"
	"testing"
)

func TestOnlyABuildOfCertainSourceIsNamedByIt(t *testing.T) {
	const commit = "v0.15.1-0.20261224012016-74952c0302a9"
	for name, tt := range map[string]struct {
		stamped, recorded, sum string
		want                   string // empty if named by its binary
	}{
		"a published release":               {"v0.15.0", "v0.15.0", "", "source v0.15.0"},
		"that release from go install":      {"", "v0.15.0", "h1:abc=", "source v0.15.0"},
		"a commit from go install":          {"", commit, "h1:abc=", "source " + commit},
		"a checkout, perhaps the wrong one": {"", commit, "", ""},
		"a checkout at a release":           {"", "v0.15.0", "", ""},
		"a stamp on some commit":            {"v1.0.0", commit, "", ""},
		"a release with changes":            {"v0.15.0", "v0.15.0+dirty", "", ""},
		"a stamp that admits to changes":    {"v0.15.0+dirty", "v0.15.0+dirty", "", ""},
		"a stamp on unknown source":         {"v1.0.0", "(devel)", "", ""},
		"unknown source":                    {"", "(devel)", "", ""},
		"nothing recorded":                  {"", "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			id, ok := sourceID(tt.stamped, debug.Module{Version: tt.recorded, Sum: tt.sum})
			if id != tt.want || ok != (tt.want != "") {
				t.Errorf("got %q, %v; want %q", id, ok, tt.want)
			}
		})
	}
}
