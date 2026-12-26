package socket

import (
	"net"
	"syscall"
)

// Apart reports whether this process is in a sandbox with process IDs of its own,
// where it sees neither the server at path nor any other process outside, such as
// those it descends from.
func Apart(path string) bool {
	c, err := Dial(path)
	if err != nil {
		return false
	}
	defer c.Close()
	raw, err := c.(*net.UnixConn).SyscallConn()
	if err != nil {
		return false
	}
	apart := false
	err = raw.Control(func(fd uintptr) {
		// The system gives 0 for a process that has no ID here.
		cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		apart = err == nil && cred.Pid == 0
	})
	return err == nil && apart
}
