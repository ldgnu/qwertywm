package core

import "math"

// pointerOp tracks an in-progress interactive move or resize driven by
// river_seat_v1.op_delta events.
type pointerOp struct {
	window WindowID
	action PointerAction
	// start is the window's float rect when the op began; deltas are
	// applied relative to it so the op is stateless with respect to event
	// coalescing (op_delta carries the total delta since the op started).
	start Rect
	// The fields below record the context the window had when the op began
	// so EndPointerOp can relocate a window dropped on another output.
	origWorkspace string
	origOutput    OutputID
	// wasTreeLeaf reports whether the window was a leaf of its workspace's
	// tiling tree before StartPointerOp mutated it.
	wasTreeLeaf bool
	// wasFloating reports whether the window was in its workspace's
	// floating list (Window.Floating) before the op began.
	wasFloating bool
	// origFloatingLayout reports whether the window's workspace used the
	// floating layout before the op began. Such leaves behave like floating
	// windows but keep their tree leaf.
	origFloatingLayout bool
	// tiledResize snapshots the tiling-tree weights relevant to a tiled
	// window resize (nil for floating moves/resizes).
	tiledResize *pointerResizeSnapshot
}

// pointerResizeAxis records one container whose weights a tiled pointer
// resize adjusts along a single axis.
type pointerResizeAxis struct {
	node    *Node
	i, j    int // focused child and its weight donor
	avail   float64
	weights []float64 // initial weights of node
}

// pointerResizeSnapshot captures the initial weights and geometry of the
// horizontal and vertical ancestors that a tiled pointer resize adjusts.
type pointerResizeSnapshot struct {
	horizontal pointerResizeAxis
	vertical   pointerResizeAxis
}

// minimum window dimensions during an interactive resize when the client
// expresses no preference.
const (
	minResizeW = 50
	minResizeH = 50
)

// StartPointerOp begins an interactive move, float-move, or resize of the
// given window. A tiled window is made floating first (keeping its current
// geometry) for a move/float-move so it can be dragged freely; a tiled
// resize instead snapshots the split weights and never floats the window.
// Returns false if the window does not exist or an op is already in progress.
func (m *Model) StartPointerOp(id WindowID, action PointerAction) bool {
	if m.op != nil {
		return false
	}
	w, ok := m.Windows[id]
	if !ok || w.FullscreenOn != 0 {
		return false
	}
	if action != PointerActionMove && action != PointerActionFloatMove && action != PointerActionResize {
		return false
	}
	origWorkspace := w.Workspace
	wasFloating := w.Floating
	origFloatingLayout := isFloatingLayout(m.Workspaces[origWorkspace])
	wasTreeLeaf := false
	if ws := m.Workspaces[w.Workspace]; ws != nil {
		if leaf := findLeafNode(ws.Root, id); leaf != nil {
			wasTreeLeaf = true
		}
	}
	origOutput := m.workspaceVisibleOn(w.Workspace)
	if origOutput == 0 {
		origOutput = m.FocusedOutput
	}
	var tiledResize *pointerResizeSnapshot
	if action == PointerActionResize && !w.Floating && !origFloatingLayout {
		// A tiled resize adjusts the split weights in the tiling tree; it
		// must never float the window. Capture the initial weights and
		// available pixel geometry so each cumulative pointer delta can be
		// applied from the op's starting state. Tree layouts (splith/splitv
		// and nested splits) reflect the change immediately; legacy/overlap
		// layouts that ignore weights in rendering still keep the window
		// tiled and preserve valid weights for later layout switches.
		tiledResize = m.newPointerResizeSnapshot(m.Workspaces[origWorkspace], id)
	} else if w.Floating || origFloatingLayout {
		// A window in the floating layout behaves like a floating window
		// but keeps its leaf in the tiling tree.
		if !m.ensureFloatRect(w) {
			return false
		}
	} else if !w.Floating {
		// Adopt the window's current tiled geometry as its float rect so
		// the transition to floating is visually seamless.
		arr := m.Arrange()
		if p, ok := arr.Placements[id]; ok && !p.Rect.Empty() {
			w.FloatRect = p.Rect
		}
		m.setFloating(w, true)
	}
	m.focusWindow(w)
	m.op = &pointerOp{
		window:             id,
		action:             action,
		start:              w.FloatRect,
		origWorkspace:      origWorkspace,
		origOutput:         origOutput,
		wasTreeLeaf:        wasTreeLeaf,
		wasFloating:        wasFloating,
		origFloatingLayout: origFloatingLayout,
		tiledResize:        tiledResize,
	}
	m.markChanged()
	return true
}

// PointerOpInProgress reports whether an interactive op is active.
func (m *Model) PointerOpInProgress() bool { return m.op != nil }

// PointerOpDelta applies the cumulative pointer motion since the op
// started.
func (m *Model) PointerOpDelta(dx, dy int32) {
	if m.op == nil {
		return
	}
	w, ok := m.Windows[m.op.window]
	if !ok {
		m.op = nil
		return
	}
	if m.op.action == PointerActionResize && m.op.tiledResize != nil {
		if m.applyTiledResize(m.op.tiledResize, dx, dy) {
			m.markChanged()
		}
		return
	}
	var r Rect
	switch m.op.action {
	case PointerActionMove, PointerActionFloatMove:
		r = Rect{X: m.op.start.X + dx, Y: m.op.start.Y + dy, W: m.op.start.W, H: m.op.start.H}
	case PointerActionResize:
		minW, minH := int32(minResizeW), int32(minResizeH)
		if w.MinW > 0 {
			minW = w.MinW
		}
		if w.MinH > 0 {
			minH = w.MinH
		}
		r = Rect{
			X: m.op.start.X,
			Y: m.op.start.Y,
			W: max32(m.op.start.W+dx, minW),
			H: max32(m.op.start.H+dy, minH),
		}
		if w.MaxW > 0 && r.W > w.MaxW {
			r.W = w.MaxW
		}
		if w.MaxH > 0 && r.H > w.MaxH {
			r.H = w.MaxH
		}
	}
	if r != w.FloatRect {
		w.FloatRect = r
		m.markChanged()
	}
}

// EndPointerOp finishes the interactive op, if any. A move that ends on a
// different output relocates the window to the workspace currently shown on
// that output: windows that were tiled leaves return to the destination
// workspace's tiling tree (or floating-layout leaves), while floating windows
// stay floating with their rect clamped to the destination's usable area.
// A move of a tiled window that ends on the same output reinserts it into
// the workspace's tiling tree next to the window it was dropped over (or at
// the deterministic insertion point when dropped over no tiled window).
// float-move always leaves a floated window floating, including across
// outputs where its rect is clamped to the destination output.
func (m *Model) EndPointerOp() {
	if m.op == nil {
		return
	}
	op := m.op
	m.op = nil
	switch op.action {
	case PointerActionMove, PointerActionFloatMove:
		if w, ok := m.Windows[op.window]; ok {
			tiledNormal := op.wasTreeLeaf && !op.wasFloating && !op.origFloatingLayout
			if op.action == PointerActionMove && tiledNormal {
				dest := m.outputAtRect(w.FloatRect)
				if dest != 0 && dest != op.origOutput {
					m.relocateAfterPointerMove(w, op)
				} else {
					m.retileAfterPointerMove(w)
				}
			} else {
				m.relocateAfterPointerMove(w, op)
			}
		}
	}
	m.markChanged()
}

// relocateAfterPointerMove moves w to the workspace visible on the output
// where its final float rect landed when that differs from the output it
// started on.
func (m *Model) relocateAfterPointerMove(w *Window, op *pointerOp) {
	dest := m.outputAtRect(w.FloatRect)
	if dest == 0 || dest == op.origOutput {
		return
	}
	out, ok := m.Outputs[dest]
	if !ok || out.Workspace == "" {
		return
	}
	name := out.Workspace
	if w.Workspace != name {
		m.MoveWindowToWorkspace(w, name)
	}
	tiledNormal := op.wasTreeLeaf && !op.wasFloating && !op.origFloatingLayout
	switch {
	case tiledNormal && op.action == PointerActionMove:
		// A tiled window moved to another output is reinserted tiled in the
		// destination workspace's tree.
		if w.Floating {
			m.setFloating(w, false)
		}
		if ws := m.Workspaces[name]; isFloatingLayout(ws) {
			w.FloatRect = clampRectToArea(w.FloatRect, out.Usable())
		}
	case tiledNormal:
		// float-move: the window was deliberately floated for a free drag
		// and stays floating on the destination output.
		if w.Floating || isFloatingLayout(m.Workspaces[name]) {
			w.FloatRect = clampRectToArea(w.FloatRect, out.Usable())
		}
	case op.wasTreeLeaf && !op.wasFloating:
		// A floating-layout leaf keeps its tree leaf.
		if w.Floating {
			m.setFloating(w, false)
		}
		if ws := m.Workspaces[name]; isFloatingLayout(ws) {
			w.FloatRect = clampRectToArea(w.FloatRect, out.Usable())
		}
	case w.Floating:
		w.FloatRect = clampRectToArea(w.FloatRect, out.Usable())
	}
	m.focusWindow(w)
}

// retileAfterPointerMove returns a dragged tiled window to its workspace's
// tiling tree at the drop position. The window is inserted next to the tiled
// target under its final float rect (on the side of the target's center the
// drop is relative to), or at the normal deterministic insertion point when
// there is no target. Always leaves the window tiled (Floating=false).
func (m *Model) retileAfterPointerMove(w *Window) {
	ws := m.Workspaces[w.Workspace]
	if ws == nil {
		w.Floating = false
		return
	}
	arr := m.Arrange()
	drop := w.FloatRect
	targetID := m.dropTargetID(ws, arr, w.ID, drop)
	if targetID != 0 {
		if target := findLeafNode(ws.Root, targetID); target != nil {
			rect := arr.Placements[targetID].Rect
			tx, ty := drop.Center()
			cx, cy := rect.Center()
			dx := int64(tx) - int64(cx)
			dy := int64(ty) - int64(cy)
			axis := AxisHorizontal
			if abs64(dx) < abs64(dy) {
				axis = AxisVertical
			}
			before := false
			if axis == AxisHorizontal {
				before = dx < 0
			} else {
				before = dy < 0
			}
			moved := newLeaf(m.newNodeID(), w.ID)
			if newRoot, ok := insertMovedNextToTarget(ws.Root, target, moved, axis, before, m.newNodeID); ok {
				ws.Floating = removeWindowID(ws.Floating, w.ID)
				w.Floating = false
				ws.Root = newRoot
				m.pruneFocusHistory(ws)
				m.validateFocusContainer(ws)
				m.focusWindow(w)
				m.markChanged()
				return
			}
		}
	}
	// No drop target (empty space, gaps, or a one-window workspace):
	// reinsert at the deterministic insertion point, still tiled.
	m.setFloating(w, false)
	m.focusWindow(w)
	m.validateFocusContainer(ws)
}

// dropTargetID picks the tiled window under the drop rect, excluding self
// and fullscreen windows. A window whose rect contains the drop center wins;
// otherwise the largest overlapping intersection wins. Ties break by the
// lowest window ID so the choice is deterministic.
func (m *Model) dropTargetID(ws *Workspace, arr Arrangement, self WindowID, drop Rect) WindowID {
	if ws == nil || drop.Empty() {
		return 0
	}
	tx, ty := drop.Center()
	var best WindowID
	var bestCenter bool
	var bestArea int64
	for _, id := range ws.TiledLeaves() {
		if id == self {
			continue
		}
		cand := m.Windows[id]
		if cand == nil || cand.FullscreenOn != 0 {
			continue
		}
		p, ok := arr.Placements[id]
		if !ok || !p.Visible || p.Rect.Empty() {
			continue
		}
		inter := drop.Intersect(p.Rect)
		var area int64
		if !inter.Empty() {
			area = int64(inter.W) * int64(inter.H)
		}
		centerIn := p.Rect.Contains(tx, ty)
		if !centerIn && area == 0 {
			continue
		}
		better := false
		switch {
		case best == 0:
			better = true
		case centerIn && !bestCenter:
			better = true
		case centerIn == bestCenter && area > bestArea:
			better = true
		case centerIn == bestCenter && area == bestArea && id < best:
			better = true
		}
		if better {
			best = id
			bestCenter = centerIn
			bestArea = area
		}
	}
	return best
}

// newPointerResizeSnapshot captures the nearest horizontal and vertical
// ancestors of the leaf for window id, their child indices, initial
// weights and pixel available sizes.
func (m *Model) newPointerResizeSnapshot(ws *Workspace, id WindowID) *pointerResizeSnapshot {
	snap := &pointerResizeSnapshot{}
	if ws == nil || ws.Root == nil {
		return snap
	}
	leaf := findLeafNode(ws.Root, id)
	if leaf == nil {
		return snap
	}
	skip := m.fullscreenSkip(ws)
	for _, axis := range []SplitAxis{AxisHorizontal, AxisVertical} {
		p, i := findAncestorWithAxis(ws.Root, leaf, axis)
		if p == nil || i < 0 || i >= len(p.Children) || len(p.Weights) != len(p.Children) {
			continue
		}
		n := len(p.Children)
		j := -1
		if i+1 < n {
			j = i + 1
		} else if i-1 >= 0 {
			j = i - 1
		}
		if j < 0 || j == i {
			continue
		}
		avail, ok := m.tiledContainerAvail(ws, p, axis, skip)
		if !ok {
			continue
		}
		ax := pointerResizeAxis{
			node:    p,
			i:       i,
			j:       j,
			avail:   avail,
			weights: append([]float64(nil), p.Weights...),
		}
		if axis == AxisHorizontal {
			snap.horizontal = ax
		} else {
			snap.vertical = ax
		}
	}
	return snap
}

// applyTiledResize applies cumulative pointer deltas (dx, dy) to the
// snapshotted containers. Each axis restores its initial weights and maps
// the pixel delta to a weight delta over the container's available pixels.
// Positive dx/dy grows the focused child (taking weight from its neighbour:
// next sibling if present, otherwise previous); negative shrinks it. The
// result is clamped to minWeight and normalized.
func (m *Model) applyTiledResize(snap *pointerResizeSnapshot, dx, dy int32) bool {
	if snap == nil {
		return false
	}
	changed := applyTiledResizeAxis(snap.horizontal, dx)
	if applyTiledResizeAxis(snap.vertical, dy) {
		changed = true
	}
	return changed
}

func applyTiledResizeAxis(ax pointerResizeAxis, deltaPx int32) bool {
	p := ax.node
	if p == nil || ax.i < 0 || ax.j < 0 || ax.i >= len(p.Weights) || ax.j >= len(p.Weights) {
		return false
	}
	if len(ax.weights) != len(p.Weights) || ax.avail <= 0 {
		return false
	}
	orig := append([]float64(nil), p.Weights...)
	copy(p.Weights, ax.weights)
	wi, wj := p.Weights[ax.i], p.Weights[ax.j]
	minW := minWeight(len(p.Weights))
	maxWi := wi + wj - minW
	delta := float64(deltaPx) / ax.avail
	newWi := wi + delta
	newWj := wj - delta
	if newWi < minW {
		newWi = minW
		newWj = wi + wj - newWi
	}
	if newWi > maxWi {
		newWi = maxWi
		newWj = wi + wj - newWi
	}
	if newWj < minW {
		newWj = minW
		newWi = wi + wj - newWj
	}
	p.Weights[ax.i] = newWi
	p.Weights[ax.j] = newWj
	normalizeWeightsMin(p.Weights)
	for k := range p.Weights {
		if math.Abs(p.Weights[k]-orig[k]) > 1e-12 {
			return true
		}
	}
	return false
}

// outputAtRect returns the output with the largest intersection area with r.
// If r overlaps no output, it falls back to the output containing r's center.
// Returns 0 if neither finds a match.
func (m *Model) outputAtRect(r Rect) OutputID {
	var best OutputID
	var bestArea int64
	for _, id := range m.outputOrder {
		out := m.Outputs[id]
		if out == nil {
			continue
		}
		inter := r.Intersect(out.Rect)
		if inter.Empty() {
			continue
		}
		area := int64(inter.W) * int64(inter.H)
		if area > bestArea {
			bestArea = area
			best = id
		}
	}
	if best != 0 {
		return best
	}
	cx, cy := r.Center()
	for _, id := range m.outputOrder {
		if out := m.Outputs[id]; out != nil && out.Rect.Contains(cx, cy) {
			return id
		}
	}
	return 0
}

// PointerOpWindow returns the window being interactively manipulated, or 0.
func (m *Model) PointerOpWindow() WindowID {
	if m.op == nil {
		return 0
	}
	return m.op.window
}
