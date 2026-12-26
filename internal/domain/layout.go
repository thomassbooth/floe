package domain

import "errors"

// ErrUnknownWindow means the session does not hold the window.
var ErrUnknownWindow = errors.New("unknown window")

// ErrSessionEnding refuses a new window in a session that is closing.
var ErrSessionEnding = errors.New("session is ending")

// FrameInset is the width in cells of a window's frame on each side.
const FrameInset = 1

// MinWindow is the smallest window size, room for its frame and a short title.
var MinWindow = Size{W: 12, H: 3}

// Placement is where a window is drawn.
type Placement struct {
	Window WindowID
	Frame  Rect
}

// fit keeps r fully inside area, and at least MinWindow where the area allows.
func fit(r, area Rect) Rect {
	w := clamp(r.W, min(MinWindow.W, area.W), area.W)
	h := clamp(r.H, min(MinWindow.H, area.H), area.H)
	return Rect{
		X: clamp(r.X, area.X, area.Right()-w),
		Y: clamp(r.Y, area.Y, area.Bottom()-h),
		W: w,
		H: h,
	}
}

// split halves r along dir's axis into keep, opposite dir, and open, on the
// dir side. The halves share the border between them. It fails when a part
// would be smaller than MinWindow.
func split(r Rect, dir Direction) (keep, open Rect, ok bool) {
	if dir.Axis() == AxisX {
		first := (r.W + 2) / 2
		a := Rect{X: r.X, Y: r.Y, W: first, H: r.H}
		b := Rect{X: r.X + first - 1, Y: r.Y, W: r.W - first + 1, H: r.H}
		if b.W < MinWindow.W {
			return Rect{}, Rect{}, false
		}
		if dir == Left {
			return b, a, true
		}
		return a, b, true
	}
	first := (r.H + 2) / 2
	a := Rect{X: r.X, Y: r.Y, W: r.W, H: first}
	b := Rect{X: r.X, Y: r.Y + first - 1, W: r.W, H: r.H - first + 1}
	if b.H < MinWindow.H {
		return Rect{}, Rect{}, false
	}
	if dir == Up {
		return b, a, true
	}
	return a, b, true
}

// grow extends r across gone, which shares one of r's edges.
func grow(r, gone Rect) Rect {
	switch {
	case meets(gone.Right(), r.X):
		return Rect{X: gone.X, Y: r.Y, W: r.Right() - gone.X, H: r.H}
	case meets(r.Right(), gone.X):
		return Rect{X: r.X, Y: r.Y, W: gone.Right() - r.X, H: r.H}
	case meets(gone.Bottom(), r.Y):
		return Rect{X: r.X, Y: gone.Y, W: r.W, H: r.Bottom() - gone.Y}
	default:
		return Rect{X: r.X, Y: r.Y, W: r.W, H: gone.Bottom() - r.Y}
	}
}

// meets reports whether a frame that ends before end and one that starts at
// start share the border between them. Frames laid out before borders were
// shared lie side by side instead, and count as well.
func meets(end, start int) bool { return end-start == 1 || end == start }

// centerDistance is in doubled cells so no rounding is needed.
func centerDistance(a, b Rect) int {
	dx := (2*a.X + a.W) - (2*b.X + b.W)
	dy := (2*a.Y + a.H) - (2*b.Y + b.H)
	return abs(dx) + abs(dy)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// clamp limits v to [lo, hi]; when the range is empty, hi wins.
func clamp(v, lo, hi int) int {
	return min(max(v, lo), hi)
}
