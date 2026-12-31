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
	return stateOf(kp), nil
}

func stateOf(kp *unix.KinfoProc) state {
	at := kp.Proc.P_starttime
	return state{
		parent:  int(kp.Eproc.Ppid),
		started: at.Sec*1e6 + int64(at.Usec),
		zombie:  kp.Proc.P_stat == zombieStat,
	}
}

// all returns the processes that have not ended.
func all() (map[int]state, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	out := make(map[int]state, len(procs))
	for i := range procs {
		if s := stateOf(&procs[i]); !s.zombie {
			out[int(procs[i].Proc.P_pid)] = s
		}
	}
	return out, nil
}
