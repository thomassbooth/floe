package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// moduleWith returns a module that holds the files, with one compiled package
// in its folder sub.
func moduleWith(t *testing.T, files map[string]string) module {
	t.Helper()
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return module{path: "example.com/lib", version: "v1.0.0", root: root, dirs: []string{root, sub}}
}

func TestLicensesAreKnownByTheirTerms(t *testing.T) {
	apacheShort, _, _ := strings.Cut(apacheText, "   APPENDIX:")
	for name, tc := range map[string]struct{ body, want string }{
		"MIT":                    {"MIT License\n\nCopyright (c) 2020 Someone\n\n" + mitText, "MIT"},
		"MIT wrapped otherwise":  {"Copyright (c) 2020 Someone\n\n" + strings.Join(strings.Fields(mitText), "\n"), "MIT"},
		"BSD of another holder":  {strings.ReplaceAll(goText, "Google LLC", "Example Inc."), "BSD-3-Clause"},
		"Apache":                 {apacheText, "Apache-2.0"},
		"Apache without its end": {apacheShort, "Apache-2.0"},
		"MIT with a clause more": {mitText + "\nThe Software may not be sold.\n", ""},
		"GPL":                    {"GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007\n", ""},
		"nothing":                {"", ""},
	} {
		if got, _ := kindOf(tc.body); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAModuleBringsItsLicensesAndNotices(t *testing.T) {
	m := moduleWith(t, map[string]string{
		"LICENSE.txt":     "Copyright 2020 Someone\r\n\r\n" + mitText,
		"NOTICE":          "Made by someone.\n",
		"license.go":      "package lib\n",
		"sub/LICENSE":     goText,
		"licensed_fonts":  "not a license",
		"README-LICENSES": "nor this",
	})
	c, err := describe(m)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range c.texts {
		names = append(names, x.name)
	}
	if want := []string{"LICENSE.txt", "sub/LICENSE", "NOTICE"}; !slices.Equal(names, want) {
		t.Errorf("texts are %q, want %q", names, want)
	}
	if want := []string{"MIT", "BSD-3-Clause"}; !slices.Equal(c.kinds, want) {
		t.Errorf("kinds are %q, want %q", c.kinds, want)
	}
	if out := string(render([]component{c})); strings.Contains(out, "\r") || !strings.Contains(out, "Made by someone.") {
		t.Errorf("rendered as %q", out)
	}
}

func TestAModuleThatMayNotBeShippedIsRefused(t *testing.T) {
	for want, files := range map[string]map[string]string{
		"has no license text":                    {"NOTICE": "Made by someone.\n"},
		"not a license known to be fine to ship": {"LICENSE": "GNU GENERAL PUBLIC LICENSE\n"},
	} {
		if _, err := describe(moduleWith(t, files)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
}

func TestPortedFilesBringTheMITText(t *testing.T) {
	m := moduleWith(t, map[string]string{"LICENSE": apacheText, "NOTICE": "Copyright 2006-2010 Kirill Simonov\n"})
	m.path = "go.yaml.in/yaml/v4"
	c, err := describe(m)
	if err != nil {
		t.Fatal(err)
	}
	if out := string(render([]component{c})); !strings.Contains(out, "Copyright 2006-2010 Kirill Simonov\n\nPermission is hereby granted") {
		t.Errorf("rendered without the MIT text: %s", out)
	}

	m = moduleWith(t, map[string]string{"LICENSE": apacheText})
	m.path = "go.yaml.in/yaml/v4"
	if _, err := describe(m); err == nil {
		t.Error("a NOTICE that no longer names the ported files passed")
	}
}

func TestReleasePlatforms(t *testing.T) {
	got, err := releasePlatforms("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got, platform{"darwin", "arm64"}) || !slices.Contains(got, platform{"linux", "amd64"}) {
		t.Errorf("got %v", got)
	}

	other := filepath.Join(t.TempDir(), "goreleaser.yaml")
	if err := os.WriteFile(other, []byte("builds:\n  - goos:\n      - linux\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := releasePlatforms(other); err == nil {
		t.Error("settings whose platforms it cannot read passed")
	}
}
