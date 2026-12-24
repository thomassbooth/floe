package main

import (
	"net"
	"net/netip"
	"slices"
)

// networkInterface is one that is up, with its IPv4 addresses.
type networkInterface struct {
	// tunnel is one such as a VPN's, which others on the network cannot reach.
	tunnel    bool
	addresses []netip.Addr
}

// ownAddress is where others on the network reach this machine, or "" if it is
// on none.
func ownAddress() string {
	found, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var up []networkInterface
	for _, i := range found {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		n := networkInterface{tunnel: i.Flags&net.FlagPointToPoint != 0}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
				n.addresses = append(n.addresses, p.Addr())
			}
		}
		up = append(up, n)
	}
	if a := pickAddress(up, routedAddress()); a.IsValid() {
		return a.String()
	}
	return ""
}

// routedAddress is the one that traffic to the internet leaves from. Connecting
// a UDP socket only looks up the route and sends nothing.
func routedAddress() netip.Addr {
	conn, err := net.Dial("udp4", "192.0.2.1:9") // reserved for documentation
	if err != nil {
		return netip.Addr{}
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
}

// pickAddress prefers the routed address, which tells the network apart from
// the bridges of containers and virtual machines. A tunnel's address is the
// last resort.
func pickAddress(up []networkInterface, routed netip.Addr) netip.Addr {
	var direct, tunneled []netip.Addr
	for _, n := range up {
		for _, a := range n.addresses {
			switch {
			case !a.IsGlobalUnicast():
			case n.tunnel:
				tunneled = append(tunneled, a)
			default:
				direct = append(direct, a)
			}
		}
	}
	for _, some := range [][]netip.Addr{direct, tunneled} {
		if slices.Contains(some, routed) {
			return routed
		}
		if len(some) > 0 {
			return some[0]
		}
	}
	return netip.Addr{}
}
