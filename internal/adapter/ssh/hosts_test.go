package ssh

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestHosts(t *testing.T) {
	home := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".ssh/config", `
# Host commented
Include conf.d/*  missing
Include ~/more
include config
Host den office # both at work
	HostName = %h.example.com
	Port=2222
	HostName later.example.com
HOST "attic" !cellar *.lan web?
	user me
Host -oProxyCommand=boom
Host github.com gitlab
	User git
Host attic
	HostName 10.0.0.7
Host box
	Include conf.d/for-box
Match host den
	Port 1
Host
`)
	write(".ssh/conf.d/one", "Host one\r\n  Hostname 10.0.0.1\r\n")
	write(".ssh/conf.d/two", "Host two one\n  Port 22\n")
	write(".ssh/conf.d/for-box", "Host hidden\n")
	write("more", "Host=far\n")
	want := []Host{
		{Alias: "hidden"}, // it is in conf.d as well
		{Alias: "one", Name: "10.0.0.1", Port: "22"}, {Alias: "two", Port: "22"}, {Alias: "far"},
		{Alias: "den", Name: "den.example.com", Port: "2222"}, {Alias: "office", Name: "office.example.com", Port: "2222"},
		{Alias: "attic", Name: "10.0.0.7"}, {Alias: "box"},
	}
	if got := Hosts(filepath.Join(home, ".ssh", "config")); !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got := Hosts(filepath.Join(home, "none")); len(got) != 0 {
		t.Errorf("without a file: %+v", got)
	}
}

func TestAnnouncedHostsAreOnlyHosts(t *testing.T) {
	for _, tc := range []struct{ name, port, want string }{
		{"den-mac.local.", "22", "den-mac.local"},
		{"den_mac.local", "2222", "ssh://den_mac.local:2222"},
		{name: "-oProxyCommand=boom", port: "22"},
		{name: "-v.local", port: "22"},
		{name: "a b.local", port: "22"},
		{name: "a;b.local", port: "22"},
		{name: "a\x1b[31m.local", port: "22"},
		{name: "me@den.local", port: "22"},
		{name: "$(boom).local", port: "22"},
		{name: strings.Repeat("a", 254), port: "22"},
		{name: ".", port: "22"},
		{name: "den.local", port: "0"},
		{name: "den.local", port: "70000"},
		{name: "den.local", port: "22 x"},
		{name: "", port: ""},
	} {
		h, ok := announcedHost(tc.name, tc.port)
		if ok != (tc.want != "") || ok && h.Address() != tc.want {
			t.Errorf("%q %q: %+v, %v", tc.name, tc.port, h, ok)
		}
	}
}

func TestAnnouncedStopsAtSoMany(t *testing.T) {
	var out strings.Builder
	for i := range 3 * maxAnnounced {
		out.WriteString(strings.ReplaceAll(announcedLine, "den", "den"+strings.Repeat("x", i%100)))
	}
	n := 0
	announcedIn(strings.NewReader(out.String()+out.String()), func(Host) { n++ })
	if n != maxAnnounced {
		t.Errorf("found %d", n)
	}
}

func TestAnnouncedReadsWhatTheProgramSays(t *testing.T) {
	var got []Host
	announcedIn(strings.NewReader(announcedOutput), func(h Host) { got = append(got, h) })
	if want := []Host{{Name: "den.local"}, {Name: "attic.local", Port: "2222"}}; !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
