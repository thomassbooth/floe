package socket

// maxPath leaves room for the NUL in sun_path's 108 bytes.
const maxPath = 107

// tempDir is the same at every login, which TMPDIR need not be: a server
// started in one has to be found from the next.
func tempDir() string { return "/tmp" }
