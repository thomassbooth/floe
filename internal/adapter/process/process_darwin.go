package process

import "golang.org/x/sys/unix"

// zombieStat is SZOMB in sys/proc.h.
const zombieStat = 5

func look(pid int) (state, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return state{}, err
	}
	if kp.Proc.P_pid != int32(pid) {
		return state{}, unix.ESRCH
	}
	at := kp.Proc.P_starttime
	return state{
		parent:  int(kp.Eproc.Ppid),
		started: at.Sec*1e6 + int64(at.Usec),
		zombie:  kp.Proc.P_stat == zombieStat,
	}, nil
}
