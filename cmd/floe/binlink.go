package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// lastingPath returns a path to the server's binary for the programs in its windows, which
// outlive that binary when floe is upgraded: a link that each server points to its own. If
// there can be none, it is exe itself.
func lastingPath(exe string) string {
	dir, err := defaultPlace().Dir()
	link := filepath.Join(dir, "floe")
	if err == nil {
		err = pointTo(link, exe)
	}
	if err != nil {
		log.Print("agents lose touch with floe once it is upgraded: ", err)
		return exe
	}
	return link
}

// pointTo makes link lead to exe. At any moment there is the old one or the new one.
func pointTo(link, exe string) error {
	// A link to a link could lead to another release later.
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return fmt.Errorf("find floe binary: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		return fmt.Errorf("link to floe binary: %w", err)
	}
	// Only the one server that holds the state directory does this.
	next := link + ".next"
	_ = os.Remove(next)
	if err := os.Symlink(exe, next); err != nil {
		return fmt.Errorf("link to floe binary: %w", err)
	}
	if err := os.Rename(next, link); err != nil {
		return fmt.Errorf("link to floe binary: %w", err)
	}
	return nil
}
