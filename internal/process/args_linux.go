package process

import (
	"os"
	"strconv"
	"strings"
)

// Args returns what a process was started with, its own name first, or nil if
// the system does not say.
func Args(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(raw) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
}
