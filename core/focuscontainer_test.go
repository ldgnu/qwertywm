package core

import "testing"

func buildNestedWorkspace(m *Model, ids ...WindowID) (*Workspace, *Node) {
	for _, id := range ids {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// root horizontal [10, vertical[11,12]]
	inner := newContainer(m.newNodeID(), AxisVertical,
		[]*Node{newLeaf(m.newNodeID(), 11), newLeaf(m.newNodeID(), 12)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m.newNodeID(), 10), inner},
		[]float64{0.5, 0.5})
	ws.Focus = 11
	ws.FocusHistory = nil
	ws.FocusContainer = 0
	return ws, inner
}

func TestFocusParentAndModeToggle(t *testing.T) {
	m := twoOutputs()
	ws, inner := buildNestedWorkspace(m, 10, 11, 12)
	root := ws.Root

	run(t, m, "focus", "parent")
	if ws.FocusContainer != inner.ID {
		t.Fatalf("focus parent from leaf = %d, want inner %d", ws.FocusContainer, inner.ID)
	}
	if ws.Focus != 11 {
		t.Errorf("focus parent changed focus window to %d", ws.Focus)
	}
	run(t, m, "focus", "parent")
	if ws.FocusContainer != root.ID {
		t.Fatalf("second focus parent = %d, want root %d", ws.FocusContainer, root.ID)
	}
	run(t, m, "focus", "parent") // root: no-op
	if ws.FocusContainer != root.ID {
		t.Errorf("focus parent above root changed container to %d", ws.FocusContainer)
	}
	run(t, m, "focus", "mode_toggle")
	if ws.FocusContainer != 0 || ws.Focus != 11 {
		t.Errorf("mode_toggle to window: container=%d focus=%d", ws.FocusContainer, ws.Focus)
	}
	run(t, m, "focus", "mode_toggle")
	if ws.FocusContainer != inner.ID {
		t.Errorf("mode_toggle to container = %d, want inner %d", ws.FocusContainer, inner.ID)
	}
	// A focus-changing command clears container focus.
	run(t, m, "focus", "next")
	if ws.FocusContainer != 0 {
		t.Errorf("focus next did not clear FocusContainer: %d", ws.FocusContainer)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFocusParentSingleLeafAndFloatingNoop(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	ws := m.Workspaces["1"]
	run(t, m, "focus", "parent")
	if ws.FocusContainer != 0 {
		t.Errorf("root leaf focus parent set container %d", ws.FocusContainer)
	}
	run(t, m, "focus", "mode_toggle")
	if ws.FocusContainer != 0 {
		t.Errorf("root leaf mode_toggle set container %d", ws.FocusContainer)
	}
	run(t, m, "toggle-float")
	run(t, m, "focus", "parent")
	run(t, m, "focus", "mode_toggle")
	if ws.FocusContainer != 0 {
		t.Errorf("floating focus set container %d", ws.FocusContainer)
	}
}

func TestSplitAndToggleSplitActOnFocusedContainer(t *testing.T) {
	m := twoOutputs()
	ws, inner := buildNestedWorkspace(m, 10, 11, 12)
	run(t, m, "focus", "parent")
	if ws.FocusContainer != inner.ID {
		t.Fatalf("setup FocusContainer = %d", ws.FocusContainer)
	}
	// toggle-split on a nested container flips that container only.
	run(t, m, "toggle-split")
	if inner.Axis != AxisHorizontal {
		t.Errorf("inner axis = %d, want horizontal", inner.Axis)
	}
	if ws.Root.Axis != AxisHorizontal || ws.Layout != LayoutSplith {
		t.Errorf("root/layout changed unexpectedly: axis=%d layout=%s", ws.Root.Axis, ws.Layout)
	}
	// Flip it back for clarity, then split applies PendingAxis to container.
	run(t, m, "toggle-split")
	if inner.Axis != AxisVertical {
		t.Fatalf("inner axis after toggle back = %d", inner.Axis)
	}
	run(t, m, "split", "h")
	if inner.PendingAxis != AxisHorizontal {
		t.Fatalf("pending axis on container = %v, want horizontal", inner.PendingAxis)
	}
	m.WindowAdded(13)
	// The focused container was wrapped with the new leaf in a horizontal
	// wrapper; focus moved to the new window and container mode was cleared.
	got := leaves(ws.Root)
	if len(got) != 4 || got[0] != 10 || got[1] != 11 || got[2] != 12 || got[3] != 13 {
		t.Fatalf("leaves after container split insert = %v, want [10 11 12 13]", got)
	}
	if ws.Focus != 13 || ws.FocusContainer != 0 {
		t.Errorf("focus after insert = %d container=%d, want 13/0", ws.Focus, ws.FocusContainer)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestClosingFocusedWindowClearsInvalidContainer(t *testing.T) {
	m := twoOutputs()
	ws, inner := buildNestedWorkspace(m, 10, 11, 12)
	run(t, m, "focus", "parent")
	if ws.FocusContainer != inner.ID {
		t.Fatalf("setup FocusContainer = %d, want %d", ws.FocusContainer, inner.ID)
	}
	// Close 11: inner collapses to leaf 12, so its container ID disappears.
	m.WindowClosed(11)
	if ws.FocusContainer != 0 {
		t.Errorf("stale FocusContainer not cleared: %d", ws.FocusContainer)
	}
	if ws.Focus == 0 {
		t.Errorf("workspace lost focus after close")
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFocusContainerMoveTarget(t *testing.T) {
	m := twoOutputs()
	ws, inner := buildNestedWorkspace(m, 10, 11, 12)
	run(t, m, "focus", "parent")
	if ws.FocusContainer != inner.ID {
		t.Fatalf("setup FocusContainer = %d", ws.FocusContainer)
	}
	// Move the focused container right (target 10? root horizontal [10,inner];
	// focus window 11 inside inner on the right; moving right has no target).
	run(t, m, "move", "right")
	if ws.FocusContainer != inner.ID || ws.Focus != 11 {
		t.Errorf("no-op container move changed focus state: container=%d focus=%d", ws.FocusContainer, ws.Focus)
	}
	// Move left: inner container moves left of 10 as a unit.
	run(t, m, "move", "left")
	got := leaves(ws.Root)
	if len(got) != 3 || got[0] != 11 || got[1] != 12 || got[2] != 10 {
		t.Fatalf("leaves after container move = %v, want [11 12 10]", got)
	}
	if ws.FocusContainer != inner.ID {
		t.Errorf("FocusContainer = %d, want preserved %d", ws.FocusContainer, inner.ID)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}
