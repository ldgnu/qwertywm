package core

// Scroll layout (niri-style): every tiled leaf of the workspace is a column
// laid out side by side, all with the same width (LayoutParams.MainRatio of
// the usable area) and separated by InnerGap. The output shows a viewport of
// that strip; Workspace.ScrollOffset is the horizontal offset in pixels
// between the left edge of the usable area and the left edge of the first
// column.
//
// All geometry here is pure: it depends only on the arguments, never on the
// model, so Arrange stays deterministic and side-effect free.

// isScrollLayout reports whether name is the scrolling column layout.
func isScrollLayout(name LayoutName) bool {
	return name == LayoutScroll
}

// scrollMetrics holds the derived geometry of a scroll-layout workspace.
type scrollMetrics struct {
	usable   Rect
	count    int
	colWidth int32
	innerGap int32
	step     int32 // colWidth + innerGap
}

// scrollLayoutMetrics derives the column geometry for count columns in area.
func scrollLayoutMetrics(area Rect, count int, p LayoutParams) scrollMetrics {
	p = p.Clamp()
	outer := p.OuterGap
	inner := p.InnerGap
	if p.SmartGaps && count == 1 {
		outer = 0
		inner = 0
	}
	usable := applyOuterGap(area, outer)
	colW := int32(float64(usable.W) * p.MainRatio)
	if colW < 1 {
		colW = 1
	}
	if colW > usable.W {
		colW = usable.W
	}
	return scrollMetrics{
		usable:   usable,
		count:    count,
		colWidth: colW,
		innerGap: inner,
		step:     colW + inner,
	}
}

// contentWidth is the total width of the column strip (columns plus the
// gaps between them).
func (s scrollMetrics) contentWidth() int64 {
	if s.count <= 0 {
		return 0
	}
	return int64(s.count-1)*int64(s.step) + int64(s.colWidth)
}

// maxOffset is the largest viewport offset that keeps the strip anchored:
// the last column never sits further right than the usable right edge.
func (s scrollMetrics) maxOffset() int32 {
	if s.count <= 0 {
		return 0
	}
	over := s.contentWidth() - int64(s.usable.W)
	if over <= 0 {
		return 0
	}
	if over > int64(maxInt32) {
		return maxInt32
	}
	return int32(over)
}

// clampOffset normalizes an offset into [0, maxOffset].
func (s scrollMetrics) clampOffset(offset int32) int32 {
	if offset < 0 {
		return 0
	}
	if max := s.maxOffset(); offset > max {
		return max
	}
	return offset
}

// columnLeft returns the x coordinate of column idx for the given offset.
func (s scrollMetrics) columnLeft(idx int, offset int32) int32 {
	x := int64(s.usable.X) - int64(offset) + int64(idx)*int64(s.step)
	if x > int64(maxInt32) {
		return maxInt32
	}
	if x < int64(minInt32) {
		return minInt32
	}
	return int32(x)
}

// offsetForCenter returns the offset that puts column idx centered in the
// viewport, clamped to the strip bounds.
func (s scrollMetrics) offsetForCenter(idx int) int32 {
	if idx < 0 || idx >= s.count {
		return 0
	}
	left := int64(idx) * int64(s.step)
	o := left - int64(s.usable.W-s.colWidth)/2
	if o > int64(maxInt32) {
		return s.maxOffset()
	}
	if o < int64(minInt32) {
		return 0
	}
	return s.clampOffset(int32(o))
}

// offsetForVisible shifts offset the minimum amount needed so column idx is
// fully inside the viewport. The result is always clamped.
func (s scrollMetrics) offsetForVisible(idx int, offset int32) int32 {
	offset = s.clampOffset(offset)
	if idx < 0 || idx >= s.count {
		return offset
	}
	left := int32(int64(idx) * int64(s.step))
	right := int64(left) + int64(s.colWidth)
	if left < offset {
		offset = left
	}
	if right > int64(offset)+int64(s.usable.W) {
		offset = int32(right - int64(s.usable.W))
	}
	return s.clampOffset(offset)
}

// arrangeScroll computes the column rectangles for count tiled windows and
// returns them alongside the effective viewport offset. focusIdx (or -1 when
// the focused window is not a tiled column) is always brought fully into
// view: the viewport is nudged the minimum distance needed, or the stored
// offset when the column is already visible.
func arrangeScroll(area Rect, count int, p LayoutParams, offset int32, focusIdx int) ([]Rect, int32) {
	if count <= 0 {
		return nil, 0
	}
	s := scrollLayoutMetrics(area, count, p)
	eff := s.offsetForVisible(focusIdx, offset)
	rects := make([]Rect, count)
	for i := range rects {
		rects[i] = Rect{
			X: s.columnLeft(i, eff),
			Y: s.usable.Y,
			W: s.colWidth,
			H: s.usable.H,
		}
	}
	return rects, eff
}

const (
	minInt32 = -1 << 31
	maxInt32 = 1<<31 - 1
)
