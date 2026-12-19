package core

import "fmt"

// MainLocation is the edge of the output the main area is attached to,
// following rivercarro's main-location option.
type MainLocation string

const (
	MainLeft   MainLocation = "left"
	MainRight  MainLocation = "right"
	MainTop    MainLocation = "top"
	MainBottom MainLocation = "bottom"
)

// LayoutName identifies a layout algorithm.
type LayoutName string

const (
	LayoutSplith    LayoutName = "splith"
	LayoutSplitV    LayoutName = "splitv"
	LayoutStacking  LayoutName = "stacking"
	LayoutTile      LayoutName = "tile"
	LayoutMonocle   LayoutName = "monocle"
	LayoutTabbed    LayoutName = "tabbed"
	LayoutFibonacci LayoutName = "fibonacci"
	LayoutColumns   LayoutName = "columns"
	LayoutFloating  LayoutName = "floating"
)

// DefaultLayout is the layout new workspaces start with when the model has
// not configured another one.
const DefaultLayout = LayoutSplith

// LayoutParams are the per-workspace knobs that parameterize a layout.
// Every field is adjustable at runtime via the command interface. The json
// tags are part of the snapshot schema.
type LayoutParams struct {
	// MainRatio is the fraction of the output occupied by the main area,
	// clamped to [MinMainRatio, MaxMainRatio].
	MainRatio float64 `json:"main_ratio"`
	// MainCount is the number of windows in the main area, >= 1.
	MainCount int `json:"main_count"`
	// MainLocation is the edge the main area is attached to.
	MainLocation MainLocation `json:"main_location"`
	// InnerGap is the gap in pixels between adjacent windows.
	InnerGap int32 `json:"inner_gap"`
	// OuterGap is the gap in pixels between windows and the output edge.
	OuterGap int32 `json:"outer_gap"`
	// SmartGaps disables all gaps when the layout would place only one
	// window on the output.
	SmartGaps bool `json:"smart_gaps"`
}

const (
	MinMainRatio = 0.1
	MaxMainRatio = 0.9
)

// DefaultLayoutParams returns the parameters new workspaces start with.
func DefaultLayoutParams() LayoutParams {
	return LayoutParams{
		MainRatio:    0.6,
		MainCount:    1,
		MainLocation: MainLeft,
		InnerGap:     0,
		OuterGap:     0,
		SmartGaps:    false,
	}
}

// Clamp normalizes the parameters into their valid ranges.
func (p LayoutParams) Clamp() LayoutParams {
	if p.MainRatio < MinMainRatio {
		p.MainRatio = MinMainRatio
	}
	if p.MainRatio > MaxMainRatio {
		p.MainRatio = MaxMainRatio
	}
	if p.MainCount < 1 {
		p.MainCount = 1
	}
	if p.InnerGap < 0 {
		p.InnerGap = 0
	}
	if p.OuterGap < 0 {
		p.OuterGap = 0
	}
	switch p.MainLocation {
	case MainLeft, MainRight, MainTop, MainBottom:
	default:
		p.MainLocation = MainLeft
	}
	return p
}

// ComputeLayout computes the geometry for count tiled windows within area
// using the named layout. The returned slice always has exactly count
// entries. Index 0 is the first window in the workspace stack (the first
// main window).
//
// ComputeLayout is a pure function: it depends only on its arguments, never
// on model state, which is what makes layouts trivially unit-testable.
func ComputeLayout(layout LayoutName, area Rect, count int, p LayoutParams) []Rect {
	if count <= 0 {
		return nil
	}
	p = p.Clamp()
	switch layout {
	case LayoutMonocle:
		return arrangeMonocle(area, count, p)
	case LayoutTabbed:
		return arrangeTabbed(area, count, p)
	case LayoutFibonacci:
		return arrangeFibonacci(area, count, p)
	case LayoutColumns:
		return arrangeColumns(area, count, p)
	default:
		return arrangeTile(area, count, p)
	}
}

// ValidLayout reports whether name is a known layout.
func ValidLayout(name LayoutName) bool {
	switch name {
	case LayoutSplith, LayoutSplitV, LayoutStacking,
		LayoutTile, LayoutMonocle, LayoutTabbed, LayoutFibonacci, LayoutColumns,
		LayoutFloating:
		return true
	}
	return false
}

// isFloatingLayout reports whether ws is in the dwm-style floating layout:
// tree leaves are kept in the tree but rendered and manipulated as floating
// windows.
func isFloatingLayout(ws *Workspace) bool {
	return ws != nil && ws.Layout == LayoutFloating
}

// floatingCascadeRect returns the deterministic default rectangle for the
// idx-th window in the floating layout: two thirds of the area, centered and
// offset by idx*32 pixels, clamped so it stays entirely within area. It is a
// pure function used by Arrange so rendering never mutates the model.
func floatingCascadeRect(area Rect, idx int) Rect {
	if area.Empty() {
		return Rect{}
	}
	w := int32(int64(area.W) * 2 / 3)
	h := int32(int64(area.H) * 2 / 3)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if w > area.W {
		w = area.W
	}
	if h > area.H {
		h = area.H
	}
	if idx < 0 {
		idx = 0
	}
	x := int64(area.X) + int64(area.W-w)/2 + int64(idx)*32
	y := int64(area.Y) + int64(area.H-h)/2 + int64(idx)*32
	maxX := int64(area.X) + int64(area.W-w)
	maxY := int64(area.Y) + int64(area.H-h)
	if x > maxX {
		x = maxX
	}
	if x < int64(area.X) {
		x = int64(area.X)
	}
	if y > maxY {
		y = maxY
	}
	if y < int64(area.Y) {
		y = int64(area.Y)
	}
	return Rect{X: int32(x), Y: int32(y), W: w, H: h}
}

// isSplitLayout reports whether name is one of the split tree layouts whose
// geometry comes from the tiling tree's axes.
func isSplitLayout(name LayoutName) bool {
	return name == LayoutSplith || name == LayoutSplitV
}

// isOverlapLayout reports whether name draws all tiled windows in the same
// full usable area (monocle/stacking/tabbed emulation).
func isOverlapLayout(name LayoutName) bool {
	return name == LayoutMonocle || name == LayoutStacking || name == LayoutTabbed
}

// axisForLayout returns the default split axis for a new insertion under
// the named layout.
func axisForLayout(name LayoutName) SplitAxis {
	if name == LayoutSplitV {
		return AxisVertical
	}
	return AxisHorizontal
}

// arrangeMonocle gives every window the full usable area.
func arrangeMonocle(area Rect, count int, p LayoutParams) []Rect {
	usable := area
	if !p.SmartGaps {
		usable = applyOuterGap(area, p.OuterGap)
	}
	rects := make([]Rect, count)
	for i := range rects {
		rects[i] = usable
	}
	return rects
}

// arrangeTabbed puts all windows full-screen, stacked. Only the focused
// window is visible; the rest are hidden behind it. This is effectively
// monocle but indicates the intent is tabs (the bar shows workspace).
func arrangeTabbed(area Rect, count int, p LayoutParams) []Rect {
	return arrangeMonocle(area, count, p)
}

// arrangeFibonacci is the classic dwindle/fibonacci layout. Each window
// takes a half of the remaining usable rectangle, alternating horizontal and
// vertical splits, and the last window keeps the final remainder. Index 0 is
// the left/top window and the rest spiral to the right/bottom.
func arrangeFibonacci(area Rect, count int, p LayoutParams) []Rect {
	if count <= 0 {
		return nil
	}
	p = p.Clamp()
	smart := p.SmartGaps && count == 1
	outer := p.OuterGap
	inner := p.InnerGap
	if smart {
		outer = 0
		inner = 0
	}
	usable := applyOuterGap(area, outer)
	if count == 1 {
		return []Rect{usable}
	}
	rects := make([]Rect, count)
	r := usable
	ok := true
	for i := 0; i < count-1; i++ {
		if i%2 == 0 {
			avail := int64(r.W) - int64(inner)
			if avail < 2 {
				ok = false
				break
			}
			w := int32(avail / 2)
			rem := int32(avail - int64(w))
			if w < 1 || rem < 1 || r.H < 1 {
				ok = false
				break
			}
			rects[i] = Rect{X: r.X, Y: r.Y, W: w, H: r.H}
			r = Rect{X: r.X + w + inner, Y: r.Y, W: rem, H: r.H}
		} else {
			avail := int64(r.H) - int64(inner)
			if avail < 2 {
				ok = false
				break
			}
			h := int32(avail / 2)
			rem := int32(avail - int64(h))
			if h < 1 || rem < 1 || r.W < 1 {
				ok = false
				break
			}
			rects[i] = Rect{X: r.X, Y: r.Y, W: r.W, H: h}
			r = Rect{X: r.X, Y: r.Y + h + inner, W: r.W, H: rem}
		}
	}
	if ok {
		rects[count-1] = r
		for i := range rects {
			if rects[i].W < 1 || rects[i].H < 1 || !usable.ContainsRect(rects[i]) {
				ok = false
				break
			}
		}
	}
	if ok {
		return rects
	}
	return arrangeFibonacciFallback(usable, count, inner)
}

// arrangeFibonacciFallback degrades deterministically when fibonacci splits
// would produce zero/negative geometry (tiny areas or huge gaps). It tiles the
// usable area evenly along whichever axis can hold every window, falling back
// to splitEven's 1px slots when neither axis can.
func arrangeFibonacciFallback(usable Rect, count int, inner int32) []Rect {
	gaps := int64(inner) * int64(count-1)
	if int64(usable.W) >= int64(count)+gaps {
		return splitEven(usable, count, axisX, inner)
	}
	if int64(usable.H) >= int64(count)+gaps {
		return splitEven(usable, count, axisY, inner)
	}
	return splitEven(usable, count, axisX, inner)
}

// arrangeColumns divides the output into N equal columns.
func arrangeColumns(area Rect, count int, p LayoutParams) []Rect {
	if count <= 0 {
		return nil
	}
	p = p.Clamp()
	smart := p.SmartGaps && count == 1
	outer := p.OuterGap
	inner := p.InnerGap
	if smart {
		outer = 0
		inner = 0
	}
	usable := applyOuterGap(area, outer)
	return splitEven(usable, count, axisX, inner)
}

// arrangeTile implements the classic master/stack layout: MainCount windows
// split the main area evenly along the secondary axis, the remaining windows
// split the stack area evenly along the secondary axis.
func arrangeTile(area Rect, count int, p LayoutParams) []Rect {
	smart := p.SmartGaps && count == 1
	outer := p.OuterGap
	inner := p.InnerGap
	if smart {
		outer = 0
		inner = 0
	}
	usable := applyOuterGap(area, outer)

	nMain := p.MainCount
	if nMain > count {
		nMain = count
	}
	nStack := count - nMain

	if nStack == 0 {
		// Only the main column exists; it takes the full usable area.
		return splitEven(usable, nMain, secondaryAxis(p.MainLocation), inner)
	}

	mainArea, stackArea := splitMain(usable, p.MainLocation, p.MainRatio, inner)
	rects := make([]Rect, 0, count)
	rects = append(rects, splitEven(mainArea, nMain, secondaryAxis(p.MainLocation), inner)...)
	rects = append(rects, splitEven(stackArea, nStack, secondaryAxis(p.MainLocation), inner)...)
	return rects
}

type axis int

const (
	axisX axis = iota
	axisY
)

// secondaryAxis returns the axis along which windows within the main or
// stack area are stacked. A left/right main area stacks its windows
// vertically; a top/bottom main area stacks them horizontally.
func secondaryAxis(loc MainLocation) axis {
	switch loc {
	case MainTop, MainBottom:
		return axisX
	default:
		return axisY
	}
}

// applyOuterGap shrinks area by gap on all edges.
func applyOuterGap(area Rect, gap int32) Rect {
	if gap <= 0 {
		return area
	}
	return area.Inset(gap)
}

// splitMain divides usable into a main area and a stack area separated by
// gap, with the main area attached to the edge given by loc and sized by
// ratio along the primary axis.
func splitMain(usable Rect, loc MainLocation, ratio float64, gap int32) (main, stack Rect) {
	switch loc {
	case MainTop, MainBottom:
		mainH := proportion(usable.H, gap, ratio)
		stackH := usable.H - mainH - gap
		if loc == MainTop {
			main = Rect{X: usable.X, Y: usable.Y, W: usable.W, H: mainH}
			stack = Rect{X: usable.X, Y: usable.Y + mainH + gap, W: usable.W, H: stackH}
		} else {
			stack = Rect{X: usable.X, Y: usable.Y, W: usable.W, H: stackH}
			main = Rect{X: usable.X, Y: usable.Y + stackH + gap, W: usable.W, H: mainH}
		}
	default: // left, right
		mainW := proportion(usable.W, gap, ratio)
		stackW := usable.W - mainW - gap
		if loc == MainLeft {
			main = Rect{X: usable.X, Y: usable.Y, W: mainW, H: usable.H}
			stack = Rect{X: usable.X + mainW + gap, Y: usable.Y, W: stackW, H: usable.H}
		} else {
			stack = Rect{X: usable.X, Y: usable.Y, W: stackW, H: usable.H}
			main = Rect{X: usable.X + stackW + gap, Y: usable.Y, W: mainW, H: usable.H}
		}
	}
	return main, stack
}

// proportion returns the size of the main area given the total size, the gap
// separating main from stack, and the ratio. The result is always at least 1
// and leaves at least 1 pixel for the stack.
func proportion(total, gap int32, ratio float64) int32 {
	avail := total - gap
	if avail < 2 {
		// Pathologically small area: give main everything we can.
		return max32(total/2, 1)
	}
	n := int32(float64(avail) * ratio)
	if n < 1 {
		n = 1
	}
	if n > avail-1 {
		n = avail - 1
	}
	return n
}

// splitEven divides area into n rectangles of equal size along the given
// axis, separated by gap. Remainder pixels are distributed one each to the
// first rectangles so the union always exactly covers area.
func splitEven(area Rect, n int, along axis, gap int32) []Rect {
	if n <= 0 {
		return nil
	}
	if n == 1 {
		return []Rect{area}
	}
	rects := make([]Rect, n)
	totalGap := gap * int32(n-1)
	switch along {
	case axisY:
		avail := area.H - totalGap
		if avail < int32(n) {
			// Not enough room to give every window a pixel; degrade to
			// overlapping 1-px-tall slots rather than producing zero or
			// negative heights.
			for i := range rects {
				rects[i] = Rect{X: area.X, Y: area.Y + int32(i)%max32(area.H, 1), W: area.W, H: 1}
			}
			return rects
		}
		each := avail / int32(n)
		rem := avail % int32(n)
		y := area.Y
		for i := range rects {
			h := each
			if int32(i) < rem {
				h++
			}
			rects[i] = Rect{X: area.X, Y: y, W: area.W, H: h}
			y += h + gap
		}
	case axisX:
		avail := area.W - totalGap
		if avail < int32(n) {
			for i := range rects {
				rects[i] = Rect{X: area.X + int32(i)%max32(area.W, 1), Y: area.Y, W: 1, H: area.H}
			}
			return rects
		}
		each := avail / int32(n)
		rem := avail % int32(n)
		x := area.X
		for i := range rects {
			w := each
			if int32(i) < rem {
				w++
			}
			rects[i] = Rect{X: x, Y: area.Y, W: w, H: area.H}
			x += w + gap
		}
	}
	return rects
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// ParseMainLocation parses a main-location argument.
func ParseMainLocation(s string) (MainLocation, error) {
	switch MainLocation(s) {
	case MainLeft, MainRight, MainTop, MainBottom:
		return MainLocation(s), nil
	}
	return "", fmt.Errorf("invalid main location %q (want left|right|top|bottom)", s)
}
