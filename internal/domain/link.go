package domain

import (
	"net/netip"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxLinkURL = 2048
	maxLinkID  = 256
)

// Link is a hyperlink a program printed around some text, with OSC 8.
type Link struct {
	URL string
	// ID ties together cells of one link that are not next to each other,
	// such as one wrapped over two lines. It is often empty.
	ID string
}

// NewLink makes a link from a URL and OSC 8 parameters ("id=x:other=y"). It
// reports false for a link unsafe to pass to the outer terminal: a scheme
// other than http, https, file or mailto, too long, or with control
// characters. Only a safe id parameter is kept.
func NewLink(target, params string) (Link, bool) {
	scheme, rest, ok := strings.Cut(target, ":")
	if !ok || rest == "" || len(target) > maxLinkURL || !printable(target) {
		return Link{}, false
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "file", "mailto":
	default:
		return Link{}, false
	}
	link := Link{URL: target}
	for param := range strings.SplitSeq(params, ":") {
		if id, ok := strings.CutPrefix(param, "id="); ok && len(id) <= maxLinkID && printable(id) && !strings.Contains(id, ";") {
			link.ID = id
		}
	}
	return link, true
}

// IsFile reports whether a link points at a local file. Opening one can run
// it, so it takes more care than a web page.
func (l Link) IsFile() bool {
	scheme, _, _ := strings.Cut(l.URL, ":")
	return strings.EqualFold(scheme, "file")
}

// IsLocal reports whether a link leads to something on the machine that it was
// printed on, such as a file or a server on localhost. On another machine it
// leads nowhere, or to the wrong thing.
func (l Link) IsLocal() bool {
	if l.IsFile() {
		return true
	}
	u, err := url.Parse(l.URL)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && (addr.IsLoopback() || addr.IsUnspecified())
}

// printable rejects control characters, which could end an escape sequence
// early.
func printable(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}
