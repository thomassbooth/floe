package socket

import "os"

// maxPath leaves room for the NUL in sun_path's 104 bytes.
const maxPath = 103

// tempDir is the user's own, which macOS gives every login of theirs.
func tempDir() string { return os.TempDir() }
