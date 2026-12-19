package core

import "strconv"

const scrollUsage = "usage: scroll center|focus|reset|offset <px>|left|right"

// scrollMetricsForWorkspace derives the scroll column geometry of ws on its
// output. It returns false when the workspace has no tiled columns.
func (m *Model) scrollMetricsForWorkspace(ws *Workspace) (scrollMetrics, []WindowID, bool) {
	if ws == nil {
		return scrollMetrics{}, nil, false
	}
	area := m.outputAreaForWorkspace(ws.Name)
	active, _ := m.activeTiledWindows(ws)
	if area.W <= 0 || len(active) == 0 {
		return scrollMetrics{}, active, false
	}
	return scrollLayoutMetrics(area, len(active), ws.Params), active, true
}

// scrollRevealFocus persists the viewport offset that keeps the focused tiled
// column of ws fully visible in the scroll layout. Offsets are clamped to the
// strip bounds, so the stored value is always normalized.
func (m *Model) scrollRevealFocus(ws *Workspace) {
	if ws == nil || ws.Layout != LayoutScroll {
		return
	}
	s, active, ok := m.scrollMetricsForWorkspace(ws)
	if !ok {
		return
	}
	idx := indexOf(active, ws.Focus)
	if idx < 0 {
		// Floating focus (or no focus): just normalize the stored offset.
		if off := s.clampOffset(ws.ScrollOffset); off != ws.ScrollOffset {
			ws.ScrollOffset = off
			m.markChanged()
		}
		return
	}
	if off := s.offsetForVisible(idx, ws.ScrollOffset); off != ws.ScrollOffset {
		ws.ScrollOffset = off
		m.markChanged()
	}
}

// scrollFocus moves focus to the previous/next tiled column of ws and adjusts
// the viewport so the new column is visible.
func (m *Model) scrollFocus(ws *Workspace, dir string) bool {
	if ws == nil || ws.Layout != LayoutScroll {
		return false
	}
	active, _ := m.activeTiledWindows(ws)
	if len(active) == 0 {
		return false
	}
	idx := indexOf(active, ws.Focus)
	if idx < 0 {
		// Focus was floating/empty: enter the strip at the first column.
		idx = 0
	}
	next := idx
	switch dir {
	case "left":
		next = idx - 1
	case "right":
		next = idx + 1
	default:
		return false
	}
	if next < 0 || next >= len(active) || next == idx {
		return false
	}
	m.setFocus(ws, active[next])
	m.scrollRevealFocus(ws)
	m.markChanged()
	return true
}

// resizeScrollColumn adjusts the scroll column width (LayoutParams.MainRatio)
// by the resize amount. Columns have uniform width, so resizing any tiled
// window resizes the whole strip. Height/vertical resizes are a no-op.
func (m *Model) resizeScrollColumn(ws *Workspace, mode, dim string, amount int32, unit ResizeUnit) {
	if ws == nil || ws.Layout != LayoutScroll {
		return
	}
	if dim == "height" || mode == "up" || mode == "down" {
		return
	}
	area := m.outputAreaForWorkspace(ws.Name)
	if area.W <= 0 {
		return
	}
	delta := float64(amount)
	switch mode {
	case "shrink":
		delta = -delta
	case "grow", "left", "right":
		// A positive directional amount expands toward that edge, which in
		// the scroll layout widens the column.
	default:
		return
	}
	var dRatio float64
	if unit == ResizePpt {
		dRatio = delta / 100
	} else {
		dRatio = delta / float64(area.W)
	}
	ratio := ws.Params.MainRatio + dRatio
	if ratio < MinMainRatio {
		ratio = MinMainRatio
	}
	if ratio > MaxMainRatio {
		ratio = MaxMainRatio
	}
	if ratio == ws.Params.MainRatio {
		return
	}
	ws.Params.MainRatio = ratio
	m.scrollRevealFocus(ws)
	m.markChanged()
}

// cmdScroll drives the viewport of the scroll layout on the focused
// workspace: reveal/center the focused column, reset it, set an absolute
// offset, or move focus between columns.
func cmdScroll(m *Model, args []string) (string, error) {
	if len(args) == 0 {
		return "", cmdErrf(scrollUsage)
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", cmdErrf("no focused workspace")
	}
	if ws.Layout != LayoutScroll {
		return "", cmdErrf("scroll: focused workspace layout is %q, not scroll", ws.Layout)
	}
	s, active, ok := m.scrollMetricsForWorkspace(ws)
	if !ok {
		return "", nil
	}
	idx := indexOf(active, ws.Focus)
	switch args[0] {
	case "center":
		if idx < 0 {
			return "", nil
		}
		ws.ScrollOffset = s.offsetForCenter(idx)
	case "focus":
		if idx < 0 {
			return "", nil
		}
		ws.ScrollOffset = s.offsetForVisible(idx, ws.ScrollOffset)
	case "reset":
		ws.ScrollOffset = 0
	case "offset":
		if len(args) != 2 {
			return "", cmdErrf(scrollUsage)
		}
		n, err := strconv.ParseInt(args[1], 10, 32)
		if err != nil {
			return "", cmdErrf("invalid scroll offset %q", args[1])
		}
		ws.ScrollOffset = s.clampOffset(int32(n))
	case "left", "right":
		if m.scrollFocus(ws, args[0]) {
			return "", nil
		}
		return "", nil
	default:
		return "", cmdErrf(scrollUsage)
	}
	m.scrollRevealFocus(ws)
	m.markChanged()
	return "", nil
}
