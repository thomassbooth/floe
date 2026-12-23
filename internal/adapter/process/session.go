package process

import "golang.org/x/sys/unix"

// BySession returns every running process by the ID of the session it is in,
// which is that of the process that leads it. A shell's jobs are in its session,
// also those in the background or run with sudo.
func BySession() (map[int][]int, error) {
	pids, err := all()
	if err != nil {
		return nil, err
	}
	out := make(map[int][]int)
	for _, pid := range pids {
		// One that has ended since is in none.
		if sid, err := unix.Getsid(pid); err == nil {
			out[sid] = append(out[sid], pid)
		}
	}
	return out, nil
}
