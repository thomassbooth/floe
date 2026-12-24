package ssh

import (
	"strings"
	"testing"
)

func TestAnAddressMayHaveAPort(t *testing.T) {
	for address, want := range map[string]struct{ user, host, port, target string }{
		"workbox":            {"", "workbox", "", "workbox"},
		"me@workbox":         {"me", "workbox", "", "me@workbox"},
		"10.0.0.7:2222":      {"", "10.0.0.7", "2222", "-p 2222 10.0.0.7"},
		"me@10.0.0.7:2222":   {"me", "10.0.0.7", "2222", "-p 2222 me@10.0.0.7"},
		"me@corp.com@box:22": {"me@corp.com", "box", "22", "-p 22 me@corp.com@box"},
		"[fe80::1]:2222":     {"", "fe80::1", "2222", "-p 2222 fe80::1"},
		"fe80::1":            {"", "fe80::1", "", "fe80::1"},
		"ssh://me@box:2222/": {"me", "box", "2222", "ssh://me@box:2222/"},
		"ssh://me@box":       {"me", "box", "", "ssh://me@box"},
		"box:99999":          {"", "box:99999", "", "box:99999"},
		"me@box:~/src":       {"me", "box:~/src", "", "me@box:~/src"},
	} {
		user, host, port := Split(address)
		if user != want.user || host != want.host || port != want.port {
			t.Errorf("%s: %q, %q, %q", address, user, host, port)
		}
		options, at := target(address)
		if got := strings.Join(append(options, at), " "); got != want.target {
			t.Errorf("%s: ssh gets %q, want %q", address, got, want.target)
		}
	}
}
