package core

// Placement is the complete desired state of a single window.
type Placement struct {
	// Rect is the desired geometry. For tiled windows this is the slot
	// computed by the layout; for floating windows it is the float rect;
	// for fullscreen windows it is the output rect (informational only —
	// the compositor positions fullscreen windows itself).
	Rect Rect
	// Visible is false for windows on hidden workspaces.
	Visible bool
	// Tiled is the set of edges adjacent to other tiled windows or the
	// output edge, passed to river_window_v1.set_tiled so clients can
	// adapt their decorations. Zero for floating windows.
	Tiled Edges
	// Fullscreen is the output the window should be fullscreen on, or 0.
	Fullscreen OutputID
	// Focused is true for the single window that should have keyboard
	// focus.
	Focused bool
	// Border describes the compositor-drawn border for this window.
	Border Border
}

// Edges is a bitfield of window edges, matching river_window_v1.edges.
type Edges uint32

const (
	EdgeTop    Edges = 1
	EdgeBottom Edges = 2
	EdgeLeft   Edges = 4
	EdgeRight  Edges = 8
	EdgeAll          = EdgeTop | EdgeBottom | EdgeLeft | EdgeRight
)

// Border describes a compositor-drawn border.
type Border struct {
	Width int32
	Color uint32 // 0xRRGGBBAA
}

// Arrangement is the complete desired state of the world: where every window
// goes, in what stacking order, and which one has focus. The bridge
// translates an Arrangement into protocol requests; tests assert on it
// directly.
type Arrangement struct {
	// Placements has an entry for every live window.
	Placements map[WindowID]Placement
	// Order is the desired render order, bottom to top. Only visible
	// windows appear in Order.
	Order []WindowID
	// Focus is the window that should have keyboard focus, or 0 to clear
	// focus.
	Focus WindowID
}

// Arrange computes the desired state of every window from the current model.
// It is deterministic and has no side effects.
func (m *Model) Arrange() Arrangement {
	arr := Arrangement{
		Placements: make(map[WindowID]Placement, len(m.Windows)),
	}

	// Default: every window is invisible until proven otherwise. Windows on
	// hidden workspaces keep their last geometry but are not shown.
	for id := range m.Windows {
		arr.Placements[id] = Placement{Visible: false}
	}

	// Stacking order is built up in layers, bottom to top:
	//   tiled windows of every visible workspace,
	//   then floating windows,
	//   then fullscreen windows.
	var tiledOrder, floatOrder, fullscreenOrder []WindowID

	for _, outID := range m.outputOrder {
		out := m.Outputs[outID]
		ws, ok := m.Workspaces[out.Workspace]
		if !ok {
			continue
		}

		tiled, floating, fullscreen := partition(m, ws)
		focusedID := ws.Focus

		// Split tiled windows into those that participate in the tiling
		// layout and fullscreen tiled leaves, which are skipped by the
		// layout and rendered in the fullscreen layer.
		activeTiled := make([]WindowID, 0, len(tiled))
		var skip map[WindowID]bool
		for _, id := range tiled {
			w := m.Windows[id]
			if w == nil {
				continue
			}
			if w.FullscreenOn != 0 {
				if skip == nil {
					skip = make(map[WindowID]bool)
				}
				skip[id] = true
				continue
			}
			activeTiled = append(activeTiled, id)
		}

		// Lay out the tiled windows within the usable area (the output
		// minus any layer shell exclusive zones).
		usable := out.Usable()
		var floatLayer []WindowID
		if isFloatingLayout(ws) {
			// The floating layout keeps tree leaves in the tree but renders
			// them in the floating layer: each window uses its FloatRect if
			// set, otherwise a deterministic cascade rect. Nothing is
			// mutated here so Arrange stays pure.
			for idx, id := range activeTiled {
				w := m.Windows[id]
				if w == nil {
					continue
				}
				r := w.FloatRect
				if r.Empty() {
					r = floatingCascadeRect(usable, idx)
				} else {
					r = clampRectToArea(r, usable)
				}
				p := arr.Placements[id]
				p.Visible = true
				p.Rect = r
				p.Tiled = 0
				p.Border = m.borderFor(ws, id)
				arr.Placements[id] = p
				floatLayer = append(floatLayer, id)
			}
		} else {
			var rects map[WindowID]Rect
			switch {
			case isOverlapLayout(ws.Layout):
				all := ComputeLayout(LayoutMonocle, usable, len(activeTiled), ws.Params)
				rects = make(map[WindowID]Rect, len(activeTiled))
				for i, id := range activeTiled {
					if i < len(all) {
						rects[id] = all[i]
					}
				}
			case ws.Layout == LayoutTile || ws.Layout == LayoutFibonacci || ws.Layout == LayoutColumns:
				all := ComputeLayout(ws.Layout, usable, len(activeTiled), ws.Params)
				rects = make(map[WindowID]Rect, len(activeTiled))
				for i, id := range activeTiled {
					if i < len(all) {
						rects[id] = all[i]
					}
				}
			default:
				// Layouts driven by the tiling tree (splith/splitv and any
				// unknown/new layout default to the tree).
				rects = ComputeTreeLayout(ws.Root, usable, ws.Params, skip)
			}
			slots := make([]Rect, 0, len(activeTiled))
			for _, id := range activeTiled {
				if r, ok := rects[id]; ok {
					slots = append(slots, r)
				}
			}
			smartBorderless := m.Borders.SmartBorders && len(activeTiled) == 1 && len(fullscreen) == 0
			// The compositor draws borders outside the window's content
			// rectangle, so each window's content must be inset by the border
			// width within its slot or the outermost borders land outside the
			// usable area (off screen, or hidden under a bar's exclusive
			// zone).
			borderInset := m.Borders.Width
			if smartBorderless {
				borderInset = 0
			}
			laidOut := make([]WindowID, 0, len(activeTiled))
			for _, id := range activeTiled {
				r, ok := rects[id]
				if !ok {
					continue
				}
				p := arr.Placements[id]
				p.Visible = true
				p.Tiled = tiledEdges(r, slots, usable)
				p.Rect = insetForBorder(r, borderInset)
				if !smartBorderless {
					p.Border = m.borderFor(ws, id)
				}
				arr.Placements[id] = p
				laidOut = append(laidOut, id)
			}
			// Render order within the tiled group is pre-order with the
			// focused window raised to the top, so it is visible in layouts
			// where windows overlap (monocle/stacking/tabbed).
			tiledOrder = appendRaised(tiledOrder, laidOut, focusedID)
		}

		for _, id := range floating {
			w := m.Windows[id]
			p := arr.Placements[id]
			p.Visible = true
			p.Rect = w.FloatRect
			p.Border = m.borderFor(ws, id)
			arr.Placements[id] = p
			floatLayer = append(floatLayer, id)
		}
		// The focused floating window likewise renders above its floating
		// siblings (including floating-layout tree leaves).
		floatOrder = appendRaised(floatOrder, floatLayer, focusedID)

		for _, id := range fullscreen {
			w := m.Windows[id]
			p := arr.Placements[id]
			p.Visible = true
			p.Rect = out.Rect
			p.Fullscreen = w.FullscreenOn
			arr.Placements[id] = p
			fullscreenOrder = append(fullscreenOrder, id)
		}
	}

	arr.Order = append(arr.Order, tiledOrder...)
	arr.Order = append(arr.Order, floatOrder...)
	arr.Order = append(arr.Order, fullscreenOrder...)

	if fw := m.FocusedWindow(); fw != nil {
		arr.Focus = fw.ID
		p := arr.Placements[fw.ID]
		p.Focused = true
		arr.Placements[fw.ID] = p
	}

	return arr
}

// partition splits a workspace's windows into tiled, floating, and
// fullscreen groups, preserving deterministic order within each group.
// tiled contains all tree leaves in pre-order, including fullscreen tiled
// leaves; floating contains ws.Floating without fullscreen windows;
// fullscreen contains every fullscreen window (tiled or floating).
func partition(m *Model, ws *Workspace) (tiled, floating, fullscreen []WindowID) {
	for _, id := range ws.TiledLeaves() {
		w := m.Windows[id]
		if w == nil {
			continue
		}
		tiled = append(tiled, id)
		if w.FullscreenOn != 0 {
			fullscreen = append(fullscreen, id)
		}
	}
	for _, id := range ws.Floating {
		w := m.Windows[id]
		if w == nil {
			continue
		}
		if w.FullscreenOn != 0 {
			fullscreen = append(fullscreen, id)
		} else {
			floating = append(floating, id)
		}
	}
	return tiled, floating, fullscreen
}

// borderFor returns the border for the given window of ws.
func (m *Model) borderFor(ws *Workspace, id WindowID) Border {
	color := m.Borders.UnfocusedColor
	if id != 0 && id == ws.Focus && m.workspaceVisibleOn(ws.Name) == m.FocusedOutput {
		color = m.Borders.FocusedColor
	}
	return Border{Width: m.Borders.Width, Color: color}
}

// tiledEdges computes which edges of rect are adjacent to either another
// tiled window or the output boundary. River forwards this to clients so
// they can square off their corners and drop shadows on shared edges.
func tiledEdges(rect Rect, all []Rect, output Rect) Edges {
	var e Edges
	if rect.Y == output.Y || anyAdjacent(all, rect, EdgeTop) {
		e |= EdgeTop
	}
	if rect.Y+rect.H == output.Y+output.H || anyAdjacent(all, rect, EdgeBottom) {
		e |= EdgeBottom
	}
	if rect.X == output.X || anyAdjacent(all, rect, EdgeLeft) {
		e |= EdgeLeft
	}
	if rect.X+rect.W == output.X+output.W || anyAdjacent(all, rect, EdgeRight) {
		e |= EdgeRight
	}
	return e
}

// anyAdjacent reports whether any rect in all (other than r itself) touches
// r on the given edge.
func anyAdjacent(all []Rect, r Rect, edge Edges) bool {
	for _, o := range all {
		if o == r {
			continue
		}
		switch edge {
		case EdgeTop:
			if o.Y+o.H <= r.Y && spansOverlap(o.X, o.W, r.X, r.W) {
				return true
			}
		case EdgeBottom:
			if o.Y >= r.Y+r.H && spansOverlap(o.X, o.W, r.X, r.W) {
				return true
			}
		case EdgeLeft:
			if o.X+o.W <= r.X && spansOverlap(o.Y, o.H, r.Y, r.H) {
				return true
			}
		case EdgeRight:
			if o.X >= r.X+r.W && spansOverlap(o.Y, o.H, r.Y, r.H) {
				return true
			}
		}
	}
	return false
}

func spansOverlap(a, alen, b, blen int32) bool {
	return a < b+blen && b < a+alen
}

// insetForBorder shrinks a tile slot by the border width on every edge so
// the compositor-drawn border (which extends outward from the content
// rectangle) fits within the slot. Slots too small to inset are left
// unchanged rather than collapsing to nothing.
func insetForBorder(slot Rect, width int32) Rect {
	if width <= 0 || slot.W <= 2*width || slot.H <= 2*width {
		return slot
	}
	return slot.Inset(width)
}

// raiseToTop returns ids with the given id moved to the end (the top of the
// rendering order), or ids unchanged if id is not present. The input slice
// is not modified.
func raiseToTop(ids []WindowID, id WindowID) []WindowID {
	i := indexOf(ids, id)
	if i < 0 || i == len(ids)-1 {
		return ids
	}
	out := make([]WindowID, 0, len(ids))
	out = append(out, ids[:i]...)
	out = append(out, ids[i+1:]...)
	out = append(out, id)
	return out
}

// appendRaised appends ids to dst with id moved to the end (the top of the
// render order) without allocating an intermediate slice.
func appendRaised(dst, ids []WindowID, id WindowID) []WindowID {
	i := indexOf(ids, id)
	if i < 0 || i == len(ids)-1 {
		return append(dst, ids...)
	}
	dst = append(dst, ids[:i]...)
	dst = append(dst, ids[i+1:]...)
	return append(dst, id)
}

func indexOf(ids []WindowID, id WindowID) int {
	for i, x := range ids {
		if x == id {
			return i
		}
	}
	return -1
}
