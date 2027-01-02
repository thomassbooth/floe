package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"golang.org/x/sys/unix"
)

// unboxedWords is what a window shows that was to be in a sandbox and could get none, in
// lines of at most width.
func unboxedWords(why string, width int) string {
	why = strings.TrimRight(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, why), ". ")
	return wrapped("No sandbox here: "+why+".", width) + "\n" +
		wrapped("Nothing runs in this window.", width) +
		wrapped("Open one in a project's folder, or press enter here for a shell without a sandbox.", width)
}

// wrapped breaks text between words into lines of at most width, each ended. A word that
// is longer than a line is left to the terminal.
func wrapped(text string, width int) string {
	var b strings.Builder
	used := 0
	for _, word := range strings.Fields(text) {
		n := len([]rune(word))
		switch {
		case used == 0:
		case used+1+n > width:
			b.WriteString("\n")
			used = 0
		default:
			b.WriteString(" ")
			used++
		}
		b.WriteString(word)
		used += n
	}
	return b.String() + "\n"
}

// runUnboxed is the program of a window that was to be in a sandbox and could get none. It
// says why, reads nothing, and becomes the user's shell, outside of any sandbox, only when
// the server says that the user pressed enter there, which it does with asked. What was
// typed into the terminal before that is thrown away, not left for the shell.
func runUnboxed(args []string, asked <-chan os.Signal, resized <-chan os.Signal, in, out *os.File) error {
	if len(args) != 2 {
		return errors.New("floe starts this itself, in a window that could get no sandbox")
	}
	shell, why := args[0], args[1]
	say := func() {
		width := 80
		if size, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ); err == nil && size.Col > 0 {
			width = int(size.Col)
		}
		fmt.Fprint(out, unboxedWords(why, width))
	}
	say()
	for {
		select {
		case <-resized:
			// The words are fitted to the window again when its size changes.
			fmt.Fprint(out, "\x1b[H\x1b[2J")
			say()
		case _, ok := <-asked:
			if !ok {
				return nil
			}
			if err := dropInput(in); err != nil {
				return fmt.Errorf("floe could not throw away what was typed here before, so it starts no shell: %w", err)
			}
			return syscall.Exec(shell, []string{"-" + filepath.Base(shell)}, os.Environ())
		}
	}
}
