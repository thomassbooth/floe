package terminal

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// reportedDir reads the directory a shell reports with OSC 7, a file URL or a
// plain path. It is "" for one on another machine, as from a shell reached
// over ssh, and for anything it cannot read.
func reportedDir(report string) string {
	path := report
	if rest, ok := strings.CutPrefix(report, "file://"); ok {
		i := strings.IndexByte(rest, '/')
		if i < 0 || !isThisHost(rest[:i]) {
			return ""
		}
		var err error
		if path, err = url.PathUnescape(rest[i:]); err != nil {
			return ""
		}
	}
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return ""
	}
	return filepath.Clean(path)
}

func isThisHost(host string) bool {
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	own, err := os.Hostname()
	return err == nil && sameHost(host, own)
}

// sameHost lets either name leave out its domain.
func sameHost(a, b string) bool {
	shortA, domainA, _ := strings.Cut(a, ".")
	shortB, domainB, _ := strings.Cut(b, ".")
	return strings.EqualFold(shortA, shortB) &&
		(domainA == "" || domainB == "" || strings.EqualFold(domainA, domainB))
}
