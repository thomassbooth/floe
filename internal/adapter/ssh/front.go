package ssh

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
	"unsafe"
)

// startInFront has cmd run as a shell runs a program: in a process group of its
// own, which the terminal takes for the one in front. back makes that floe
// again. Without a terminal to be in front of, cmd just runs.
func startInFront(cmd *exec.Cmd) (back func(), err error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return func() {}, cmd.Start()
	}
	before, err := front(tty)
	if err != nil {
		_ = tty.Close()
		return func() {}, cmd.Start()
	}
	// Whoever is not in front and changes who is gets one of these, and stops.
	signal.Ignore(syscall.SIGTTOU)
	cmd.SysProcAttr = &syscall.SysProcAttr{Foreground: true, Ctty: int(tty.Fd())}
	started := cmd.Start()
	done := make(chan struct{})
	if started == nil {
		go keepGoing(cmd.Process.Pid, done)
	}
	back = func() {
		close(done)
		_ = setFront(tty, before)
		signal.Reset(syscall.SIGTTOU)
		_ = tty.Close()
	}
	if started != nil {
		back()
		return nil, started
	}
	return back, nil
}

// keepGoing undoes ctrl+z. There is no shell to continue the program with, and
// floe would wait for it forever.
func keepGoing(group int, done <-chan struct{}) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			_ = syscall.Kill(-group, syscall.SIGCONT)
		}
	}
}

func front(tty *os.File) (group int32, err error) {
	err = terminalGroup(tty, syscall.TIOCGPGRP, &group)
	return group, err
}

func setFront(tty *os.File, group int32) error {
	return terminalGroup(tty, syscall.TIOCSPGRP, &group)
}

func terminalGroup(tty *os.File, request uintptr, group *int32) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, tty.Fd(), request, uintptr(unsafe.Pointer(group))); errno != 0 {
		return errno
	}
	return nil
}
