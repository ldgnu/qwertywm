package core

import "testing"

func TestPointerMoveTiledWindowToOtherOutputRetiles(t *testing.T) {
	for _, targetLayout := range []LayoutName{LayoutSplith, LayoutFibonacci, LayoutFloating} {
		t.Run(string(targetLayout), func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			ws1 := m.Workspaces["1"]
			ws2 := m.Workspaces[m.Outputs[2].Workspace]
			ws2.Layout = targetLayout

			if !m.StartPointerOp(11, PointerActionMove) {
				t.Fatal("StartPointerOp failed")
			}
			w := m.Windows[11]
			if !w.Floating {
				t.Fatal("tiled window did not become floating for the move")
			}
			// Starting rect is the right splith column: 960,0 960x1080.
			// Move it mostly onto out2 (1920,0 2560x1440).
			m.PointerOpDelta(1500, 100)
			m.EndPointerOp()

			if w.Workspace != ws2.Name {
				t.Fatalf("workspace = %q, want %q", w.Workspace, ws2.Name)
			}
			if w.Floating {
				t.Error("tiled-origin window stayed floating after cross-output drop")
			}
			if leaf, _ := findLeaf(ws2.Root, 11); leaf == nil {
				t.Error("window missing from destination workspace tree")
			}
			if leaf, _ := findLeaf(ws1.Root, 11); leaf != nil {
				t.Error("window remains in origin workspace tree")
			}
			if indexOf(ws1.Floating, 11) >= 0 || indexOf(ws2.Floating, 11) >= 0 {
				t.Error("window duplicated in floating lists")
			}
			if ws1.Focus != 10 {
				t.Errorf("origin focus = %d, want 10", ws1.Focus)
			}
			if m.FocusedOutput != 2 {
				t.Errorf("focused output = %d, want 2", m.FocusedOutput)
			}
			if ws2.Focus != 11 {
				t.Errorf("destination focus = %d, want 11", ws2.Focus)
			}
			if fw := m.FocusedWindow(); fw == nil || fw.ID != 11 {
				t.Errorf("FocusedWindow = %v, want 11", fw)
			}

			arr := m.Arrange()
			p := arr.Placements[11]
			if !p.Visible {
				t.Error("window not visible after moving to visible workspace")
			}
			if !m.Outputs[2].Rect.ContainsRect(p.Rect) {
				t.Errorf("placement %v escapes destination output %v", p.Rect, m.Outputs[2].Rect)
			}
			if !p.Focused {
				t.Error("window placement not focused")
			}
			if err := checkInvariants(m); err != nil {
				t.Fatalf("invariants: %v", err)
			}
		})
	}
}

func TestPointerMoveFloatingWindowToOtherOutputClampsRect(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	ws1 := m.Workspaces["1"]
	ws2 := m.Workspaces[m.Outputs[2].Workspace]
	w := m.Windows[10]
	w.FloatRect = Rect{X: 1500, Y: 500, W: 400, H: 300}

	if !m.StartPointerOp(10, PointerActionMove) {
		t.Fatal("StartPointerOp failed")
	}
	// Final raw rect is 4100,1400 400x300: it overlaps out2 (1920,0 2560x1440)
	// but pokes past its right/bottom edges.
	m.PointerOpDelta(2600, 900)
	m.EndPointerOp()

	if w.Workspace != ws2.Name {
		t.Fatalf("workspace = %q, want %q", w.Workspace, ws2.Name)
	}
	if !w.Floating {
		t.Error("floating window stopped being floating after cross-output drop")
	}
	if indexOf(ws2.Floating, 10) < 0 {
		t.Error("floating window missing from destination floating list")
	}
	if indexOf(ws1.Floating, 10) >= 0 {
		t.Error("floating window remains in origin floating list")
	}
	if leaf, _ := findLeaf(ws2.Root, 10); leaf != nil {
		t.Error("floating window inserted into destination tree")
	}
	if leaf, _ := findLeaf(ws1.Root, 10); leaf != nil {
		t.Error("floating window inserted into origin tree")
	}
	usable := m.Outputs[2].Usable()
	if !usable.ContainsRect(w.FloatRect) {
		t.Errorf("clamped rect %v escapes usable %v", w.FloatRect, usable)
	}
	want := Rect{X: 4080, Y: 1140, W: 400, H: 300}
	if w.FloatRect != want {
		t.Errorf("clamped rect = %v, want %v", w.FloatRect, want)
	}
	if m.FocusedOutput != 2 {
		t.Errorf("focused output = %d, want 2", m.FocusedOutput)
	}
	if ws2.Focus != 10 {
		t.Errorf("destination focus = %d, want 10", ws2.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerFloatMoveWithinSameOutputLeavesWindowFloating(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws1 := m.Workspaces["1"]

	if !m.StartPointerOp(11, PointerActionFloatMove) {
		t.Fatal("StartPointerOp failed")
	}
	w := m.Windows[11]
	m.PointerOpDelta(-100, 50)
	want := Rect{X: 860, Y: 50, W: 960, H: 1080}
	if w.FloatRect != want {
		t.Fatalf("float rect during drag = %v, want %v", w.FloatRect, want)
	}
	m.EndPointerOp()

	if w.Workspace != "1" {
		t.Errorf("workspace = %q, want 1", w.Workspace)
	}
	if !w.Floating {
		t.Error("float-move should leave the window floating")
	}
	if w.FloatRect != want {
		t.Errorf("float rect after drop = %v, want %v", w.FloatRect, want)
	}
	if indexOf(ws1.Floating, 11) < 0 {
		t.Error("window missing from origin floating list")
	}
	if leaf, _ := findLeaf(ws1.Root, 11); leaf != nil {
		t.Error("window left in origin tree after floating")
	}
	if m.FocusedOutput != 1 {
		t.Errorf("focused output = %d, want 1", m.FocusedOutput)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerMoveFloatingLayoutLeafToOtherOutputStaysTreeLeaf(t *testing.T) {
	for _, targetLayout := range []LayoutName{LayoutSplith, LayoutFloating} {
		t.Run(string(targetLayout), func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			run(t, m, "layout", "floating")
			ws1 := m.Workspaces["1"]
			ws2 := m.Workspaces[m.Outputs[2].Workspace]
			ws2.Layout = targetLayout
			start := floatingCascadeRect(Rect{X: 0, Y: 0, W: 1920, H: 1080}, 1)

			if !m.StartPointerOp(11, PointerActionMove) {
				t.Fatal("StartPointerOp failed in floating layout")
			}
			w := m.Windows[11]
			if w.Floating {
				t.Fatal("floating-layout leaf marked Floating=true")
			}
			if w.FloatRect != start {
				t.Fatalf("initial rect = %v, want %v", w.FloatRect, start)
			}
			m.PointerOpDelta(1800, 0)
			if w.Workspace != "1" {
				t.Errorf("workspace changed during drag to %q", w.Workspace)
			}
			m.EndPointerOp()

			if w.Workspace != ws2.Name {
				t.Fatalf("workspace = %q, want %q", w.Workspace, ws2.Name)
			}
			if w.Floating {
				t.Error("floating-layout leaf became Floating=true")
			}
			if leaf, _ := findLeaf(ws2.Root, 11); leaf == nil {
				t.Error("window missing from destination tree")
			}
			if leaf, _ := findLeaf(ws1.Root, 11); leaf != nil {
				t.Error("window remains in origin tree")
			}
			if indexOf(ws1.Floating, 11) >= 0 || indexOf(ws2.Floating, 11) >= 0 {
				t.Error("window duplicated in floating lists")
			}
			if got := ws1.TiledLeaves(); len(got) != 1 || got[0] != 10 {
				t.Errorf("origin leaves = %v, want [10]", got)
			}
			if got := ws2.TiledLeaves(); len(got) != 1 || got[0] != 11 {
				t.Errorf("destination leaves = %v, want [11]", got)
			}
			if m.FocusedOutput != 2 || ws2.Focus != 11 {
				t.Errorf("focus output=%d ws=%d, want 2/%d", m.FocusedOutput, ws2.Focus, 11)
			}
			arr := m.Arrange()
			p := arr.Placements[11]
			if !p.Visible {
				t.Error("window not visible in destination")
			}
			if p.Tiled != 0 && targetLayout == LayoutFloating {
				t.Error("floating-layout leaf placement has tiled edges")
			}
			if !m.Outputs[2].Rect.ContainsRect(p.Rect) {
				t.Errorf("placement %v escapes destination output %v", p.Rect, m.Outputs[2].Rect)
			}
			if err := checkInvariants(m); err != nil {
				t.Fatalf("invariants: %v", err)
			}
		})
	}
}

func TestPointerResizeDoesNotChangeWorkspaceOrOutput(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	ws1 := m.Workspaces["1"]
	ws2 := m.Workspaces[m.Outputs[2].Workspace]
	w := m.Windows[10]
	w.FloatRect = Rect{X: 1500, Y: 500, W: 400, H: 300}

	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp resize failed")
	}
	// The grown rect would overlap out2 more than out1; a resize must not
	// relocate the window.
	m.PointerOpDelta(1500, 0)
	m.EndPointerOp()

	if w.Workspace != "1" {
		t.Errorf("workspace = %q, want 1", w.Workspace)
	}
	if !w.Floating {
		t.Error("resize changed floating state")
	}
	if w.FloatRect != (Rect{X: 1500, Y: 500, W: 1900, H: 300}) {
		t.Errorf("float rect = %v", w.FloatRect)
	}
	if indexOf(ws1.Floating, 10) < 0 || indexOf(ws2.Floating, 10) >= 0 {
		t.Error("resize moved window between floating lists")
	}
	if m.FocusedOutput != 1 {
		t.Errorf("focused output = %d, want 1", m.FocusedOutput)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerMoveDropOutsideAllOutputsIsNoOp(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	ws1 := m.Workspaces["1"]
	w := m.Windows[10]
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}

	if !m.StartPointerOp(10, PointerActionMove) {
		t.Fatal("StartPointerOp failed")
	}
	m.PointerOpDelta(10000, 10000)
	dropped := w.FloatRect
	m.EndPointerOp()

	if w.Workspace != "1" {
		t.Errorf("workspace = %q, want 1", w.Workspace)
	}
	if !w.Floating {
		t.Error("floating state changed on off-output drop")
	}
	if w.FloatRect != dropped {
		t.Errorf("float rect changed: %v, want %v", w.FloatRect, dropped)
	}
	if indexOf(ws1.Floating, 10) < 0 {
		t.Error("window removed from origin floating list")
	}
	if m.FocusedOutput != 1 {
		t.Errorf("focused output = %d, want 1", m.FocusedOutput)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}
