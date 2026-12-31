package handover

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Ready is what a floe prints that was asked whether it can take over, and can.
const Ready = "ready"

// CheckFile is the number that the state has among the open files of a floe that Check
// runs.
const CheckFile = 3

// Check runs exe with args to have it say Ready once it has read the state, and returns
// why it did not.
func Check(exe string, args []string, state *os.File, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.ExtraFiles = []*os.File{state} // becomes CheckFile
	cmd.WaitDelay = time.Second
	var said, complained bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &complained
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%s did not say within %s that it can take over", exe, limit)
	case err != nil:
		return fmt.Errorf("%s cannot take over: %w: %s", exe, err, bytes.TrimSpace(complained.Bytes()))
	case strings.TrimSpace(said.String()) != Ready:
		return fmt.Errorf("%s does not say that it can take over", exe)
	}
	return nil
}

// Replace has this process run exe with args in place of floe, with only the files in
// keep and the standard ones left open. It returns only if that fails, with all as it was.
func Replace(exe string, args []string, keep []int) error {
	open, err := openFiles()
	if err != nil {
		return err
	}
	// No program may start while the files are to stay open, or it would get them too.
	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	for _, fd := range open {
		if err := closeOnExec(fd, !slices.Contains(keep, fd)); err != nil && slices.Contains(keep, fd) {
			for _, fd := range keep {
				_ = closeOnExec(fd, true)
			}
			return err
		}
	}
	var limit syscall.Rlimit
	limited := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit) == nil
	err = syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
	for _, fd := range keep {
		_ = closeOnExec(fd, true)
	}
	if limited {
		// Exec put back the one that floe was started with, which can be too low for it.
		_ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit)
	}
	return fmt.Errorf("run %s: %w", exe, err)
}

// KeepToSelf has no program that is started from here on get a file that is open now,
// but the standard ones. Those that Replace left open would be passed on otherwise.
func KeepToSelf() error {
	open, err := openFiles()
	if err != nil {
		return err
	}
	for _, fd := range open {
		_ = closeOnExec(fd, true) // the one that listed them is closed by now
	}
	return nil
}

// openFiles returns the numbers of the open files after the standard ones.
func openFiles() ([]int, error) {
	dir, err := os.Open("/dev/fd")
	if err != nil {
		return nil, fmt.Errorf("list the open files: %w", err)
	}
	names, err := dir.Readdirnames(-1)
	if err := cmp.Or(err, dir.Close()); err != nil {
		return nil, fmt.Errorf("list the open files: %w", err)
	}
	var open []int
	for _, name := range names {
		if fd, err := strconv.Atoi(name); err == nil && fd > 2 {
			open = append(open, fd)
		}
	}
	if len(open) == 0 {
		return nil, errors.New("list the open files: there are none")
	}
	return open, nil
}

func closeOnExec(fd int, closes bool) error {
	flags := 0
	if closes {
		flags = syscall.FD_CLOEXEC
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_SETFD, uintptr(flags)); errno != 0 {
		return fmt.Errorf("keep file %d open: %w", fd, errno)
	}
	return nil
}
