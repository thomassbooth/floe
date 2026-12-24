package main

import (
	"net/netip"
	"testing"
)

func TestPickAddress(t *testing.T) {
	on := func(tunnel bool, addresses ...string) networkInterface {
		n := networkInterface{tunnel: tunnel}
		for _, a := range addresses {
			n.addresses = append(n.addresses, netip.MustParseAddr(a))
		}
		return n
	}
	loopback := on(false, "127.0.0.1")
	bridge := on(false, "172.17.0.1")
	lan := on(false, "192.168.1.20")
	vpn := on(true, "10.8.0.2")
	for name, c := range map[string]struct {
		up     []networkInterface
		routed string
		want   string
	}{
		"the network, not a bridge":      {[]networkInterface{loopback, bridge, lan}, "192.168.1.20", "192.168.1.20"},
		"the network behind a VPN":       {[]networkInterface{loopback, lan, vpn}, "10.8.0.2", "192.168.1.20"},
		"a network without the internet": {[]networkInterface{loopback, lan}, "", "192.168.1.20"},
		"only a VPN":                     {[]networkInterface{loopback, vpn}, "10.8.0.2", "10.8.0.2"},
		"one that no router gave out":    {[]networkInterface{loopback, on(false, "169.254.3.4")}, "", ""},
		"offline":                        {[]networkInterface{loopback}, "", ""},
	} {
		var routed, want netip.Addr
		if c.routed != "" {
			routed = netip.MustParseAddr(c.routed)
		}
		if c.want != "" {
			want = netip.MustParseAddr(c.want)
		}
		if got := pickAddress(c.up, routed); got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}
