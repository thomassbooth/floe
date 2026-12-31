package release

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Releases are in one order, by their numbers, and any other build is neither newer nor
// older than anything.
func TestReleasesAreInOneOrder(t *testing.T) {
	t.Parallel()
	var all []string
	for _, a := range []int{0, 1, 2, 10} {
		for _, b := range []int{0, 9, 10} {
			for _, c := range []int{0, 2, 11} {
				all = append(all, fmt.Sprintf("v%d.%d.%d", a, b, c))
			}
		}
	}
	for i, a := range all {
		for j, b := range all {
			if Newer(a, b) != (i > j) {
				t.Errorf("Newer(%s, %s) = %v", a, b, Newer(a, b))
			}
		}
		for _, other := range []string{"", "dev", "v1.2", "1.2.3", "v1.2.3-rc1", "v1.2.3+dirty", "v1.2.3\n", "v99999999999999999999.0.0", "v0.15.1-0.2026+dirty"} {
			if Newer(a, other) || Newer(other, a) {
				t.Errorf("%q and %s are in an order", other, a)
			}
		}
	}
}

// A file has the checksum of its own line, by its whole name, however the lines are
// written and in whatever order they are.
func TestAFileHasItsOwnChecksum(t *testing.T) {
	t.Parallel()
	names := []string{"floe_1.0.0_linux_arm64.tar.gz", "floe_1.0.0_linux_amd64.tar.gz", "floe_1.0.0_linux_amd64.tar.gz.sbom", "old_floe_1.0.0_linux_amd64.tar.gz"}
	for from := range names {
		order := slices.Concat(names[from:], names[:from])
		for _, between := range []string{"  ", " *", "\t"} {
			for _, end := range []string{"\n", "\r\n"} {
				var sums strings.Builder
				for _, n := range order {
					fmt.Fprintf(&sums, "%X%s%s%s", n, between, n, end)
				}
				text := strings.TrimSuffix(sums.String(), end)
				for _, n := range names {
					if got, ok := checksum([]byte(text), n); !ok || got != fmt.Sprintf("%x", n) {
						t.Errorf("%s has %q, %v in %q", n, got, ok, text)
					}
				}
				if got, ok := checksum([]byte(text), "floe"); ok {
					t.Errorf("a file that is not there has %q", got)
				}
			}
		}
	}
}
