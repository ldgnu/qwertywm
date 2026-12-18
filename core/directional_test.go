package core

import "testing"

func TestFocusDirectionalColumns(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// Leaves [10,11,12] as equal horizontal columns; focus is 12.
	if ws.Focus != 12 {
		t.Fatalf("setup: focus = %d, want 12", ws.Focus)
	}
	run(t, m, "focus", "left")
	if ws.Focus != 11 {
		t.Fatalf("focus left = %d, want 11", ws.Focus)
	}
	run(t, m, "focus", "left")
	if ws.Focus != 10 {
		t.Fatalf("focus left x2 = %d, want 10", ws.Focus)
	}
	// No candidate further left: no-op.
	run(t, m, "focus", "left")
	if ws.Focus != 10 {
		t.Errorf("focus left at edge changed focus to %d", ws.Focus)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 11 {
		t.Fatalf("focus right = %d, want 11", ws.Focus)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 12 {
		t.Fatalf("focus right x2 = %d, want 12", ws.Focus)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 12 {
		t.Errorf("focus right at edge changed focus to %d", ws.Focus)
	}
}

func TestFocusDirectionalGrid(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 13; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	// Build a 2x2 grid: left column (10 top, 11 bottom), right column
	// (12 top, 13 bottom).
	left := newContainer(m.newNodeID(), AxisVertical,
		[]*Node{newLeaf(m.newNodeID(), 10), newLeaf(m.newNodeID(), 11)},
		[]float64{0.5, 0.5})
	right := newContainer(m.newNodeID(), AxisVertical,
		[]*Node{newLeaf(m.newNodeID(), 12), newLeaf(m.newNodeID(), 13)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{left, right}, []float64{0.5, 0.5})
	ws.Focus = 10
	ws.FocusHistory = nil

	run(t, m, "focus", "right") // top-left -> top-right (shares row)
	if ws.Focus != 12 {
		t.Fatalf("focus right from top-left = %d, want 12", ws.Focus)
	}
	run(t, m, "focus", "down") // top-right -> bottom-right
	if ws.Focus != 13 {
		t.Fatalf("focus down from top-right = %d, want 13", ws.Focus)
	}
	run(t, m, "focus", "left") // bottom-right -> bottom-left
	if ws.Focus != 11 {
		t.Fatalf("focus left from bottom-right = %d, want 11", ws.Focus)
	}
	run(t, m, "focus", "up") // bottom-left -> top-left
	if ws.Focus != 10 {
		t.Fatalf("focus up from bottom-left = %d, want 10", ws.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFocusDirectionalMonocleFallbackOrder(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	run(t, m, "layout", "monocle")
	// Leaves/AllWindows order is [10,11,12], focus 12.
	if ws.Focus != 12 {
		t.Fatalf("setup focus = %d, want 12", ws.Focus)
	}
	run(t, m, "focus", "left") // previous in order (wrap -> 10? no, 12 -> 11)
	if ws.Focus != 11 {
		t.Fatalf("monocle focus left = %d, want 11", ws.Focus)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 12 {
		t.Fatalf("monocle focus right = %d, want 12", ws.Focus)
	}
	run(t, m, "focus", "right") // wrap to 10
	if ws.Focus != 10 {
		t.Fatalf("monocle focus right wrap = %d, want 10", ws.Focus)
	}
	run(t, m, "focus", "left") // wrap to 12
	if ws.Focus != 12 {
		t.Fatalf("monocle focus left wrap = %d, want 12", ws.Focus)
	}
}

func TestFocusDirectionalFloatingAndFullscreen(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	// Float 11; leaves [10] and floating [11], focus 11.
	run(t, m, "toggle-float")
	if !m.Windows[11].Floating || ws.Focus != 11 {
		t.Fatalf("setup: 11 floating=%v focus=%d", m.Windows[11].Floating, ws.Focus)
	}
	// The floating window overlaps the full-area tiled window, so focus uses
	// the AllWindows order fallback: prev -> tiled 10.
	run(t, m, "focus", "left")
	if ws.Focus != 10 {
		t.Fatalf("focus left from floating = %d, want 10", ws.Focus)
	}
	run(t, m, "focus", "right") // next -> floating 11
	if ws.Focus != 11 {
		t.Fatalf("focus right to floating = %d, want 11", ws.Focus)
	}
	// Fullscreen focused window ignores directional focus.
	m.WindowAdded(12)
	run(t, m, "focus", "main")
	run(t, m, "toggle-fullscreen")
	if m.Windows[10].FullscreenOn == 0 {
		t.Fatalf("setup: 10 not fullscreen")
	}
	run(t, m, "focus", "right")
	if ws.Focus != 10 {
		t.Errorf("focus moved out of fullscreen window to %d", ws.Focus)
	}
	// Unfullscreen for invariant hygiene.
	run(t, m, "toggle-fullscreen")
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFocusDirectionalDoesNotCrossOutputs(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "focus-output", "right")
	m.WindowAdded(20)
	if fw := m.FocusedWindow(); fw == nil || fw.ID != 20 {
		t.Fatalf("setup focused = %v, want 20", fw)
	}
	run(t, m, "focus", "left")
	if fw := m.FocusedWindow(); fw == nil || fw.ID != 20 {
		t.Errorf("focus left crossed outputs to %v", fw)
	}
	if m.FocusedOutput != 2 {
		t.Errorf("focused output changed to %d", m.FocusedOutput)
	}
}

func TestFocusDirectionalClearsContainerFocus(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	ws.Focus = 10
	run(t, m, "focus", "parent")
	if ws.FocusContainer == 0 {
		t.Fatal("setup: container focus not set")
	}
	run(t, m, "focus", "right")
	if ws.FocusContainer != 0 {
		t.Errorf("directional focus did not clear FocusContainer: %d", ws.FocusContainer)
	}
	if ws.Focus != 11 {
		t.Errorf("focus = %d, want 11", ws.Focus)
	}
}
