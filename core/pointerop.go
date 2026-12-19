package core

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
}

// minimum window dimensions during an interactive resize when the client
// expresses no preference.
const (
	minResizeW = 50
	minResizeH = 50
)

// StartPointerOp begins an interactive move or resize of the given window.
// A tiled window is made floating first (keeping its current geometry) so
// it can be dragged freely. Returns false if the window does not exist or
// an op is already in progress.
func (m *Model) StartPointerOp(id WindowID, action PointerAction) bool {
	if m.op != nil {
		return false
	}
	w, ok := m.Windows[id]
	if !ok || w.FullscreenOn != 0 {
		return false
	}
	if action != PointerActionMove && action != PointerActionResize {
		return false
	}
	origWorkspace := w.Workspace
	wasFloating := w.Floating
	wasTreeLeaf := false
	if ws := m.Workspaces[w.Workspace]; ws != nil {
		if leaf, _ := findLeaf(ws.Root, id); leaf != nil {
			wasTreeLeaf = true
		}
	}
	origOutput := m.workspaceVisibleOn(w.Workspace)
	if origOutput == 0 {
		origOutput = m.FocusedOutput
	}
	if w.Floating || isFloatingLayout(m.Workspaces[w.Workspace]) {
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
		window:        id,
		action:        action,
		start:         w.FloatRect,
		origWorkspace: origWorkspace,
		origOutput:    origOutput,
		wasTreeLeaf:   wasTreeLeaf,
		wasFloating:   wasFloating,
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
	var r Rect
	switch m.op.action {
	case PointerActionMove:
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
func (m *Model) EndPointerOp() {
	if m.op == nil {
		return
	}
	op := m.op
	m.op = nil
	if op.action == PointerActionMove {
		if w, ok := m.Windows[op.window]; ok {
			m.relocateAfterPointerMove(w, op)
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
	if op.wasTreeLeaf && !op.wasFloating {
		if w.Floating {
			m.setFloating(w, false)
		}
		if ws := m.Workspaces[name]; isFloatingLayout(ws) {
			w.FloatRect = clampRectToArea(w.FloatRect, out.Usable())
		}
	} else if w.Floating {
		w.FloatRect = clampRectToArea(w.FloatRect, out.Usable())
	}
	m.focusWindow(w)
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
