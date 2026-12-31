package e2e

import (
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// deaf counts the programs that interrupt had to signal itself.
var deaf atomic.Int32

// interrupt presses ctrl+c to end the program in front. For about one in 1,500 programs
// started on a busy Mac, the terminal echoes that key and all others that signal, but
// signals nothing, however often they are pressed, while its modes and the program in
// front are as they should be. With the echo floe has done its part, so the program is
// then signalled from here.
func (tm *term) interrupt() {
	tm.t.Helper()
	before, echoes := tm.fronts(), strings.Count(tm.screen(), "^C")
	tm.send("\x03")
	if len(before) != 1 {
		return // which of them it is cannot be told
	}
	runs := func() bool { return syscall.Kill(-before[0], 0) == nil }
	if _, ended := tm.WaitUntil(5*time.Second, func(string) bool { return !runs() }); ended {
		return
	}
	if strings.Count(tm.screen(), "^C") > echoes {
		deaf.Add(1)
		_ = syscall.Kill(-before[0], syscall.SIGINT)
	}
}

// fronts returns the process groups that shells in floe's windows have put in front.
func (tm *term) fronts() (groups []int) {
	tm.t.Helper()
	runtime := ""
	for _, v := range tm.env {
		if dir, ok := strings.CutPrefix(v, "FLOE_RUNTIME_DIR="); ok {
			runtime = dir
		}
	}
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,pgid=,stat=").Output()
	if err != nil {
		tm.t.Fatal(err)
	}
	parents, leads := make(map[int]int), make(map[int]bool)
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) != 4 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		parents[pid], _ = strconv.Atoi(f[1])
		// A shell at its prompt is in front too, and leads its session.
		leads[pid] = f[0] == f[2] && strings.Contains(f[3], "+") && !strings.Contains(f[3], "s")
	}
	server := serverPID(tm.t, runtime)
	for pid, lead := range leads {
		if !lead {
			continue
		}
		for up := parents[pid]; up > 1; up = parents[up] {
			if up == server {
				groups = append(groups, pid)
				break
			}
		}
	}
	return groups
}
