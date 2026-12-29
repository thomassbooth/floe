//go:build !slowmotion

package ui

// animSlowness is how many times longer than usual windows take to glide. The
// end-to-end tests build floe with another, by the tag slowmotion.
const animSlowness = 1
