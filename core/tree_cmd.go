package core

// FloatMoveStep is the distance in pixels a floating window moves for the
// one-argument "move left|right|up|down" command.
const FloatMoveStep = 20

func dirAxis(dir string) (SplitAxis, bool) {
	switch dir {
	case "left", "right":
		return AxisHorizontal, true
	case "up", "down":
		return AxisVertical, true
	}
	return AxisNone, false
}

func oppositeAxis(a SplitAxis) SplitAxis {
	switch a {
	case AxisHorizontal:
		return AxisVertical
	case AxisVertical:
		return AxisHorizontal
	}
	return AxisHorizontal
}

func layoutForAxis(a SplitAxis) LayoutName {
	if a == AxisVertical {
		return LayoutSplitV
	}
	return LayoutSplith
}

// workspaceLayoutSlots computes the layout slots of ws without border inset,
// using the same layout dispatch as Arrange. Fullscreen tiled leaves are
// skipped (they are rendered in the fullscreen layer).
func (m *Model) workspaceLayoutSlots(ws *Workspace) map[WindowID]Rect {
	slots := make(map[WindowID]Rect)
	if ws == nil {
		return slots
	}
	area := m.outputAreaForWorkspace(ws.Name)
	active, skip := m.activeTiledWindows(ws)
	switch {
	case ws.Layout == LayoutFloating:
		for idx, id := range active {
			w := m.Windows[id]
			if w == nil {
				continue
			}
			if !w.FloatRect.Empty() {
				slots[id] = clampRectToArea(w.FloatRect, area)
			} else {
				slots[id] = floatingCascadeRect(area, idx)
			}
		}
	case isOverlapLayout(ws.Layout):
		all := ComputeLayout(LayoutMonocle, area, len(active), ws.Params)
		for i, id := range active {
			if i < len(all) {
				slots[id] = all[i]
			}
		}
	case ws.Layout == LayoutTile || ws.Layout == LayoutFibonacci || ws.Layout == LayoutColumns:
		all := ComputeLayout(ws.Layout, area, len(active), ws.Params)
		for i, id := range active {
			if i < len(all) {
				slots[id] = all[i]
			}
		}
	case ws.Layout == LayoutScroll:
		focusIdx := indexOf(active, ws.Focus)
		all, _ := arrangeScroll(area, len(active), ws.Params, ws.ScrollOffset, focusIdx)
		for i, id := range active {
			if i < len(all) {
				slots[id] = all[i]
			}
		}
	default:
		slots = ComputeTreeLayout(ws.Root, area, ws.Params, skip)
	}
	return slots
}

// activeTiledWindows returns the non-fullscreen tiled leaves in pre-order
// and a skip map of fullscreen leaves.
func (m *Model) activeTiledWindows(ws *Workspace) (active []WindowID, skip map[WindowID]bool) {
	skip = make(map[WindowID]bool)
	if ws == nil {
		return nil, skip
	}
	for _, id := range ws.TiledLeaves() {
		w := m.Windows[id]
		if w == nil {
			continue
		}
		if w.FullscreenOn != 0 {
			skip[id] = true
			continue
		}
		active = append(active, id)
	}
	return active, skip
}

// workspaceFocusRects returns the geometry used for directional focus:
// layout slots for tiled non-fullscreen windows plus FloatRect for floating
// non-fullscreen windows.
func (m *Model) workspaceFocusRects(ws *Workspace) map[WindowID]Rect {
	rects := m.workspaceLayoutSlots(ws)
	if ws == nil {
		return rects
	}
	for _, id := range ws.Floating {
		w := m.Windows[id]
		if w == nil || w.FullscreenOn != 0 {
			continue
		}
		rects[id] = w.FloatRect
	}
	return rects
}

// nodeRectFromLeaves returns the bounding rectangle of the active leaf
// slots of n.
func nodeRectFromLeaves(n *Node, rects map[WindowID]Rect) (Rect, bool) {
	if n == nil {
		return Rect{}, false
	}
	var found bool
	var minX, minY, maxX, maxY int64
	walkTree(n, func(x *Node) {
		if x.Window == 0 {
			return
		}
		r, ok := rects[x.Window]
		if !ok {
			return
		}
		x1, y1 := int64(r.X), int64(r.Y)
		x2, y2 := x1+int64(r.W), y1+int64(r.H)
		if !found {
			minX, minY, maxX, maxY = x1, y1, x2, y2
			found = true
			return
		}
		if x1 < minX {
			minX = x1
		}
		if y1 < minY {
			minY = y1
		}
		if x2 > maxX {
			maxX = x2
		}
		if y2 > maxY {
			maxY = y2
		}
	})
	if !found {
		return Rect{}, false
	}
	return Rect{
		X: int32(minX),
		Y: int32(minY),
		W: int32(maxX - minX),
		H: int32(maxY - minY),
	}, true
}

func nodeHasActiveLeaf(n *Node, skip map[WindowID]bool) bool {
	if n == nil {
		return false
	}
	if n.Window != 0 {
		return !skip[n.Window]
	}
	for _, c := range n.Children {
		if nodeHasActiveLeaf(c, skip) {
			return true
		}
	}
	return false
}

func overlap1D(a, alen, b, blen int64) int64 {
	lo := a
	if b > lo {
		lo = b
	}
	hi := a + alen
	if b+blen < hi {
		hi = b + blen
	}
	if hi-lo <= 0 {
		return 0
	}
	return hi - lo
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

type dirMetric struct {
	id          WindowID
	primaryGap  int64
	secondary   int64
	overlapPerp int64
}

// chooseDirectional selects the nearest candidate in dir from origin using
// the plan's geometric metric: direction half-plane, perpendicular overlap
// preference, minimum (primaryGap, secondary, WindowID).
func chooseDirectional(dir string, origin Rect, candidates []WindowID, rects map[WindowID]Rect) (WindowID, bool) {
	fx, fy := origin.Center()
	valid := make([]dirMetric, 0, len(candidates))
	for _, id := range candidates {
		c, ok := rects[id]
		if !ok {
			continue
		}
		cx, cy := c.Center()
		ahead := false
		switch dir {
		case "left":
			ahead = cx < fx
		case "right":
			ahead = cx > fx
		case "up":
			ahead = cy < fy
		case "down":
			ahead = cy > fy
		}
		if !ahead {
			continue
		}
		var m dirMetric
		m.id = id
		if dir == "left" || dir == "right" {
			m.overlapPerp = overlap1D(int64(origin.Y), int64(origin.H), int64(c.Y), int64(c.H))
			if dir == "left" {
				m.primaryGap = int64(origin.X) - (int64(c.X) + int64(c.W))
			} else {
				m.primaryGap = int64(c.X) - (int64(origin.X) + int64(origin.W))
			}
			m.secondary = abs64(int64(cy) - int64(fy))
		} else {
			m.overlapPerp = overlap1D(int64(origin.X), int64(origin.W), int64(c.X), int64(c.W))
			if dir == "up" {
				m.primaryGap = int64(origin.Y) - (int64(c.Y) + int64(c.H))
			} else {
				m.primaryGap = int64(c.Y) - (int64(origin.Y) + int64(origin.H))
			}
			m.secondary = abs64(int64(cx) - int64(fx))
		}
		if m.primaryGap < 0 {
			m.primaryGap = 0
		}
		valid = append(valid, m)
	}
	if len(valid) == 0 {
		return 0, false
	}
	anyPerp := false
	for _, m := range valid {
		if m.overlapPerp > 0 {
			anyPerp = true
			break
		}
	}
	var best *dirMetric
	for i := range valid {
		m := &valid[i]
		if anyPerp && m.overlapPerp <= 0 {
			continue
		}
		if best == nil ||
			m.primaryGap < best.primaryGap ||
			(m.primaryGap == best.primaryGap && m.secondary < best.secondary) ||
			(m.primaryGap == best.primaryGap && m.secondary == best.secondary && m.id < best.id) {
			best = m
		}
	}
	if best == nil {
		return 0, false
	}
	return best.id, true
}

func allCandidatesOverlap(origin Rect, candidates []WindowID, rects map[WindowID]Rect) bool {
	if len(candidates) == 0 {
		return false
	}
	for _, id := range candidates {
		r, ok := rects[id]
		if !ok || !origin.Overlaps(r) {
			return false
		}
	}
	return true
}

func fallbackFocusOrder(m *Model, ws *Workspace, dir string, current WindowID) (WindowID, bool) {
	all := ws.AllWindows()
	n := len(all)
	idx := indexOf(all, current)
	if idx < 0 || n < 2 {
		return 0, false
	}
	step := 1
	if dir == "left" || dir == "up" {
		step = -1
	}
	for k := 1; k < n; k++ {
		id := all[((idx+step*k)%n+n)%n]
		w := m.Windows[id]
		if w == nil || w.FullscreenOn != 0 {
			continue
		}
		return id, true
	}
	return 0, false
}

// focusDirectional implements focus left|right|up|down within ws.
func (m *Model) focusDirectional(ws *Workspace, dir string) bool {
	if ws == nil || ws.Focus == 0 {
		return false
	}
	fw := m.Windows[ws.Focus]
	if fw == nil || fw.Workspace != ws.Name || fw.FullscreenOn != 0 {
		return false
	}
	rects := m.workspaceFocusRects(ws)
	origin, ok := rects[fw.ID]
	if !ok {
		return false
	}
	candidates := make([]WindowID, 0)
	for _, id := range ws.TiledLeaves() {
		w := m.Windows[id]
		if w == nil || w.FullscreenOn != 0 || id == fw.ID {
			continue
		}
		if _, ok := rects[id]; ok {
			candidates = append(candidates, id)
		}
	}
	for _, id := range ws.Floating {
		w := m.Windows[id]
		if w == nil || w.FullscreenOn != 0 || id == fw.ID {
			continue
		}
		if _, ok := rects[id]; ok {
			candidates = append(candidates, id)
		}
	}
	var target WindowID
	if isOverlapLayout(ws.Layout) || allCandidatesOverlap(origin, candidates, rects) {
		id, ok := fallbackFocusOrder(m, ws, dir, fw.ID)
		if !ok {
			return false
		}
		target = id
	} else {
		id, ok := chooseDirectional(dir, origin, candidates, rects)
		if !ok {
			return false
		}
		target = id
	}
	return m.setFocus(ws, target)
}

func fallbackMoveTarget(m *Model, ws *Workspace, dir string, moved *Node, slots map[WindowID]Rect) (WindowID, bool) {
	active := make([]WindowID, 0)
	for _, id := range ws.TiledLeaves() {
		w := m.Windows[id]
		if w == nil || w.FullscreenOn != 0 {
			continue
		}
		if _, ok := slots[id]; ok {
			active = append(active, id)
		}
	}
	subtree := make(map[WindowID]bool)
	walkTree(moved, func(n *Node) {
		if n.Window != 0 {
			subtree[n.Window] = true
		}
	})
	first, last := -1, -1
	for i, id := range active {
		if subtree[id] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return 0, false
	}
	if dir == "left" || dir == "up" {
		if first-1 < 0 {
			return 0, false
		}
		return active[first-1], true
	}
	if last+1 >= len(active) {
		return 0, false
	}
	return active[last+1], true
}

func reorderChildInParent(parent, moved, target *Node, before bool) bool {
	if parent == nil || moved == nil || target == nil || moved == target {
		return false
	}
	im, it := -1, -1
	for i, c := range parent.Children {
		if c == moved {
			im = i
		}
		if c == target {
			it = i
		}
	}
	if im < 0 || it < 0 || im == it {
		return false
	}
	var weight float64
	if im < len(parent.Weights) {
		weight = parent.Weights[im]
		parent.Weights = append(parent.Weights[:im], parent.Weights[im+1:]...)
	}
	parent.Children = append(parent.Children[:im], parent.Children[im+1:]...)
	if im < it {
		it--
	}
	idx := it
	if !before {
		idx = it + 1
	}
	parent.Children = insertNodeAt(parent.Children, idx, moved)
	parent.Weights = insertFloatAt(parent.Weights, idx, weight)
	return true
}

// detachNode removes target from its parent, collapsing a parent that drops
// to one child and normalizing weights otherwise. target's subtree is kept
// intact. Returns the new root and whether target was detached.
func detachNode(root, target *Node) (*Node, bool) {
	if root == nil || target == nil || root == target {
		return root, false
	}
	parent, idx := locateParent(root, target)
	if parent == nil || idx < 0 {
		return root, false
	}
	parent.Children = append(parent.Children[:idx], parent.Children[idx+1:]...)
	if idx < len(parent.Weights) {
		parent.Weights = append(parent.Weights[:idx], parent.Weights[idx+1:]...)
	}
	if len(parent.Weights) != len(parent.Children) {
		if len(parent.Weights) > len(parent.Children) {
			parent.Weights = parent.Weights[:len(parent.Children)]
		} else {
			for len(parent.Weights) < len(parent.Children) {
				parent.Weights = append(parent.Weights, 1)
			}
		}
	}
	if parent == root {
		switch len(root.Children) {
		case 0:
			return nil, true
		case 1:
			return root.Children[0], true
		default:
			normalizeWeightsMin(root.Weights)
			return root, true
		}
	}
	switch len(parent.Children) {
	case 0:
		gp, pidx := locateParent(root, parent)
		if gp == nil {
			return root, true
		}
		gp.Children = append(gp.Children[:pidx], gp.Children[pidx+1:]...)
		if pidx < len(gp.Weights) {
			gp.Weights = append(gp.Weights[:pidx], gp.Weights[pidx+1:]...)
		}
		if gp == root && len(root.Children) == 1 {
			return root.Children[0], true
		}
		if len(gp.Weights) == len(gp.Children) && len(gp.Children) >= 2 {
			normalizeWeightsMin(gp.Weights)
		}
	case 1:
		only := parent.Children[0]
		if gp, pidx := locateParent(root, parent); gp != nil {
			gp.Children[pidx] = only
		}
	default:
		normalizeWeightsMin(parent.Weights)
	}
	return root, true
}

// insertMovedNextToTarget inserts moved next to target along axis, either
// before or after target. If target's parent already has the same axis,
// moved becomes a sibling; otherwise a new wrapper container is created
// around target and moved.
func insertMovedNextToTarget(root, target, moved *Node, axis SplitAxis, before bool, alloc func() NodeID) (*Node, bool) {
	if root == nil || target == nil || moved == nil {
		return root, false
	}
	parent, tidx := locateParent(root, target)
	if parent == nil && root != target {
		return root, false
	}
	if parent != nil && parent.Axis == axis {
		weight := averageWeight(parent.Weights)
		idx := tidx
		if !before {
			idx = tidx + 1
		}
		parent.Children = insertNodeAt(parent.Children, idx, moved)
		parent.Weights = insertFloatAt(parent.Weights, idx, weight)
		normalizeWeightsMin(parent.Weights)
		return root, true
	}
	if alloc == nil {
		return root, false
	}
	children := []*Node{moved, target}
	if !before {
		children = []*Node{target, moved}
	}
	wrapper := newContainer(alloc(), axis, children, []float64{0.5, 0.5})
	if parent == nil {
		return wrapper, true
	}
	parent.Children[tidx] = wrapper
	return root, true
}

// moveDirectional implements the one-argument move left|right|up|down.
func (m *Model) moveDirectional(ws *Workspace, dir string) bool {
	if ws == nil || ws.Focus == 0 {
		return false
	}
	fw := m.Windows[ws.Focus]
	if fw == nil || fw.Workspace != ws.Name {
		return false
	}
	if fw.FullscreenOn != 0 {
		return false
	}
	if m.isEffectivelyFloating(fw) {
		if !m.ensureFloatRect(fw) {
			return false
		}
		switch dir {
		case "left":
			fw.FloatRect.X -= FloatMoveStep
		case "right":
			fw.FloatRect.X += FloatMoveStep
		case "up":
			fw.FloatRect.Y -= FloatMoveStep
		case "down":
			fw.FloatRect.Y += FloatMoveStep
		default:
			return false
		}
		m.markChanged()
		return true
	}
	var moved *Node
	if ws.FocusContainer != 0 {
		if n, _ := findNodeByID(ws.Root, ws.FocusContainer); n != nil && n.Window == 0 {
			moved = n
		}
	}
	if moved == nil {
		moved, _ = findLeaf(ws.Root, fw.ID)
	}
	if moved == nil {
		return false
	}
	slots := m.workspaceLayoutSlots(ws)
	origin, ok := nodeRectFromLeaves(moved, slots)
	if !ok {
		return false
	}
	exclude := make(map[WindowID]bool)
	walkTree(moved, func(n *Node) {
		if n.Window != 0 {
			exclude[n.Window] = true
		}
	})
	candidates := make([]WindowID, 0)
	for _, id := range ws.TiledLeaves() {
		w := m.Windows[id]
		if w == nil || w.FullscreenOn != 0 || exclude[id] {
			continue
		}
		if _, ok := slots[id]; ok {
			candidates = append(candidates, id)
		}
	}
	var targetID WindowID
	if isOverlapLayout(ws.Layout) || allCandidatesOverlap(origin, candidates, slots) {
		id, ok := fallbackMoveTarget(m, ws, dir, moved, slots)
		if !ok {
			return false
		}
		targetID = id
	} else {
		id, ok := chooseDirectional(dir, origin, candidates, slots)
		if !ok {
			return false
		}
		targetID = id
	}
	targetLeaf, _ := findLeaf(ws.Root, targetID)
	if targetLeaf == nil {
		return false
	}
	axis, ok := dirAxis(dir)
	if !ok {
		return false
	}
	before := dir == "left" || dir == "up"
	lm := parentOf(ws.Root, moved)
	lt := parentOf(ws.Root, targetLeaf)
	if lm != nil && lm == lt && lm.Axis == axis {
		if reorderChildInParent(lm, moved, targetLeaf, before) {
			m.validateFocusContainer(ws)
			m.markChanged()
			return true
		}
	}
	newRoot, detached := detachNode(ws.Root, moved)
	if !detached {
		return false
	}
	ws.Root = newRoot
	newRoot, inserted := insertMovedNextToTarget(ws.Root, targetLeaf, moved, axis, before, m.newNodeID)
	if !inserted {
		return false
	}
	ws.Root = newRoot
	m.validateFocusContainer(ws)
	m.markChanged()
	return true
}

// targetNode returns the focused container if FocusContainer is set, or the
// leaf of the focused tiled window; nil for floating focus or no tree.
func (m *Model) targetNode(ws *Workspace) *Node {
	if ws == nil || ws.Root == nil {
		return nil
	}
	if ws.FocusContainer != 0 {
		if n, _ := findNodeByID(ws.Root, ws.FocusContainer); n != nil && n.Window == 0 {
			return n
		}
		return nil
	}
	if ws.Focus == 0 {
		return nil
	}
	leaf, _ := findLeaf(ws.Root, ws.Focus)
	return leaf
}

// focusParent moves FocusContainer up one level (or into the focused leaf's
// parent from window mode).
func (m *Model) focusParent(ws *Workspace) bool {
	if ws == nil || ws.Focus == 0 || ws.Root == nil {
		return false
	}
	leaf, ancestors := findLeaf(ws.Root, ws.Focus)
	if leaf == nil || len(ancestors) == 0 {
		return false
	}
	if ws.FocusContainer != 0 {
		current, _ := findNodeByID(ws.Root, ws.FocusContainer)
		if current == nil {
			ws.FocusContainer = 0
			m.markChanged()
			return true
		}
		idx := -1
		for i, a := range ancestors {
			if a == current {
				idx = i
				break
			}
		}
		if idx < 0 {
			return false
		}
		if idx == 0 {
			return false
		}
		parent := ancestors[idx-1]
		if ws.FocusContainer != parent.ID {
			ws.FocusContainer = parent.ID
			m.markChanged()
			return true
		}
		return false
	}
	parent := ancestors[len(ancestors)-1]
	if ws.FocusContainer == parent.ID {
		return false
	}
	ws.FocusContainer = parent.ID
	m.markChanged()
	return true
}

// focusModeToggle toggles between window focus and container focus.
func (m *Model) focusModeToggle(ws *Workspace) bool {
	if ws == nil || ws.Focus == 0 {
		return false
	}
	if ws.FocusContainer != 0 {
		ws.FocusContainer = 0
		m.markChanged()
		return true
	}
	leaf, ancestors := findLeaf(ws.Root, ws.Focus)
	if leaf == nil || len(ancestors) == 0 {
		return false
	}
	ws.FocusContainer = ancestors[len(ancestors)-1].ID
	m.markChanged()
	return true
}

// toggleSplit flips the split axis of the target container, or toggles the
// workspace layout between splith/splitv when there is no container.
func (m *Model) toggleSplit(ws *Workspace, forceLayout bool) bool {
	if ws == nil {
		return false
	}
	changed := false
	var container *Node
	if ws.FocusContainer != 0 {
		if n, _ := findNodeByID(ws.Root, ws.FocusContainer); n != nil && n.Window == 0 {
			container = n
		}
	}
	if container == nil && ws.Focus != 0 {
		if leaf, _ := findLeaf(ws.Root, ws.Focus); leaf != nil {
			container = parentOf(ws.Root, leaf)
		}
	}
	if container == nil && ws.Root != nil && ws.Root.Window == 0 {
		container = ws.Root
	}
	if container != nil {
		newAxis := oppositeAxis(container.Axis)
		if container.Axis != newAxis {
			container.Axis = newAxis
			changed = true
		}
		if container == ws.Root || forceLayout {
			nl := layoutForAxis(container.Axis)
			if ws.Layout != nl {
				ws.Layout = nl
				changed = true
			}
		}
	} else {
		newLayout := layoutForAxis(oppositeAxis(axisForLayout(ws.Layout)))
		if ws.Layout != newLayout {
			ws.Layout = newLayout
			changed = true
		}
	}
	if changed {
		m.markChanged()
	}
	return changed
}

// applyLayoutName implements "layout <name>" / "set-layout <name>".
func (m *Model) applyLayoutName(ws *Workspace, name LayoutName) bool {
	if ws == nil || !ValidLayout(name) {
		return false
	}
	wasFloating := ws.Layout == LayoutFloating
	changed := false
	if ws.Layout != name {
		ws.Layout = name
		changed = true
	}
	// Returning from the floating layout redraws the preserved tree as-is;
	// do not rewrite a split axis and lose nested split orientation.
	if !wasFloating && (name == LayoutSplith || name == LayoutSplitV) {
		axis := axisForLayout(name)
		var target *Node
		if ws.FocusContainer != 0 {
			if n, _ := findNodeByID(ws.Root, ws.FocusContainer); n != nil && n.Window == 0 {
				target = n
			}
		}
		if target == nil && ws.Focus != 0 {
			if leaf, _ := findLeaf(ws.Root, ws.Focus); leaf != nil {
				target = parentOf(ws.Root, leaf)
			}
		}
		if target != nil && target.Window == 0 && target.Axis != axis {
			target.Axis = axis
			changed = true
		}
	}
	if changed {
		m.markChanged()
	}
	return changed
}
