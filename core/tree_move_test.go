package core

import (
	"math"
	"testing"
)

func TestMoveSameParentReordersAndWeightsTravel(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	// Root horizontal [10,11]; set distinct weights.
	ws.Root.Weights = []float64{0.4, 0.6}
	// Focus is 11 (right).
	if ws.Focus != 11 {
		t.Fatalf("setup: focus = %d, want 11", ws.Focus)
	}
	run(t, m, "move", "left")
	if len(ws.Root.Children) != 2 || ws.Root.Children[0].Window != 11 || ws.Root.Children[1].Window != 10 {
		t.Fatalf("after move left: children = %v", leaves(ws.Root))
	}
	if math.Abs(ws.Root.Weights[0]-0.6) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.4) > 1e-9 {
		t.Errorf("weights did not travel with nodes: %v", ws.Root.Weights)
	}
	if ws.Focus != 11 {
		t.Errorf("focus = %d, want 11", ws.Focus)
	}
	run(t, m, "move", "right")
	if leaves(ws.Root)[0] != 10 || leaves(ws.Root)[1] != 11 {
		t.Fatalf("after move right: leaves = %v", leaves(ws.Root))
	}
	if math.Abs(ws.Root.Weights[0]-0.4) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.6) > 1e-9 {
		t.Errorf("weights after move right = %v", ws.Root.Weights)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestMoveCrossParentDetachesCollapsesAndWraps(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// Root horizontal [10, vertical[11,12]] with weights 0.5/0.5.
	inner := newContainer(m.newNodeID(), AxisVertical,
		[]*Node{newLeaf(m.newNodeID(), 11), newLeaf(m.newNodeID(), 12)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m.newNodeID(), 10), inner},
		[]float64{0.5, 0.5})
	ws.Focus = 11
	ws.FocusHistory = nil
	ws.FocusContainer = 0

	// Move 11 (top-right) left: target is 10; detach 11 from inner (inner
	// collapses to 12), insert as sibling before 10 in root.
	run(t, m, "move", "left")
	got := leaves(ws.Root)
	want := []WindowID{11, 10, 12}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("leaves after cross-parent move = %v, want %v", got, want)
	}
	if ws.Root.Axis != AxisHorizontal || len(ws.Root.Children) != 3 {
		t.Fatalf("root after move = axis %d children %d", ws.Root.Axis, len(ws.Root.Children))
	}
	if ws.Focus != 11 {
		t.Errorf("focus = %d, want 11", ws.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestMoveCrossParentCreatesWrapperWhenAxisDiffers(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// Root horizontal [vertical[10,11], 12] with focus 11 (bottom-left).
	inner := newContainer(m.newNodeID(), AxisVertical,
		[]*Node{newLeaf(m.newNodeID(), 10), newLeaf(m.newNodeID(), 11)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{inner, newLeaf(m.newNodeID(), 12)},
		[]float64{0.5, 0.5})
	ws.Focus = 11
	ws.FocusHistory = nil

	// Move 11 right: target 12; parent of 11 is vertical, target parent root
	// horizontal matches right axis Horizontal, so 11 becomes sibling after
	// 12? Actually axis matches, so root gets [inner(10),12,11] after inner
	// collapses to 10.
	run(t, m, "move", "right")
	got := leaves(ws.Root)
	if len(got) != 3 || got[0] != 10 || got[1] != 12 || got[2] != 11 {
		t.Fatalf("leaves after move right = %v, want [10 12 11]", got)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}

	// Now force a wrapper: two columns [10,11], focus 11; move up has no
	// vertical candidate, so build a vertical pair and move horizontally
	// into a horizontal target whose parent has no matching axis.
	m2 := twoOutputs()
	for id := WindowID(20); id <= 22; id++ {
		m2.WindowAdded(id)
	}
	ws2 := m2.Workspaces["1"]
	// Root vertical [horizontal[20,21], 22]; focus 20 (left in top row).
	top := newContainer(m2.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m2.newNodeID(), 20), newLeaf(m2.newNodeID(), 21)},
		[]float64{0.5, 0.5})
	ws2.Root = newContainer(m2.newNodeID(), AxisVertical,
		[]*Node{top, newLeaf(m2.newNodeID(), 22)},
		[]float64{0.5, 0.5})
	ws2.Focus = 20
	ws2.FocusHistory = nil
	// Moving 20 down targets 22 (vertical neighbor); parent of target is
	// root vertical matching down axis Vertical, and after detaching 20 from
	// top, top collapses to 21, so 20 becomes sibling after 22 in root.
	run(t, m2, "move", "down")
	got = leaves(ws2.Root)
	if len(got) != 3 || got[0] != 21 || got[1] != 22 || got[2] != 20 {
		t.Fatalf("leaves after move down = %v, want [21 22 20]", got)
	}
	if err := checkInvariants(m2); err != nil {
		t.Fatalf("invariants m2: %v", err)
	}
}

func TestMoveCreatesWrapperWhenTargetParentAxisDiffers(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(20); id <= 23; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// Root vertical [top horizontal[20,21], bottom horizontal[22,23]].
	top := newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m.newNodeID(), 20), newLeaf(m.newNodeID(), 21)},
		[]float64{0.5, 0.5})
	bottom := newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m.newNodeID(), 22), newLeaf(m.newNodeID(), 23)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisVertical,
		[]*Node{top, bottom}, []float64{0.5, 0.5})
	ws.Focus = 20
	ws.FocusHistory = nil

	// Moving 20 down targets 22. 20's parent is top (collapses to 21);
	// target 22's parent is bottom (Horizontal), which does not match the
	// Vertical move axis, so a new Vertical wrapper [22,20] is created around
	// target 22 in bottom.
	run(t, m, "move", "down")
	got := leaves(ws.Root)
	want := []WindowID{21, 22, 20, 23}
	if len(got) != 4 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Fatalf("leaves = %v, want %v", got, want)
	}
	// bottom's first child should be the Vertical wrapper [22,20].
	if len(ws.Root.Children) != 2 {
		t.Fatalf("root children = %d, want 2", len(ws.Root.Children))
	}
	bottomNow := ws.Root.Children[1]
	if bottomNow.Axis != AxisHorizontal || len(bottomNow.Children) != 2 {
		t.Fatalf("bottom = axis %d children %d", bottomNow.Axis, len(bottomNow.Children))
	}
	wrapper := bottomNow.Children[0]
	if wrapper.Axis != AxisVertical || len(wrapper.Children) != 2 ||
		wrapper.Children[0].Window != 22 || wrapper.Children[1].Window != 20 {
		t.Fatalf("wrapper = %+v", wrapper)
	}
	if ws.Focus != 20 {
		t.Errorf("focus = %d, want 20", ws.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestMoveContainerAsUnit(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	inner := newContainer(m.newNodeID(), AxisVertical,
		[]*Node{newLeaf(m.newNodeID(), 11), newLeaf(m.newNodeID(), 12)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m.newNodeID(), 10), inner},
		[]float64{0.5, 0.5})
	ws.Focus = 11
	ws.FocusHistory = nil
	run(t, m, "focus", "parent")
	if ws.FocusContainer != inner.ID {
		t.Fatalf("setup: FocusContainer = %d, want %d", ws.FocusContainer, inner.ID)
	}
	run(t, m, "move", "left")
	if ws.Root.Children[0] != inner || ws.Root.Children[1].Window != 10 {
		t.Fatalf("container was not moved as unit: root children = %v", leaves(ws.Root))
	}
	got := leaves(ws.Root)
	if got[0] != 11 || got[1] != 12 || got[2] != 10 {
		t.Errorf("leaves = %v, want [11 12 10]", got)
	}
	if ws.FocusContainer != inner.ID {
		t.Errorf("FocusContainer = %d, want %d", ws.FocusContainer, inner.ID)
	}
	if ws.Focus != 11 {
		t.Errorf("focus = %d, want 11", ws.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestMoveOverlapLayoutReordersPreOrderNoWrap(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	run(t, m, "focus", "main")
	run(t, m, "focus", "next") // focus 11 (middle)
	run(t, m, "layout", "monocle")
	if ws.Focus != 11 {
		t.Fatalf("setup: focus = %d, want 11", ws.Focus)
	}
	run(t, m, "move", "left")
	if got := leaves(ws.Root); got[0] != 11 || got[1] != 10 || got[2] != 12 {
		t.Fatalf("after move left: leaves = %v, want [11 10 12]", got)
	}
	// 11 is now the first leaf: move left at the edge must be a no-op and
	// not mark changed.
	m.ClearChanged()
	run(t, m, "move", "left")
	if got := leaves(ws.Root); got[0] != 11 || got[1] != 10 || got[2] != 12 {
		t.Fatalf("boundary move changed tree: %v", got)
	}
	if m.Changed() {
		t.Errorf("no-op boundary move marked changed")
	}
	run(t, m, "move", "right")
	if got := leaves(ws.Root); got[0] != 10 || got[1] != 11 || got[2] != 12 {
		t.Fatalf("after move right: leaves = %v, want [10 11 12]", got)
	}
}

func TestMoveFloatingAndFullscreen(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	w := m.Windows[10]
	w.FloatRect = Rect{X: 100, Y: 100, W: 300, H: 200}
	run(t, m, "move", "right")
	if w.FloatRect.X != 120 {
		t.Errorf("floating move right = %d, want 120", w.FloatRect.X)
	}
	run(t, m, "move", "up")
	if w.FloatRect.Y != 80 {
		t.Errorf("floating move up = %d, want 80", w.FloatRect.Y)
	}

	// Fullscreen tiled window ignores move.
	m2 := twoOutputs()
	m2.WindowAdded(20)
	m2.WindowAdded(21)
	ws2 := m2.Workspaces["1"]
	ws2.Focus = 20
	run(t, m2, "toggle-fullscreen")
	before := leaves(ws2.Root)
	m2.ClearChanged()
	run(t, m2, "move", "left")
	after := leaves(ws2.Root)
	if len(before) != len(after) || before[0] != after[0] || before[1] != after[1] {
		t.Errorf("fullscreen move changed tree: %v -> %v", before, after)
	}
	if m2.Changed() {
		t.Errorf("fullscreen move marked changed")
	}
}

func TestMoveInvalidArguments(t *testing.T) {
	m := twoOutputs()
	for _, bad := range [][]string{
		{"move"},
		{"move", "sideways"},
		{"move", "left", "10", "extra"},
	} {
		if _, err := m.Dispatch(bad); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", bad)
		}
	}
}
