package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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

// asksForShell reads until the user presses enter by itself, and reports false if the
// input ends first. A line with text, as a command that was meant for a shell, is no such word.
func asksForShell(in io.Reader) bool {
	lines := bufio.NewReader(in)
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return false
		}
		if strings.Trim(line, "\r\n") == "" {
			return true
		}
	}
}

// runUnboxed is the program of a window that was to be in a sandbox and could get none. It
// says why, and becomes the user's shell, outside of any sandbox, only on the user's own word.
func runUnboxed(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("floe starts this itself, in a window that could get no sandbox")
	}
	shell, why := args[0], args[1]
	say := func() {
		width := 80
		if f, ok := out.(*os.File); ok {
			if size, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ); err == nil && size.Col > 0 {
				width = int(size.Col)
			}
		}
		fmt.Fprint(out, unboxedWords(why, width))
	}
	say()
	// The words are fitted to the window again when its size changes.
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	go func() {
		for range resized {
			fmt.Fprint(out, "\x1b[H\x1b[2J")
			say()
		}
	}()
	if !asksForShell(in) {
		return nil
	}
	return syscall.Exec(shell, []string{"-" + filepath.Base(shell)}, os.Environ())
}
