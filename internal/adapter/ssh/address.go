package ssh

import (
	"net"
	"strconv"
	"strings"
)

const scheme = "ssh://"

// Split takes an address apart. What it does not say is "".
func Split(address string) (user, host, port string) {
	rest, isURL := strings.CutPrefix(strings.TrimSpace(address), scheme)
	if isURL {
		rest = strings.TrimSuffix(rest, "/")
	}
	i := strings.LastIndex(rest, "@")
	host = rest[i+1:]
	if i > 0 {
		user = rest[:i]
	}
	if h, p, err := net.SplitHostPort(host); err == nil && validPort(p) {
		return user, h, p
	}
	return user, strings.Trim(host, "[]"), ""
}

func validPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0
}

// target is the arguments by which ssh finds address. It takes host:port only in
// a URL, and there no IPv6 address.
func target(address string) (options []string, host string) {
	user, host, port := Split(address)
	if port == "" || strings.HasPrefix(address, scheme) {
		return nil, address
	}
	if user != "" {
		host = user + "@" + host
	}
	return []string{"-p", port}, host
}
