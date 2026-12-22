package core

import "math"

// ComputeTreeLayout returns the rect of every active (non-skipped) leaf in
// the tiling tree within area. skip marks windows that should not occupy
// space (for example fullscreen tiled windows). The tree is not modified.
//
// OuterGap is applied once at the root; InnerGap is applied between the
// active children of every container. SmartGaps drops both gaps when there
// is exactly one active leaf. Skipped children are excluded from weight
// renormalization and geometry.
func ComputeTreeLayout(root *Node, area Rect, params LayoutParams, skip map[WindowID]bool) map[WindowID]Rect {
	rects := make(map[WindowID]Rect)
	if root == nil {
		return rects
	}
	params = params.Clamp()
	var activeCounts map[*Node]int
	if len(skip) > 0 {
		activeCounts = make(map[*Node]int)
	}
	total := countActiveLeaves(root, skip, activeCounts)
	if total == 0 {
		return rects
	}
	outerGap := params.OuterGap
	innerGap := params.InnerGap
	if params.SmartGaps && total == 1 {
		outerGap = 0
		innerGap = 0
	}
	usable := applyOuterGap(area, outerGap)
	ctx := treeLayoutCtx{
		rects:        rects,
		activeCounts: activeCounts,
		skip:         skip,
		innerGap:     innerGap,
		noSkip:       len(skip) == 0,
	}
	ctx.layoutNode(root, usable)
	return rects
}

func countActiveLeaves(n *Node, skip map[WindowID]bool, counts map[*Node]int) int {
	if n == nil {
		return 0
	}
	if n.Window != 0 {
		if skip[n.Window] {
			if counts != nil {
				counts[n] = 0
			}
			return 0
		}
		if counts != nil {
			counts[n] = 1
		}
		return 1
	}
	total := 0
	for _, c := range n.Children {
		total += countActiveLeaves(c, skip, counts)
	}
	if counts != nil {
		counts[n] = total
	}
	return total
}

type treeLayoutCtx struct {
	rects        map[WindowID]Rect
	activeCounts map[*Node]int
	skip         map[WindowID]bool
	innerGap     int32
	noSkip       bool
}

func (ctx *treeLayoutCtx) layoutNode(n *Node, rect Rect) {
	if n == nil {
		return
	}
	if ctx.activeCounts != nil && ctx.activeCounts[n] == 0 {
		return
	}
	if n.Window != 0 {
		ctx.rects[n.Window] = rect
		return
	}

	// Fast path: no skipped leaves and a well-formed children/weights pair.
	if ctx.noSkip && treeChildrenUsable(n) {
		m := len(n.Children)
		var weightBuf [8]float64
		ctx.layoutChildren(n, n.Children, normalizedWeights(n.Weights, m, weightBuf[:]), rect)
		return
	}

	var childBuf [8]*Node
	var weightBuf [8]float64
	activeChildren := childBuf[:0]
	activeWeights := weightBuf[:0]
	for i, c := range n.Children {
		if c == nil || (ctx.activeCounts != nil && ctx.activeCounts[c] == 0) {
			continue
		}
		activeChildren = append(activeChildren, c)
		if i < len(n.Weights) {
			activeWeights = append(activeWeights, n.Weights[i])
		} else {
			activeWeights = append(activeWeights, 1)
		}
	}
	m := len(activeChildren)
	if m == 0 {
		return
	}
	if m == 1 {
		ctx.layoutNode(activeChildren[0], rect)
		return
	}
	normalizeWeights(activeWeights)
	ctx.layoutChildren(n, activeChildren, activeWeights, rect)
}

func treeChildrenUsable(n *Node) bool {
	if len(n.Weights) < len(n.Children) {
		return false
	}
	for _, c := range n.Children {
		if c == nil {
			return false
		}
	}
	return true
}

// normalizedWeights copies the first m weights into buf (or a fresh slice
// when buf is too small) and normalizes the copy, leaving n.Weights intact.
func normalizedWeights(weights []float64, m int, buf []float64) []float64 {
	var out []float64
	if m <= len(buf) {
		out = buf[:m]
	} else {
		out = make([]float64, m)
	}
	for i := 0; i < m; i++ {
		if i < len(weights) {
			out[i] = weights[i]
		} else {
			out[i] = 1
		}
	}
	normalizeWeights(out)
	return out
}

func (ctx *treeLayoutCtx) layoutChildren(n *Node, activeChildren []*Node, activeWeights []float64, rect Rect) {
	m := len(activeChildren)
	var size int32
	if n.Axis == AxisVertical {
		size = rect.H
	} else {
		size = rect.W
	}
	avail := size - ctx.innerGap*int32(m-1)
	if avail < int32(m) {
		// Pathologically small area: degrade deterministically to 1px
		// slots instead of producing zero or negative sizes.
		for i, c := range activeChildren {
			var cr Rect
			if n.Axis == AxisVertical {
				cr = Rect{
					X: rect.X,
					Y: rect.Y + int32(i)%max32(rect.H, 1),
					W: rect.W,
					H: 1,
				}
			} else {
				cr = Rect{
					X: rect.X + int32(i)%max32(rect.W, 1),
					Y: rect.Y,
					W: 1,
					H: rect.H,
				}
			}
			ctx.layoutNode(c, cr)
		}
		return
	}

	// Round boundaries from accumulated normalized weights, forcing at
	// least 1px per child and ending the last boundary at avail.
	var cum float64
	prev := int32(0)
	for i, c := range activeChildren {
		var end int32
		if i == m-1 {
			end = avail
		} else {
			cum += activeWeights[i]
			end = int32(math.Round(cum * float64(avail)))
			minEnd := prev + 1
			maxEnd := avail - int32(m-i-1)
			if end < minEnd {
				end = minEnd
			}
			if end > maxEnd {
				end = maxEnd
			}
			if end < minEnd {
				end = minEnd
			}
		}
		var cr Rect
		if n.Axis == AxisVertical {
			cr = Rect{
				X: rect.X,
				Y: rect.Y + prev + ctx.innerGap*int32(i),
				W: rect.W,
				H: end - prev,
			}
		} else {
			cr = Rect{
				X: rect.X + prev + ctx.innerGap*int32(i),
				Y: rect.Y,
				W: end - prev,
				H: rect.H,
			}
		}
		ctx.layoutNode(c, cr)
		prev = end
	}
}
