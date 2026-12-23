package main

import "testing"

func TestOnlyALaterReleaseIsNewer(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"v0.14.0", "v0.13.0", true},
		{"v0.10.0", "v0.9.5", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.13.0", "v0.13.0", false},
		{"v0.13.0", "v0.14.0", false},
		{"dev", "v0.13.0", false},
		{"v0.14.0", "dev", false},
		{"v0.14.1-0.20261224000000-c4ccb45d2f1a", "v0.13.0", false},
		{"v0.14.0+dirty", "v0.13.0", false},
	} {
		if got := newerRelease(tt.a, tt.b); got != tt.want {
			t.Errorf("newerRelease(%q, %q) = %v", tt.a, tt.b, got)
		}
	}
}
