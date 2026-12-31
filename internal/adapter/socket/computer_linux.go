package socket

import (
	"os"
	"strings"
)

// computer tells this computer, as long as it runs, from any other that has the
// same files. Containers on one computer have its boot ID in common but a host
// name each, which goes by the namespace so that a change of name does not count.
func computer() (string, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	names, err := os.Readlink("/proc/self/ns/uts")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(boot)) + " " + names, nil
}
