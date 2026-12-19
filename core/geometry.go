package core

import "fmt"

// Rect is a rectangle in the compositor's logical coordinate space.
// Wayland uses int32 for all coordinates; we match it to avoid conversions
// at the protocol boundary.
type Rect struct {
	X, Y, W, H int32
}

func (r Rect) String() string {
	return fmt.Sprintf("%dx%d%+d%+d", r.W, r.H, r.X, r.Y)
}

// Empty reports whether the rectangle has no area.
func (r Rect) Empty() bool {
	return r.W <= 0 || r.H <= 0
}

// Contains reports whether the point (x, y) is inside the rectangle.
func (r Rect) Contains(x, y int32) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Overlaps reports whether r and other share any area.
func (r Rect) Overlaps(other Rect) bool {
	if r.Empty() || other.Empty() {
		return false
	}
	return r.X < other.X+other.W && other.X < r.X+r.W &&
		r.Y < other.Y+other.H && other.Y < r.Y+r.H
}

// ContainsRect reports whether other lies entirely within r.
func (r Rect) ContainsRect(other Rect) bool {
	if other.Empty() {
		return false
	}
	return other.X >= r.X && other.Y >= r.Y &&
		other.X+other.W <= r.X+r.W && other.Y+other.H <= r.Y+r.H
}

// CenterIn returns a rectangle of size w x h centered within r.
// If w or h exceed r's size the result is clamped to r's origin on that axis
// so the top-left corner (and any close button living there) stays reachable.
func (r Rect) CenterIn(w, h int32) Rect {
	x := r.X + (r.W-w)/2
	y := r.Y + (r.H-h)/2
	if w > r.W {
		x = r.X
	}
	if h > r.H {
		y = r.Y
	}
	return Rect{X: x, Y: y, W: w, H: h}
}

// Inset returns r shrunk by n on every edge. If the result would be empty,
// the rectangle collapses toward its center rather than going negative.
func (r Rect) Inset(n int32) Rect {
	if 2*n >= r.W || 2*n >= r.H {
		// Degenerate: keep a 1x1 rect at the center so callers never see
		// a negative size.
		return Rect{X: r.X + r.W/2, Y: r.Y + r.H/2, W: 1, H: 1}
	}
	return Rect{X: r.X + n, Y: r.Y + n, W: r.W - 2*n, H: r.H - 2*n}
}

// Center returns the center point of the rectangle.
func (r Rect) Center() (int32, int32) {
	return r.X + r.W/2, r.Y + r.H/2
}

// Intersect returns the overlapping region of r and other, or the zero Rect
// if they do not overlap.
func (r Rect) Intersect(other Rect) Rect {
	x1 := max32(r.X, other.X)
	y1 := max32(r.Y, other.Y)
	x2 := min32(r.X+r.W, other.X+other.W)
	y2 := min32(r.Y+r.H, other.Y+other.H)
	if x2 <= x1 || y2 <= y1 {
		return Rect{}
	}
	return Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// clampRectToArea shifts and shrinks r so it lies entirely within area. It is
// used for placements that must stay on screen (such as the floating layout)
// without mutating the window's stored FloatRect.
func clampRectToArea(r, area Rect) Rect {
	if area.Empty() || r.Empty() {
		return r
	}
	if r.W > area.W {
		r.W = area.W
	}
	if r.H > area.H {
		r.H = area.H
	}
	if r.X < area.X {
		r.X = area.X
	}
	if r.X+r.W > area.X+area.W {
		r.X = area.X + area.W - r.W
	}
	if r.Y < area.Y {
		r.Y = area.Y
	}
	if r.Y+r.H > area.Y+area.H {
		r.Y = area.Y + area.H - r.H
	}
	return r
}
