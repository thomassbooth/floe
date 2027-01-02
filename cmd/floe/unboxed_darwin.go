package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropInput throws away what a terminal has taken in and no program has read.
func dropInput(terminal *os.File) error {
	const read = 1 // FREAD
	return unix.IoctlSetPointerInt(int(terminal.Fd()), unix.TIOCFLUSH, read)
}
