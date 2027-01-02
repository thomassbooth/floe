package process

import (
	"fmt"
	"strconv"
	"strings"
)

// parseStat reads Linux's /proc/PID/stat, see proc_pid_stat(5). It is here, not
// in the Linux file, so every platform tests it.
func parseStat(raw string) (state, error) {
	// The second field is the program's name, which can hold spaces and
	// parentheses itself.
	fields := strings.Fields(raw[strings.LastIndexByte(raw, ')')+1:])
	if len(fields) < 20 {
		return state{}, fmt.Errorf("a process's stat has only %d fields after its name", len(fields))
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return state{}, fmt.Errorf("a process's parent: %w", err)
	}
	started, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return state{}, fmt.Errorf("a process's start: %w", err)
	}
	return state{parent: parent, started: started, zombie: fields[0] == "Z" || fields[0] == "X"}, nil
}
