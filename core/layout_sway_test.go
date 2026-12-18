package core

import "testing"

func TestSplitPendingAxisConsumedOnInsert(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	// Root horizontal [10,11], focus 11. Focus 10 and force a vertical
	// split next to it.
	run(t, m, "focus", "main")
	if ws.Focus != 10 {
		t.Fatalf("setup focus = %d, want 10", ws.Focus)
	}
	run(t, m, "split", "v")
	leaf10, _ := findLeaf(ws.Root, 10)
	if leaf10 == nil || leaf10.PendingAxis != AxisVertical {
		t.Fatalf("pending axis = %v, want vertical", leaf10.PendingAxis)
	}
	m.WindowAdded(12)
	got := leaves(ws.Root)
	want := []WindowID{10, 12, 11}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("leaves after split insert = %v, want %v", got, want)
	}
	// 10 and 12 should live in a vertical wrapper at root's first child.
	if ws.Root.Axis != AxisHorizontal || len(ws.Root.Children) != 2 {
		t.Fatalf("root = axis %d children %d", ws.Root.Axis, len(ws.Root.Children))
	}
	wrapper := ws.Root.Children[0]
	if wrapper.Axis != AxisVertical || len(wrapper.Children) != 2 || wrapper.Children[0].Window != 10 || wrapper.Children[1].Window != 12 {
		t.Fatalf("wrapper = %+v", wrapper)
	}
	leaf10, _ = findLeaf(ws.Root, 10)
	if leaf10.PendingAxis != AxisNone {
		t.Errorf("pending axis was not consumed: %v", leaf10.PendingAxis)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestSplitAcceptSynonyms(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	ws := m.Workspaces["1"]
	for _, tc := range []struct {
		arg  string
		want SplitAxis
	}{
		{"h", AxisHorizontal},
		{"horizontal", AxisHorizontal},
		{"splith", AxisHorizontal},
		{"v", AxisVertical},
		{"vertical", AxisVertical},
		{"splitv", AxisVertical},
	} {
		run(t, m, "split", tc.arg)
		leaf, _ := findLeaf(ws.Root, 10)
		if leaf.PendingAxis != tc.want {
			t.Errorf("split %q -> %v, want %v", tc.arg, leaf.PendingAxis, tc.want)
		}
	}
	if _, err := m.Dispatch([]string{"split", "diagonal"}); err == nil {
		t.Error("split diagonal accepted")
	}
	if _, err := m.Dispatch([]string{"split"}); err == nil {
		t.Error("split with no arg accepted")
	}
}

func TestToggleSplitRootAndLeaf(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	if ws.Root.Axis != AxisHorizontal || ws.Layout != LayoutSplith {
		t.Fatalf("setup root axis=%d layout=%s", ws.Root.Axis, ws.Layout)
	}
	// With focus in a root container, toggle-split flips root axis and layout.
	run(t, m, "toggle-split")
	if ws.Root.Axis != AxisVertical || ws.Layout != LayoutSplitV {
		t.Fatalf("after toggle-split: axis=%d layout=%s", ws.Root.Axis, ws.Layout)
	}
	if got := leaves(ws.Root); got[0] != 10 || got[1] != 11 {
		t.Errorf("toggle-split changed order: %v", got)
	}
	run(t, m, "toggle-split")
	if ws.Root.Axis != AxisHorizontal || ws.Layout != LayoutSplith {
		t.Fatalf("after second toggle-split: axis=%d layout=%s", ws.Root.Axis, ws.Layout)
	}

	// With a single leaf root, toggle-split flips the workspace layout so the
	// next insertion uses the other orientation.
	m2 := twoOutputs()
	m2.WindowAdded(20)
	ws2 := m2.Workspaces["1"]
	run(t, m2, "toggle-split")
	if ws2.Layout != LayoutSplitV {
		t.Fatalf("single leaf toggle layout = %s, want splitv", ws2.Layout)
	}
	m2.WindowAdded(21)
	if ws2.Root.Axis != AxisVertical || len(ws2.Root.Children) != 2 {
		t.Fatalf("next insertion under splitv: root axis=%d children=%d", ws2.Root.Axis, len(ws2.Root.Children))
	}
	if got := leaves(ws2.Root); got[0] != 20 || got[1] != 21 {
		t.Errorf("leaves = %v, want [20 21]", got)
	}
	if _, err := m2.Dispatch([]string{"toggle-split", "extra"}); err == nil {
		t.Error("toggle-split with arg accepted")
	}
}

func TestLayoutNamesAndToggleSplit(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]

	run(t, m, "layout", "splitv")
	if ws.Layout != LayoutSplitV || ws.Root.Axis != AxisVertical {
		t.Fatalf("layout splitv: layout=%s rootAxis=%d", ws.Layout, ws.Root.Axis)
	}
	run(t, m, "layout", "splith")
	if ws.Layout != LayoutSplith || ws.Root.Axis != AxisHorizontal {
		t.Fatalf("layout splith: layout=%s rootAxis=%d", ws.Layout, ws.Root.Axis)
	}

	// layout toggle split from splith -> splitv.
	run(t, m, "layout", "toggle", "split")
	if ws.Layout != LayoutSplitV || ws.Root.Axis != AxisVertical {
		t.Fatalf("layout toggle split: layout=%s rootAxis=%d", ws.Layout, ws.Root.Axis)
	}

	// From stacking, layout toggle split toggles target axis and sets the
	// layout to the resulting splith/splitv.
	run(t, m, "layout", "stacking")
	if ws.Layout != LayoutStacking || ws.Root.Axis != AxisVertical {
		t.Fatalf("layout stacking: layout=%s rootAxis=%d", ws.Layout, ws.Root.Axis)
	}
	run(t, m, "layout", "toggle", "split")
	if ws.Layout != LayoutSplith || ws.Root.Axis != AxisHorizontal {
		t.Fatalf("toggle split from stacking: layout=%s rootAxis=%d", ws.Layout, ws.Root.Axis)
	}

	// Bad layout arguments.
	for _, bad := range [][]string{
		{"layout"},
		{"layout", "bogus"},
		{"layout", "toggle"},
		{"layout", "toggle", "split", "extra"},
		{"layout", "toggle", "onlyone"},
	} {
		if _, err := m.Dispatch(bad); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", bad)
		}
	}
}

func TestLayoutOverlapModesFullArea(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	run(t, m, "layout", "monocle")
	m.WindowAdded(13)
	// Layout was set on ws before adding 13; adding a window keeps it.
	if ws.Layout != LayoutMonocle {
		t.Fatalf("layout changed after add: %s", ws.Layout)
	}
	for _, name := range []string{"monocle", "tabbed", "stacking"} {
		run(t, m, "layout", name)
		if ws.Layout != LayoutName(name) {
			t.Fatalf("layout = %s, want %s", ws.Layout, name)
		}
		arr := m.Arrange()
		var first Rect
		for i, id := range ws.TiledLeaves() {
			r := arr.Placements[id].Rect
			if i == 0 {
				first = r
			} else if r != first {
				t.Errorf("%s: window %d rect %v != %v", name, id, r, first)
			}
		}
		order := arr.Order
		if len(order) == 0 || order[len(order)-1] != ws.Focus {
			t.Errorf("%s: focused window not on top: order=%v focus=%d", name, order, ws.Focus)
		}
	}
}

func TestLayoutToggleListPreservesTree(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// Tree root horizontal [10,11,12]; focus 12.
	rootAxis := ws.Root.Axis
	run(t, m, "layout", "toggle", "stacking", "tabbed", "splith", "splitv")
	if ws.Layout != LayoutSplitV {
		t.Fatalf("from splith -> %s, want splitv", ws.Layout)
	}
	if ws.Root.Axis != rootAxis {
		t.Errorf("toggle list changed tree axis %d -> %d", rootAxis, ws.Root.Axis)
	}
	run(t, m, "layout", "toggle", "stacking", "tabbed", "splith", "splitv")
	if ws.Layout != LayoutStacking {
		t.Fatalf("from splitv -> %s, want stacking (wrap)", ws.Layout)
	}
	run(t, m, "layout", "toggle", "stacking", "tabbed", "splith", "splitv")
	if ws.Layout != LayoutTabbed {
		t.Fatalf("from stacking -> %s, want tabbed", ws.Layout)
	}
	if got := leaves(ws.Root); len(got) != 3 || got[0] != 10 || got[1] != 11 || got[2] != 12 {
		t.Errorf("tree changed by layout cycle: %v", got)
	}
}

func TestLayoutSetLayoutAlias(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	run(t, m, "set-layout", "splitv")
	if ws.Layout != LayoutSplitV || ws.Root.Axis != AxisVertical {
		t.Errorf("set-layout splitv: layout=%s axis=%d", ws.Layout, ws.Root.Axis)
	}
	run(t, m, "set-layout", "tile")
	if ws.Layout != LayoutTile {
		t.Errorf("set-layout tile: layout=%s", ws.Layout)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}
