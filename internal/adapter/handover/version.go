//go:build !stranger

package handover

// version is the first byte of a state. It is raised when an older floe could not make
// sense of the format; a newer one has to read all that came before.
const version = 1
