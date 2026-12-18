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
	activeCounts := make(map[*Node]int)
	var count func(n *Node) int
	count = func(n *Node) int {
		if n == nil {
			return 0
		}
		if n.Window != 0 {
			if skip[n.Window] {
				activeCounts[n] = 0
				return 0
			}
			activeCounts[n] = 1
			return 1
		}
		total := 0
		for _, c := range n.Children {
			total += count(c)
		}
		activeCounts[n] = total
		return total
	}
	total := count(root)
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

	var layoutNode func(n *Node, rect Rect)
	layoutNode = func(n *Node, rect Rect) {
		if n == nil || activeCounts[n] == 0 {
			return
		}
		if n.Window != 0 {
			rects[n.Window] = rect
			return
		}
		activeChildren := make([]*Node, 0, len(n.Children))
		activeWeights := make([]float64, 0, len(n.Children))
		for i, c := range n.Children {
			if c == nil || activeCounts[c] == 0 {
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
			layoutNode(activeChildren[0], rect)
			return
		}
		normalizeWeights(activeWeights)

		var size int32
		if n.Axis == AxisVertical {
			size = rect.H
		} else {
			size = rect.W
		}
		avail := size - innerGap*int32(m-1)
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
				layoutNode(c, cr)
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
					Y: rect.Y + prev + innerGap*int32(i),
					W: rect.W,
					H: end - prev,
				}
			} else {
				cr = Rect{
					X: rect.X + prev + innerGap*int32(i),
					Y: rect.Y,
					W: end - prev,
					H: rect.H,
				}
			}
			layoutNode(c, cr)
			prev = end
		}
	}
	layoutNode(root, usable)
	return rects
}
