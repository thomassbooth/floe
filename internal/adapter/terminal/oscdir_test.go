package terminal

import (
	"os"
	"testing"
)

func TestReportedDir(t *testing.T) {
	t.Parallel()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for report, want := range map[string]string{
		"file:///src/floe":                   "/src/floe",
		"file://localhost/src":               "/src",
		"file://" + host + "/src/":           "/src",
		"file:///a%20b/caf%C3%A9":            "/a b/café",
		"file:///100%25;x#y?z":               "/100%;x#y?z",
		"file:///":                           "/",
		"/src/100%":                          "/src/100%",
		"file://elsewhere.example/src":       "",
		"file:///bad%zz":                     "",
		"file:///nul%00":                     "",
		"file://" + host:                     "",
		"src":                                "",
		"":                                   "",
		"kitty-shell-cwd://" + host + "/src": "",
	} {
		if got := reportedDir(report); got != want {
			t.Errorf("reportedDir(%q) = %q, want %q", report, got, want)
		}
	}
}

func TestSameHost(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"mac", "Mac", true},
		{"mac", "mac.local", true},
		{"web.example.com", "web", true},
		{"web.example.com", "web.example.org", false},
		{"web", "db", false},
	} {
		if got := sameHost(tc.a, tc.b); got != tc.want {
			t.Errorf("sameHost(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}
