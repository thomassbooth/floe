package terminal

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"syscall"
	"unsafe"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/agentscreen"
)

// openTerminal returns floe's end of a new terminal and the program's.
func openTerminal() (ours, theirs *os.File, err error) { return pty.Open() }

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

// fionread is FIONREAD in sys/filio.h.
const fionread = 0x4004667f

// readLineState asks at floe's end of the terminal, which on macOS answers for
// the program's, but for what is on its way to floe.
func readLineState(pty *os.File) (s lineState, ok bool) {
	conn, err := pty.SyscallConn()
	if err != nil {
		return lineState{}, false
	}
	_ = conn.Control(func(fd uintptr) {
		mode, modeErr := unix.IoctlGetTermios(int(fd), unix.TIOCGETA)
		unread, unreadErr := unix.IoctlGetInt(int(fd), fionread)
		unshown, unshownErr := unix.IoctlGetInt(int(fd), unix.TIOCOUTQ)
		if modeErr == nil && unreadErr == nil && unshownErr == nil {
			s, ok = lineState{raw: mode.Lflag&unix.ICANON == 0, unread: unread, unshown: unshown}, true
		}
	})
	return s, ok
}

// sleeping reports whether none of a process's threads runs or is about to, and
// how often they had stopped or gone on by then.
func sleeping(pid int) (switches uint64, ok bool) {
	// The answer is a struct proc_taskinfo.
	const (
		pidInfo     = 2 // PROC_INFO_CALL_PIDINFO
		pidTaskInfo = 4 // PROC_PIDTASKINFO
		switchesAt  = 80
		runningAt   = 88
		size        = 96
	)
	var info [size]byte
	n, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, pidInfo, uintptr(pid), pidTaskInfo, 0, uintptr(unsafe.Pointer(&info[0])), size)
	if errno != 0 || n != size || binary.NativeEndian.Uint32(info[runningAt:]) != 0 {
		return 0, false
	}
	return uint64(binary.NativeEndian.Uint32(info[switchesAt:])), true
}

// shellProcesses returns the shell's children in its own group, and whether a child
// has yet to become a program and so may not have been put in front.
func shellProcesses(shell int) (group []int, starting, ok bool) {
	const (
		execed = 0x4000 // P_EXEC in sys/proc.h
		zombie = 5      // SZOMB there
	)
	own, err := unix.SysctlKinfoProc("kern.proc.pid", shell)
	if err != nil {
		return nil, false, false
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.tty", int(own.Eproc.Tdev))
	if err != nil {
		return nil, false, false
	}
	for i := range procs {
		kp := &procs[i]
		pid := int(kp.Proc.P_pid)
		if int(kp.Eproc.Ppid) != shell {
			continue
		}
		if int(kp.Eproc.Pgid) == shell {
			group = append(group, pid)
		}
		if kp.Proc.P_flag&execed == 0 && kp.Proc.P_stat != zombie {
			starting = true
		}
	}
	return group, starting, true
}

// waitsForChild reports whether a bash that sleeps does so for one of its children,
// rather than for keys. It says yes if it cannot tell. bash reads what a $(...)
// prints from a pipe. What it goes on beside is at the other end of one, or is a job
// of its startup files, which gets no input. Any other child is a command that it
// put in front in its own group, as after set +m.
func waitsForChild(shell int, children []int) bool {
	pipes, ok := pipesOf(shell)
	if !ok {
		return true
	}
	for _, reading := range pipes {
		if reading {
			return true
		}
	}
	return slices.ContainsFunc(children, func(child int) bool {
		pipes, _ := pipesOf(child)
		_, in := pipes[0]
		_, out := pipes[1]
		return !in && !out && !readsNothing(child)
	})
}

// pipesOf returns the descriptors of a process that are pipes, and whether anyone
// waits to read from each.
func pipesOf(pid int) (pipes map[int]bool, ok bool) {
	const (
		pidInfo   = 2 // PROC_INFO_CALL_PIDINFO
		listFDs   = 1 // PROC_PIDLISTFDS, which gives a struct proc_fdinfo for each
		fdInfo    = 3 // PROC_INFO_CALL_PIDFDINFO
		pipeInfo  = 6 // PROC_PIDFDPIPEINFO, which gives a struct pipe_fdinfo
		typePipe  = 6 // PROX_FDTYPE_PIPE
		entrySize = 8
		pipeSize  = 184
		statusAt  = 176
		wanted    = 8 // PIPE_WANTR in sys/pipe.h
	)
	list := make([]byte, 1024*entrySize)
	n, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, pidInfo, uintptr(pid), listFDs, 0, uintptr(unsafe.Pointer(&list[0])), uintptr(len(list)))
	if errno != 0 || int(n) == len(list) {
		return nil, false
	}
	pipes = make(map[int]bool)
	for entry := range slices.Chunk(list[:n], entrySize) {
		if binary.NativeEndian.Uint32(entry[4:]) != typePipe {
			continue
		}
		fd := binary.NativeEndian.Uint32(entry)
		var info [pipeSize]byte
		n, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, fdInfo, uintptr(pid), pipeInfo, uintptr(fd), uintptr(unsafe.Pointer(&info[0])), pipeSize)
		if errno != 0 || n != pipeSize {
			return nil, false
		}
		pipes[int(fd)] = binary.NativeEndian.Uint32(info[statusAt:])&wanted != 0
	}
	return pipes, true
}

// readsNothing reports whether the input of a process is /dev/null.
func readsNothing(pid int) bool {
	const (
		fdInfo    = 3 // PROC_INFO_CALL_PIDFDINFO
		vnodeInfo = 1 // PROC_PIDFDVNODEINFO, which gives a struct vnode_fdinfo
		size      = 176
		deviceAt  = 140
	)
	var null unix.Stat_t
	if err := unix.Stat(os.DevNull, &null); err != nil {
		return false
	}
	var info [size]byte
	n, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, fdInfo, uintptr(pid), vnodeInfo, 0, uintptr(unsafe.Pointer(&info[0])), size)
	return errno == 0 && n == size && binary.NativeEndian.Uint32(info[deviceAt:]) == uint32(null.Rdev)
}
