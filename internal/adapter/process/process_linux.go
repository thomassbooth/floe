package process

import (
	"os"
	"strconv"
)

func look(pid int) (state, error) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return state{}, err
	}
	return parseStat(string(raw))
}

// all returns the processes that have not ended.
func all() (map[int]state, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make(map[int]state)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if s, err := look(pid); err == nil && !s.zombie {
			out[pid] = s
		}
	}
	return out, nil
}
