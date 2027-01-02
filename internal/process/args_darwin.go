package process

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// Args returns what a process was started with, its own name first, or nil if
// the system does not say.
func Args(pid int) []string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) < 4 {
		return nil
	}
	// The number of arguments, the program's path, padding, then the arguments
	// and the environment, each ended by a NUL.
	count := int(binary.NativeEndian.Uint32(raw))
	_, rest, _ := bytes.Cut(raw[4:], []byte{0})
	fields := bytes.Split(bytes.TrimLeft(rest, "\x00"), []byte{0})
	if len(fields) < count {
		return nil
	}
	args := make([]string, count)
	for i := range args {
		args[i] = string(fields[i])
	}
	return args
}
