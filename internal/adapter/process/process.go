// Package process tells the system's processes apart for good, and when they
// end.
package process

import (
	"errors"
	"syscall"

	"github.com/thomassbooth/floe/internal/lifecycle"
)

// state is what the system says of a process.
type state struct {
	parent int
	// started is in the system's own measure, and the same at every look.
	started int64
	// zombie has ended, but its parent has not asked how yet.
	zombie bool
}

// maxAncestors is far more than any real chain of processes.
const maxAncestors = 64

// Of returns the process that has pid now.
func Of(pid int) (p lifecycle.Process, ok bool) {
	s, err := look(pid)
	return lifecycle.Process{PID: pid, Started: s.started}, err == nil && !s.zombie
}

// Ancestors returns the processes that pid descends from, nearest first. It
// stops at one that the system does not tell of.
func Ancestors(pid int) []lifecycle.Process {
	var out []lifecycle.Process
	s, err := look(pid)
	for err == nil && s.parent > 1 && len(out) < maxAncestors {
		pid = s.parent
		if s, err = look(pid); err == nil {
			out = append(out, lifecycle.Process{PID: pid, Started: s.started})
		}
	}
	return out
}

// over reports whether p has ended. Where the system does not say, it has not.
func over(p lifecycle.Process) bool {
	if errors.Is(syscall.Kill(p.PID, 0), syscall.ESRCH) {
		return true
	}
	s, err := look(p.PID)
	return err == nil && (s.zombie || s.started != p.Started)
}
