package e2e

import (
	"os"
	"testing"
)

// aloneOverEnv names a file to write once the tests that run by themselves are
// over, for whoever waits with work of their own, as make check does with the
// unit tests.
const aloneOverEnv = "FLOE_E2E_ALONE_OVER"

// Go runs the tests in the order of their files' names, and those without
// t.Parallel one by one before the others go on. This file is the last, so its
// test runs after every one that measures a delay or watches an animation.
func TestTheTestsThatRunAloneAreOver(t *testing.T) {
	path := os.Getenv(aloneOverEnv)
	if path == "" {
		return
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
