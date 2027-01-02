package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropInput throws away what a terminal has taken in and no program has read.
func dropInput(terminal *os.File) error {
	return unix.IoctlSetInt(int(terminal.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}
