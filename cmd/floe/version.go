package main

import "runtime/debug"

// version is stamped in by release builds:
// go build -ldflags "-X main.version=v1.2.3".
var version string

// release is the stamped version, else the one Go records (the tag for
// "go install ...@v1.2.3", commit-based for a local build), else "dev".
func release() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
