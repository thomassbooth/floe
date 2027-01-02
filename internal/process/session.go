package process

import (
	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/observed"
)

// BySession returns every running process by the ID of the session it is in,
// which is that of the process that leads it. A shell's jobs are in its session,
// also those in the background or run with sudo.
func BySession() (map[int][]int, error) {
	procs, err := all()
	if err != nil {
		return nil, err
	}
	out := make(map[int][]int)
	for pid := range procs {
		// One that has ended since is in none.
		if sid, err := unix.Getsid(pid); err == nil {
			out[sid] = append(out[sid], pid)
		}
	}
	return out, nil
}

// Family returns the running processes that belong with leader, which leads a session:
// those in it, those of known that have not ended, and all that descend from any of
// them. One that left the session and whose parent has ended is only found if known has it.
func Family(leader observed.Process, known []observed.Process) ([]observed.Process, error) {
	procs, err := all()
	if err != nil {
		return nil, err
	}
	in := make(map[int]bool)
	for _, p := range known {
		if s, ok := procs[p.PID]; ok && s.started == p.Started {
			in[p.PID] = true
		}
	}
	// Once the session is gone its ID can be that of another one.
	if s, ok := procs[leader.PID]; !ok || s.started == leader.Started {
		for pid := range procs {
			if sid, err := unix.Getsid(pid); err == nil && sid == leader.PID {
				in[pid] = true
			}
		}
	}
	for more := true; more; {
		more = false
		for pid, s := range procs {
			if !in[pid] && in[s.parent] {
				in[pid], more = true, true
			}
		}
	}
	var out []observed.Process
	for pid := range in {
		out = append(out, observed.Process{PID: pid, Started: procs[pid].started})
	}
	return out, nil
}
