//go:build !hastyretry

package domain

// retryHaste divides how long floe waits before it tries a task again. Only the
// end-to-end tests build floe with another, by the tag hastyretry.
const retryHaste = 1
