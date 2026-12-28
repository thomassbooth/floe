package terminal

import (
	"bytes"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/agentscreen"
)

func processName(pid int) (string, bool) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || kp.Proc.P_pid != int32(pid) {
		return "", false
	}
	// The fixed buffer may hold leftover bytes after the NUL.
	comm := kp.Proc.P_comm[:]
	if i := bytes.IndexByte(comm, 0); i >= 0 {
		comm = comm[:i]
	}
	name := string(comm)
	return name, name != ""
}

// workingDir asks the kernel what proc_pidinfo of libproc asks it, which takes
// cgo to call. lsof gave the same, but took over a second on a busy machine.
func workingDir(pid int) (string, bool) {
	// The answer is a struct proc_vnodepathinfo: the current directory and then
	// the root, each a struct vnode_info and after it a path that ends in a NUL.
	const (
		pidInfo       = 2 // PROC_INFO_CALL_PIDINFO
		vnodePathInfo = 9 // PROC_PIDVNODEPATHINFO
		pathAt        = 152
		maxPath       = 1024
		size          = 2 * (pathAt + maxPath)
	)
	var info [size]byte
	n, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, pidInfo, uintptr(pid), vnodePathInfo, 0, uintptr(unsafe.Pointer(&info[0])), size)
	if errno != 0 || n != size {
		return "", false
	}
	dir, _, _ := bytes.Cut(info[pathAt:pathAt+maxPath], []byte{0})
	return string(dir), len(dir) > 0
}

// processArgs works only for the same user's processes. macOS leaves out
// the environment of Apple's own programs, such as /bin/sh, so FLOE_AGENT on
// a shell script is seen only once the script execs the agent.
func processArgs(pid int) (agentscreen.Program, bool) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return agentscreen.Program{}, false
	}
	return parseProcArgs(raw)
}
