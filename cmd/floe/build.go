package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
)

// buildID names the code of this floe, so a client never talks to a server built
// from different code, even one built moments ago. A release has the same name on
// every platform.
func buildID() (string, error) {
	if info, ok := debug.ReadBuildInfo(); ok {
		if id, ok := sourceID(version, info.Main); ok {
			return id, nil
		}
	}
	return binaryID()
}

// sourceID names a build by the version Go recorded of its source, if that is
// sure to say what code it holds. It is for a module that Go downloaded, which has
// a checksum, and for a release, stamped with that same version.
//
// It is not for any other build in a checkout: in a worktree inside another
// checkout that ignores it, Go records the outer one's commit, and no changes. Nor
// does a stamp alone do, as any code can be given any.
func sourceID(stamped string, main debug.Module) (id string, ok bool) {
	if main.Version == "" || main.Version == "(devel)" || strings.HasSuffix(main.Version, "+dirty") {
		return "", false
	}
	if main.Sum == "" && stamped != main.Version {
		return "", false
	}
	// The space keeps it from ever equaling a binaryID.
	return "source " + main.Version, true
}

// binaryID is a hash of this binary, in hexadecimal.
func binaryID() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find floe binary: %w", err)
	}
	f, err := os.Open(exe)
	if err != nil {
		return "", fmt.Errorf("read floe binary: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read floe binary: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}
