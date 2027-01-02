package socket

import "syscall"

// From sys/un.h, which package syscall does not have.
const (
	solLocal     = 0
	localPeerPID = 2
)

func peerPID(fd int) int {
	pid, err := syscall.GetsockoptInt(fd, solLocal, localPeerPID)
	if err != nil {
		return 0
	}
	return pid
}
