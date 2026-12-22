package core

import (
	"math"
	"strconv"
	"strings"
)

// ResizeUnit is the unit of a resize amount.
type ResizeUnit uint8

const (
	// ResizePx is an absolute pixel amount.
	ResizePx ResizeUnit = iota
	// ResizePpt is a percentage-point amount of the parent container (or of
	// the window's current size when floating).
	ResizePpt
)

// parseResizeAmount parses an amount and optional unit from args. Accepted
// forms: ["10"], ["10px"], ["10","px"], ["10ppt"], ["10","ppt"].
func parseResizeAmount(args []string) (amount int32, unit ResizeUnit, ok bool) {
	if len(args) < 1 || len(args) > 2 {
		return 0, ResizePx, false
	}
	tok := args[0]
	hadUnit := false
	unit = ResizePx
	switch {
	case strings.HasSuffix(tok, "ppt"):
		unit = ResizePpt
		tok = strings.TrimSuffix(tok, "ppt")
		hadUnit = true
	case strings.HasSuffix(tok, "px"):
		unit = ResizePx
		tok = strings.TrimSuffix(tok, "px")
		hadUnit = true
	}
	if len(args) == 2 {
		if hadUnit {
			return 0, ResizePx, false
		}
		switch args[1] {
		case "px":
			unit = ResizePx
		case "ppt":
			unit = ResizePpt
		default:
			return 0, ResizePx, false
		}
	}
	if tok == "" {
		return 0, ResizePx, false
	}
	n, err := strconv.ParseInt(tok, 10, 32)
	if err != nil {
		return 0, ResizePx, false
	}
	return int32(n), unit, true
}

const resizeUsage = "usage: resize shrink|grow width|height <amount> [px|ppt] | resize left|right|up|down <amount> [px|ppt] | resize horizontal|vertical <±px>"

// cmdResize implements both the legacy floating resize and the sway-like
// tiled/floating resize forms.
func cmdResize(m *Model, args []string) (string, error) {
	// Legacy form: resize horizontal|vertical <±px>
	if len(args) == 2 && (args[0] == "horizontal" || args[0] == "vertical") {
		delta, err := strconv.ParseInt(args[1], 10, 32)
		if err != nil {
			return "", cmdErrf("invalid size delta %q", args[1])
		}
		w := m.floatFocused()
		if w == nil {
			return "", nil
		}
		r := w.FloatRect
		switch args[0] {
		case "horizontal":
			minW := int32(minResizeW)
			if w.MinW > 0 {
				minW = w.MinW
			}
			newW := max32(r.W+int32(delta), minW)
			if w.MaxW > 0 && newW > w.MaxW {
				newW = w.MaxW
			}
			r.X -= (newW - r.W) / 2
			r.W = newW
		case "vertical":
			minH := int32(minResizeH)
			if w.MinH > 0 {
				minH = w.MinH
			}
			newH := max32(r.H+int32(delta), minH)
			if w.MaxH > 0 && newH > w.MaxH {
				newH = w.MaxH
			}
			r.Y -= (newH - r.H) / 2
			r.H = newH
		}
		w.FloatRect = r
		m.markChanged()
		return "", nil
	}

	if len(args) == 0 {
		return "", cmdErrf(resizeUsage)
	}
	mode := args[0]
	var dim string
	var amountArgs []string
	switch mode {
	case "shrink", "grow":
		if len(args) < 3 {
			return "", cmdErrf(resizeUsage)
		}
		dim = args[1]
		if dim != "width" && dim != "height" {
			return "", cmdErrf(resizeUsage)
		}
		amountArgs = args[2:]
	case "left", "right", "up", "down":
		amountArgs = args[1:]
	default:
		return "", cmdErrf(resizeUsage)
	}
	amount, unit, ok := parseResizeAmount(amountArgs)
	if !ok {
		return "", cmdErrf(resizeUsage)
	}
	w := m.FocusedWindow()
	if w == nil || w.FullscreenOn != 0 {
		return "", nil
	}
	if m.isEffectivelyFloating(w) {
		m.ensureFloatRect(w)
		m.resizeFloating(w, mode, dim, amount, unit)
		return "", nil
	}
	ws := m.Workspaces[w.Workspace]
	if ws == nil || isOverlapLayout(ws.Layout) {
		return "", nil
	}
	m.resizeTiled(ws, w, mode, dim, amount, unit)
	return "", nil
}

func clampFloatSize(v, minV, maxV int32) int32 {
	if v < minV {
		v = minV
	}
	if maxV > 0 && v > maxV {
		v = maxV
	}
	return v
}

func (m *Model) resizeFloating(w *Window, mode, dim string, amount int32, unit ResizeUnit) {
	old := w.FloatRect
	if mode == "shrink" || mode == "grow" {
		sign := 1.0
		if mode == "shrink" {
			sign = -1.0
		}
		base := float64(amount) * sign
		if dim == "width" {
			var delta int32
			if unit == ResizePpt {
				delta = int32(math.Round(float64(old.W) * base / 100.0))
			} else {
				delta = int32(base)
			}
			minW := int32(minResizeW)
			if w.MinW > 0 {
				minW = w.MinW
			}
			newW := clampFloatSize(old.W+delta, minW, w.MaxW)
			r := old
			r.X -= (newW - old.W) / 2
			r.W = newW
			if r != old {
				w.FloatRect = r
				m.markChanged()
			}
		} else {
			var delta int32
			if unit == ResizePpt {
				delta = int32(math.Round(float64(old.H) * base / 100.0))
			} else {
				delta = int32(base)
			}
			minH := int32(minResizeH)
			if w.MinH > 0 {
				minH = w.MinH
			}
			newH := clampFloatSize(old.H+delta, minH, w.MaxH)
			r := old
			r.Y -= (newH - old.H) / 2
			r.H = newH
			if r != old {
				w.FloatRect = r
				m.markChanged()
			}
		}
		return
	}
	horizontal := mode == "left" || mode == "right"
	var delta int32
	if unit == ResizePpt {
		dimSize := old.H
		if horizontal {
			dimSize = old.W
		}
		delta = int32(math.Round(float64(dimSize) * float64(amount) / 100.0))
	} else {
		delta = amount
	}
	r := old
	if horizontal {
		minW := int32(minResizeW)
		if w.MinW > 0 {
			minW = w.MinW
		}
		newW := clampFloatSize(old.W+delta, minW, w.MaxW)
		switch mode {
		case "right":
			r.W = newW
		case "left":
			r.X = old.X + old.W - newW
			r.W = newW
		}
	} else {
		minH := int32(minResizeH)
		if w.MinH > 0 {
			minH = w.MinH
		}
		newH := clampFloatSize(old.H+delta, minH, w.MaxH)
		switch mode {
		case "down":
			r.H = newH
		case "up":
			r.Y = old.Y + old.H - newH
			r.H = newH
		}
	}
	if r != old {
		w.FloatRect = r
		m.markChanged()
	}
}

// findAncestorWithAxis walks from target's parent upward and returns the
// nearest container with the requested axis and at least two children,
// along with the index of the child of p that contains target.
func findAncestorWithAxis(root, target *Node, axis SplitAxis) (*Node, int) {
	if root == nil || target == nil {
		return nil, -1
	}
	_, ancestors := findNodeByID(root, target.ID)
	for k := len(ancestors) - 1; k >= 0; k-- {
		p := ancestors[k]
		if p == nil || p.Window != 0 || p.Axis != axis || len(p.Children) < 2 {
			continue
		}
		child := target
		if k+1 < len(ancestors) {
			child = ancestors[k+1]
		}
		for i, c := range p.Children {
			if c == child {
				return p, i
			}
		}
	}
	return nil, -1
}

func (m *Model) resizeTiled(ws *Workspace, w *Window, mode, dim string, amount int32, unit ResizeUnit) {
	var axis SplitAxis
	preferPrev := false
	sign := 1.0
	switch mode {
	case "grow", "shrink":
		if dim == "width" {
			axis = AxisHorizontal
		} else {
			axis = AxisVertical
		}
		preferPrev = false
		if mode == "shrink" {
			sign = -1.0
		}
	case "left", "up":
		axis, _ = dirAxis(mode)
		preferPrev = true
	case "right", "down":
		axis, _ = dirAxis(mode)
		preferPrev = false
	default:
		return
	}
	var target *Node
	if ws.FocusContainer != 0 {
		if n := findNodeByIDNode(ws.Root, ws.FocusContainer); n != nil && n.Window == 0 {
			target = n
		}
	}
	if target == nil {
		target = findLeafNode(ws.Root, w.ID)
	}
	if target == nil {
		return
	}
	p, i := findAncestorWithAxis(ws.Root, target, axis)
	if p == nil {
		return
	}
	n := len(p.Children)
	j := -1
	if preferPrev {
		if i-1 >= 0 {
			j = i - 1
		} else if i+1 < n {
			j = i + 1
		}
	} else {
		if i+1 < n {
			j = i + 1
		} else if i-1 >= 0 {
			j = i - 1
		}
	}
	if j < 0 || j == i || len(p.Weights) != n {
		return
	}
	wi, wj := p.Weights[i], p.Weights[j]
	var delta float64
	if unit == ResizePpt {
		delta = float64(amount) / 100.0 * sign
	} else {
		skip := m.fullscreenSkip(ws)
		avail, ok := m.tiledContainerAvail(ws, p, axis, skip)
		if !ok {
			return
		}
		delta = float64(amount) / avail * sign
	}
	minW := minWeight(n)
	maxWj := wi + wj - minW
	if maxWj < minW {
		return
	}
	newWj := wj - delta
	if newWj < minW {
		newWj = minW
	}
	if newWj > maxWj {
		newWj = maxWj
	}
	newWi := wi + wj - newWj
	if newWi < minW {
		newWi = minW
	}
	if math.Abs(newWi-wi) < 1e-12 && math.Abs(newWj-wj) < 1e-12 {
		return
	}
	p.Weights[i] = newWi
	p.Weights[j] = newWj
	normalizeWeightsMin(p.Weights)
	m.markChanged()
}

// fullscreenSkip returns the set of tiled leaves in ws that are fullscreen
// and therefore excluded from tiled layout geometry.
func (m *Model) fullscreenSkip(ws *Workspace) map[WindowID]bool {
	if ws == nil {
		return nil
	}
	var skip map[WindowID]bool
	for _, id := range ws.TiledLeaves() {
		if ww := m.Windows[id]; ww != nil && ww.FullscreenOn != 0 {
			if skip == nil {
				skip = make(map[WindowID]bool)
			}
			skip[id] = true
		}
	}
	return skip
}

// tiledContainerAvail returns the pixel size available to the children of
// container p along axis, excluding inner gaps, using the same tree layout
// geometry as Arrange. It returns false when the container has no active
// geometry or no space. The tree is only read.
func (m *Model) tiledContainerAvail(ws *Workspace, p *Node, axis SplitAxis, skip map[WindowID]bool) (float64, bool) {
	if ws == nil || p == nil {
		return 0, false
	}
	area := m.outputAreaForWorkspace(ws.Name)
	params := ws.Params.Clamp()
	rects := ComputeTreeLayout(ws.Root, area, params, skip)
	rectP, ok := nodeRectFromLeaves(p, rects)
	if !ok {
		return 0, false
	}
	activeChildren := 0
	for _, c := range p.Children {
		if nodeHasActiveLeaf(c, skip) {
			activeChildren++
		}
	}
	if activeChildren < 1 {
		return 0, false
	}
	axisSize := rectP.W
	if axis == AxisVertical {
		axisSize = rectP.H
	}
	gapCount := activeChildren - 1
	if gapCount < 0 {
		gapCount = 0
	}
	avail := int64(axisSize) - int64(params.InnerGap)*int64(gapCount)
	if avail <= 0 {
		return 0, false
	}
	return float64(avail), true
}
