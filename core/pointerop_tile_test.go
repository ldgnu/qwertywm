package core

import (
	"math"
	"strings"
	"testing"
)

func oneOutput() *Model {
	m := NewModel()
	m.Borders.Width = 0
	m.OutputAdded(1, "DP-1", Rect{X: 0, Y: 0, W: 1920, H: 1080})
	return m
}

func requireLeaves(t *testing.T, ws *Workspace, want ...WindowID) {
	t.Helper()
	got := ws.TiledLeaves()
	if len(got) != len(want) {
		t.Fatalf("leaves = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("leaves = %v, want %v", got, want)
		}
	}
}

func requireTiledAndFocused(t *testing.T, m *Model, w *Window) {
	t.Helper()
	ws := m.Workspaces[w.Workspace]
	if ws == nil {
		t.Fatalf("workspace %q missing", w.Workspace)
	}
	if w.Floating {
		t.Error("window stayed floating")
	}
	if indexOf(ws.Floating, w.ID) >= 0 {
		t.Error("window duplicated in floating list")
	}
	leaf, _ := findLeaf(ws.Root, w.ID)
	if leaf == nil {
		t.Error("window missing from tiling tree")
	}
	if ws.Focus != w.ID {
		t.Errorf("workspace focus = %d, want %d", ws.Focus, w.ID)
	}
	if fw := m.FocusedWindow(); fw == nil || fw.ID != w.ID {
		t.Errorf("FocusedWindow = %v, want %d", fw, w.ID)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerMoveTiledSameOutputDropSides(t *testing.T) {
	cases := []struct {
		name     string
		dx, dy   int32
		want     []WindowID
		wantAxis SplitAxis
	}{
		{"left", -500, 0, []WindowID{11, 10}, AxisHorizontal},
		{"right", 0, 0, []WindowID{10, 11}, AxisHorizontal},
		{"up", 0, -600, []WindowID{11, 10}, AxisVertical},
		{"down", 0, 600, []WindowID{10, 11}, AxisVertical},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			ws := m.Workspaces["1"]
			if !m.StartPointerOp(11, PointerActionMove) {
				t.Fatal("StartPointerOp failed")
			}
			w := m.Windows[11]
			if !w.Floating {
				t.Fatal("tiled window did not float for the drag preview")
			}
			m.PointerOpDelta(tc.dx, tc.dy)
			m.EndPointerOp()

			requireLeaves(t, ws, tc.want...)
			if ws.Root == nil || ws.Root.Window != 0 || ws.Root.Axis != tc.wantAxis {
				t.Fatalf("root = %+v, want container axis %v", ws.Root, tc.wantAxis)
			}
			requireTiledAndFocused(t, m, w)
			if w.Workspace != "1" {
				t.Errorf("workspace = %q, want 1", w.Workspace)
			}
			arr := m.Arrange()
			out := m.Outputs[1].Rect
			var rects []Rect
			for _, id := range tc.want {
				p := arr.Placements[id]
				if !p.Visible {
					t.Errorf("window %d not visible", id)
				}
				if !out.ContainsRect(p.Rect) {
					t.Errorf("window %d rect %v escapes output %v", id, p.Rect, out)
				}
				rects = append(rects, p.Rect)
			}
			if rects[0].Overlaps(rects[1]) {
				t.Errorf("tiled windows overlap: %v and %v", rects[0], rects[1])
			}
			if arr.Focus != 11 || !arr.Placements[11].Focused {
				t.Errorf("arrangement focus = %d, want 11 focused", arr.Focus)
			}
		})
	}
}

func TestPointerMoveTiledSameAxisReorders(t *testing.T) {
	cases := []struct {
		name   string
		dx, dy int32
		want   []WindowID
	}{
		{"between siblings", -500, 0, []WindowID{10, 12, 11}},
		{"before first sibling", -1200, 0, []WindowID{12, 10, 11}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			m.WindowAdded(12)
			ws := m.Workspaces["1"]
			if !m.StartPointerOp(12, PointerActionMove) {
				t.Fatal("StartPointerOp failed")
			}
			w := m.Windows[12]
			m.PointerOpDelta(tc.dx, tc.dy)
			m.EndPointerOp()

			requireLeaves(t, ws, tc.want...)
			if ws.Root == nil || ws.Root.Axis != AxisHorizontal || len(ws.Root.Children) != 3 {
				t.Fatalf("root after reorder = %+v, want horizontal 3-child container", ws.Root)
			}
			if len(ws.Root.Weights) != 3 {
				t.Fatalf("root weights = %v, want 3 entries", ws.Root.Weights)
			}
			requireTiledAndFocused(t, m, w)
			arr := m.Arrange()
			for i := 0; i < len(tc.want); i++ {
				for j := i + 1; j < len(tc.want); j++ {
					if arr.Placements[tc.want[i]].Rect.Overlaps(arr.Placements[tc.want[j]].Rect) {
						t.Errorf("windows %d and %d overlap after reorder", tc.want[i], tc.want[j])
					}
				}
			}
		})
	}
}

func TestPointerMoveTiledCreatesWrapperUnderTarget(t *testing.T) {
	cases := []struct {
		name       string
		dy         int32
		wantLeaves []WindowID
		wantChild  []WindowID
	}{
		{"up", -600, []WindowID{10, 12, 11}, []WindowID{12, 11}},
		{"down", 600, []WindowID{10, 11, 12}, []WindowID{11, 12}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			m.WindowAdded(12)
			ws := m.Workspaces["1"]
			if !m.StartPointerOp(12, PointerActionMove) {
				t.Fatal("StartPointerOp failed")
			}
			w := m.Windows[12]
			m.PointerOpDelta(0, tc.dy)
			m.EndPointerOp()

			requireLeaves(t, ws, tc.wantLeaves...)
			if ws.Root == nil || ws.Root.Axis != AxisHorizontal || len(ws.Root.Children) != 2 {
				t.Fatalf("root = %+v, want horizontal [10, wrapper]", ws.Root)
			}
			wrapper := ws.Root.Children[1]
			if wrapper.Window != 0 || wrapper.Axis != AxisVertical || len(wrapper.Children) != 2 {
				t.Fatalf("wrapper = %+v, want vertical 2-child container", wrapper)
			}
			if wrapper.Children[0].Window != tc.wantChild[0] || wrapper.Children[1].Window != tc.wantChild[1] {
				t.Errorf("wrapper children = [%d %d], want %v",
					wrapper.Children[0].Window, wrapper.Children[1].Window, tc.wantChild)
			}
			requireTiledAndFocused(t, m, w)
			arr := m.Arrange()
			for i := 0; i < len(tc.wantLeaves); i++ {
				for j := i + 1; j < len(tc.wantLeaves); j++ {
					if arr.Placements[tc.wantLeaves[i]].Rect.Overlaps(arr.Placements[tc.wantLeaves[j]].Rect) {
						t.Errorf("windows %d and %d overlap", tc.wantLeaves[i], tc.wantLeaves[j])
					}
				}
			}
		})
	}
}

func TestPointerMoveTiledDropWithoutTargetRetiles(t *testing.T) {
	t.Run("single window one output", func(t *testing.T) {
		m := oneOutput()
		m.WindowAdded(10)
		ws := m.Workspaces["1"]
		if !m.StartPointerOp(10, PointerActionMove) {
			t.Fatal("StartPointerOp failed")
		}
		w := m.Windows[10]
		if !w.Floating {
			t.Fatal("drag preview did not float the tiled window")
		}
		m.PointerOpDelta(5000, 5000)
		m.EndPointerOp()
		requireLeaves(t, ws, 10)
		requireTiledAndFocused(t, m, w)
		if w.Workspace != "1" || m.FocusedOutput != 1 {
			t.Errorf("workspace/output = %q/%d, want 1/1", w.Workspace, m.FocusedOutput)
		}
		p := m.Arrange().Placements[10]
		if !p.Visible || !m.Outputs[1].Rect.ContainsRect(p.Rect) {
			t.Errorf("placement %+v not visible inside output", p)
		}
	})
	t.Run("two windows drop off all outputs", func(t *testing.T) {
		m := twoOutputs()
		m.WindowAdded(10)
		m.WindowAdded(11)
		ws := m.Workspaces["1"]
		if !m.StartPointerOp(11, PointerActionMove) {
			t.Fatal("StartPointerOp failed")
		}
		w := m.Windows[11]
		m.PointerOpDelta(10000, 10000)
		m.EndPointerOp()
		requireLeaves(t, ws, 10, 11)
		requireTiledAndFocused(t, m, w)
		if w.Workspace != "1" || m.FocusedOutput != 1 {
			t.Errorf("workspace/output = %q/%d, want 1/1", w.Workspace, m.FocusedOutput)
		}
		p := m.Arrange().Placements[11]
		if !p.Visible || !m.Outputs[1].Rect.ContainsRect(p.Rect) {
			t.Errorf("placement %+v not visible inside output", p)
		}
	})
}

func TestPointerMoveFloatingSameOutputStaysFloating(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	ws := m.Workspaces["1"]
	w := m.Windows[10]
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}
	if !m.StartPointerOp(10, PointerActionMove) {
		t.Fatal("StartPointerOp failed")
	}
	m.PointerOpDelta(50, 30)
	m.EndPointerOp()
	if !w.Floating {
		t.Error("floating window stopped floating")
	}
	want := Rect{X: 150, Y: 130, W: 400, H: 300}
	if w.FloatRect != want {
		t.Errorf("FloatRect = %v, want %v", w.FloatRect, want)
	}
	if indexOf(ws.Floating, 10) < 0 {
		t.Error("window missing from floating list")
	}
	if leaf, _ := findLeaf(ws.Root, 10); leaf != nil {
		t.Error("floating window inserted into tree")
	}
	if ws.Focus != 10 {
		t.Errorf("focus = %d, want 10", ws.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerFloatMoveTiledSameOutputFloats(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	if !m.StartPointerOp(11, PointerActionFloatMove) {
		t.Fatal("StartPointerOp failed")
	}
	w := m.Windows[11]
	if !w.Floating {
		t.Fatal("float-move did not float the tiled window")
	}
	if w.FloatRect != (Rect{X: 960, Y: 0, W: 960, H: 1080}) {
		t.Fatalf("preview rect = %v", w.FloatRect)
	}
	m.PointerOpDelta(100, 50)
	want := Rect{X: 1060, Y: 50, W: 960, H: 1080}
	if w.FloatRect != want {
		t.Fatalf("drag rect = %v, want %v", w.FloatRect, want)
	}
	m.EndPointerOp()
	if !w.Floating {
		t.Error("float-move did not leave window floating")
	}
	if w.FloatRect != want {
		t.Errorf("FloatRect after drop = %v, want %v", w.FloatRect, want)
	}
	if indexOf(ws.Floating, 11) < 0 {
		t.Error("window missing from floating list")
	}
	if leaf, _ := findLeaf(ws.Root, 11); leaf != nil {
		t.Error("window reinserted into tiling tree")
	}
	if ws.Focus != 11 || m.FocusedOutput != 1 {
		t.Errorf("focus = %d/%d, want 11/1", ws.Focus, m.FocusedOutput)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerFloatMoveTiledCrossOutputStaysFloatingClamped(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws1 := m.Workspaces["1"]
	ws2 := m.Workspaces[m.Outputs[2].Workspace]
	if !m.StartPointerOp(11, PointerActionFloatMove) {
		t.Fatal("StartPointerOp failed")
	}
	w := m.Windows[11]
	m.PointerOpDelta(2600, 900)
	m.EndPointerOp()

	if w.Workspace != ws2.Name {
		t.Fatalf("workspace = %q, want %q", w.Workspace, ws2.Name)
	}
	if !w.Floating {
		t.Error("float-move window stopped floating on cross-output drop")
	}
	if indexOf(ws2.Floating, 11) < 0 {
		t.Error("window missing from destination floating list")
	}
	if indexOf(ws1.Floating, 11) >= 0 {
		t.Error("window remained in origin floating list")
	}
	if leaf, _ := findLeaf(ws1.Root, 11); leaf != nil {
		t.Error("window remained in origin tree")
	}
	if leaf, _ := findLeaf(ws2.Root, 11); leaf != nil {
		t.Error("floating window inserted into destination tree")
	}
	want := Rect{X: 3520, Y: 360, W: 960, H: 1080}
	if w.FloatRect != want {
		t.Errorf("clamped FloatRect = %v, want %v", w.FloatRect, want)
	}
	if m.FocusedOutput != 2 || ws2.Focus != 11 {
		t.Errorf("focus output/ws = %d/%d, want 2/11", m.FocusedOutput, ws2.Focus)
	}
	if ws1.Focus != 10 {
		t.Errorf("origin focus = %d, want 10", ws1.Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerResizeTiledHorizontalAdjustsSplitWeights(t *testing.T) {
	cases := []struct {
		name       string
		dx         int32
		wantW10    float64
		wantW11    float64
		wantRectW0 int32
		wantRectW1 int32
	}{
		{"grow left", 480, 0.75, 0.25, 1440, 480},
		{"shrink left", -480, 0.25, 0.75, 480, 1440},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			run(t, m, "focus", "main") // focus left window 10
			ws := m.Workspaces["1"]
			if ws.Focus != 10 {
				t.Fatalf("setup focus = %d, want 10", ws.Focus)
			}
			w := m.Windows[10]
			beforeRect := w.FloatRect
			if !m.StartPointerOp(10, PointerActionResize) {
				t.Fatal("StartPointerOp failed")
			}
			if w.Floating {
				t.Fatal("tiled resize floated the window at start")
			}
			if leaf, _ := findLeaf(ws.Root, 10); leaf == nil {
				t.Fatal("tiled resize removed leaf from tree")
			}
			m.PointerOpDelta(tc.dx, 0)
			if math.Abs(ws.Root.Weights[0]-tc.wantW10) > 1e-9 || math.Abs(ws.Root.Weights[1]-tc.wantW11) > 1e-9 {
				t.Fatalf("weights during resize = %v, want [%v %v]", ws.Root.Weights, tc.wantW10, tc.wantW11)
			}
			m.EndPointerOp()
			if w.Floating || indexOf(ws.Floating, 10) >= 0 {
				t.Error("tiled resize left window floating")
			}
			if w.FloatRect != beforeRect {
				t.Errorf("FloatRect changed: %v, want %v", w.FloatRect, beforeRect)
			}
			if w.Workspace != "1" || ws.Focus != 10 || m.FocusedOutput != 1 {
				t.Errorf("resize changed ws/focus/output: %q/%d/%d", w.Workspace, ws.Focus, m.FocusedOutput)
			}
			if leaf, _ := findLeaf(ws.Root, 10); leaf == nil {
				t.Error("window missing from tree after resize")
			}
			requireLeaves(t, ws, 10, 11)
			arr := m.Arrange()
			if arr.Placements[10].Rect.W != tc.wantRectW0 || arr.Placements[11].Rect.W != tc.wantRectW1 {
				t.Errorf("widths = %d/%d, want %d/%d",
					arr.Placements[10].Rect.W, arr.Placements[11].Rect.W, tc.wantRectW0, tc.wantRectW1)
			}
			if err := checkInvariants(m); err != nil {
				t.Fatalf("invariants: %v", err)
			}
		})
	}
}

func TestPointerResizeTiledClampsMinWeightAndUsesCumulativeDeltas(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	run(t, m, "focus", "main")
	ws := m.Workspaces["1"]
	w := m.Windows[10]
	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp failed")
	}
	m.PointerOpDelta(100000, 0)
	if math.Abs(ws.Root.Weights[0]-0.95) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.05) > 1e-9 {
		t.Fatalf("clamped weights = %v, want [0.95 0.05]", ws.Root.Weights)
	}
	// Cumulative delta from the start: negative huge flips to the min.
	m.PointerOpDelta(-100000, 0)
	if math.Abs(ws.Root.Weights[0]-0.05) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.95) > 1e-9 {
		t.Fatalf("flipped clamped weights = %v, want [0.05 0.95]", ws.Root.Weights)
	}
	// Zero cumulative delta restores the original snapshot.
	m.PointerOpDelta(0, 0)
	if math.Abs(ws.Root.Weights[0]-0.5) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.5) > 1e-9 {
		t.Fatalf("restored weights = %v, want [0.5 0.5]", ws.Root.Weights)
	}
	m.EndPointerOp()
	if w.Floating {
		t.Error("tiled resize floated window")
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerResizeTiledVerticalAdjustsSplitWeights(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	run(t, m, "layout", "splitv")
	run(t, m, "focus", "main")
	ws := m.Workspaces["1"]
	if ws.Root == nil || ws.Root.Axis != AxisVertical {
		t.Fatalf("setup root = %+v, want vertical container", ws.Root)
	}
	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp failed")
	}
	w := m.Windows[10]
	// 300px of 1080px available changes weights by 5/18.
	m.PointerOpDelta(0, 300)
	want0 := 0.5 + 300.0/1080.0
	want1 := 0.5 - 300.0/1080.0
	if math.Abs(ws.Root.Weights[0]-want0) > 1e-9 || math.Abs(ws.Root.Weights[1]-want1) > 1e-9 {
		t.Fatalf("weights = %v, want [%v %v]", ws.Root.Weights, want0, want1)
	}
	m.EndPointerOp()
	if w.Floating {
		t.Error("tiled vertical resize floated window")
	}
	arr := m.Arrange()
	if arr.Placements[10].Rect.H != 840 || arr.Placements[11].Rect.H != 240 {
		t.Errorf("heights = %d/%d, want 840/240",
			arr.Placements[10].Rect.H, arr.Placements[11].Rect.H)
	}
	requireLeaves(t, ws, 10, 11)
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerResizeTiledNestedTreeAdjustsBothAxes(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	m.WindowAdded(12)
	ws := m.Workspaces["1"]
	top := newContainer(m.newNodeID(), AxisHorizontal,
		[]*Node{newLeaf(m.newNodeID(), 10), newLeaf(m.newNodeID(), 11)},
		[]float64{0.5, 0.5})
	ws.Root = newContainer(m.newNodeID(), AxisVertical,
		[]*Node{top, newLeaf(m.newNodeID(), 12)},
		[]float64{0.5, 0.5})
	ws.Layout = LayoutSplith
	ws.Focus = 10
	ws.FocusHistory = nil
	ws.FocusContainer = 0

	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp failed")
	}
	w := m.Windows[10]
	m.PointerOpDelta(480, 270)
	// Horizontal ancestor top: +480/1920 = +0.25.
	if math.Abs(top.Weights[0]-0.75) > 1e-9 || math.Abs(top.Weights[1]-0.25) > 1e-9 {
		t.Errorf("horizontal weights = %v, want [0.75 0.25]", top.Weights)
	}
	// Vertical ancestor root: +270/1080 = +0.25.
	if math.Abs(ws.Root.Weights[0]-0.75) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.25) > 1e-9 {
		t.Errorf("vertical weights = %v, want [0.75 0.25]", ws.Root.Weights)
	}
	m.EndPointerOp()
	if w.Floating {
		t.Error("nested tiled resize floated window")
	}
	requireLeaves(t, ws, 10, 11, 12)
	arr := m.Arrange()
	if arr.Placements[10].Rect.W != 1440 || arr.Placements[11].Rect.W != 480 {
		t.Errorf("nested widths = %d/%d, want 1440/480",
			arr.Placements[10].Rect.W, arr.Placements[11].Rect.W)
	}
	if arr.Placements[10].Rect.H != 810 || arr.Placements[12].Rect.H != 270 {
		t.Errorf("nested heights = %d/%d, want 810/270",
			arr.Placements[10].Rect.H, arr.Placements[12].Rect.H)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerResizeTiledSingleWindowIsNoOp(t *testing.T) {
	m := oneOutput()
	m.WindowAdded(10)
	ws := m.Workspaces["1"]
	w := m.Windows[10]
	beforeRect := w.FloatRect
	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp failed")
	}
	m.PointerOpDelta(200, 150)
	m.EndPointerOp()
	if w.Floating {
		t.Error("single tiled window floated on resize")
	}
	requireLeaves(t, ws, 10)
	if w.FloatRect != beforeRect {
		t.Errorf("FloatRect changed: %v, want %v", w.FloatRect, beforeRect)
	}
	if ws.Focus != 10 || m.FocusedOutput != 1 || w.Workspace != "1" {
		t.Errorf("state changed: ws.Focus=%d out=%d workspace=%q", ws.Focus, m.FocusedOutput, w.Workspace)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerResizeTiledUnsupportedLayoutsNeverFloat(t *testing.T) {
	layouts := []string{"monocle", "stacking", "tabbed", "fibonacci", "columns", "tile"}
	for _, layout := range layouts {
		t.Run(layout, func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			run(t, m, "layout", layout)
			run(t, m, "focus", "main")
			ws := m.Workspaces["1"]
			w := m.Windows[10]
			if !m.StartPointerOp(10, PointerActionResize) {
				t.Fatal("StartPointerOp failed")
			}
			m.PointerOpDelta(200, 100)
			m.EndPointerOp()
			if w.Floating {
				t.Errorf("layout %s: tiled resize floated window", layout)
			}
			if indexOf(ws.Floating, 10) >= 0 {
				t.Errorf("layout %s: window added to floating list", layout)
			}
			if leaf, _ := findLeaf(ws.Root, 10); leaf == nil {
				t.Errorf("layout %s: window left tiling tree", layout)
			}
			if ws.Focus != 10 || w.Workspace != "1" || m.FocusedOutput != 1 {
				t.Errorf("layout %s: resize changed focus/workspace/output", layout)
			}
			if err := checkInvariants(m); err != nil {
				t.Fatalf("layout %s invariants: %v", layout, err)
			}
		})
	}
}

func TestPointerResizeFullscreenIsNoOp(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	run(t, m, "focus", "main")
	run(t, m, "toggle-fullscreen")
	ws := m.Workspaces["1"]
	before := append([]float64(nil), ws.Root.Weights...)
	w := m.Windows[10]
	if w.FullscreenOn == 0 {
		t.Fatal("setup: window not fullscreen")
	}
	if m.StartPointerOp(10, PointerActionResize) {
		t.Error("StartPointerOp succeeded for a fullscreen window")
	}
	if w.Floating {
		t.Error("fullscreen resize float changed state")
	}
	for i := range before {
		if ws.Root.Weights[i] != before[i] {
			t.Errorf("fullscreen resize changed weights: %v -> %v", before, ws.Root.Weights)
			break
		}
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestPointerResizeFloatingWindowStillUsesFloatRect(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	w := m.Windows[10]
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}
	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp failed")
	}
	m.PointerOpDelta(100, 50)
	m.EndPointerOp()
	if !w.Floating {
		t.Error("floating resize changed floating state")
	}
	want := Rect{X: 100, Y: 100, W: 500, H: 350}
	if w.FloatRect != want {
		t.Errorf("FloatRect = %v, want %v", w.FloatRect, want)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestBindPointerFloatMove(t *testing.T) {
	m := twoOutputs()
	run(t, m, "bind-pointer", "Super+Shift+Left", "float-move")
	pb, ok := m.LookupPointerBinding(0x110, ModSuper|ModShift)
	if !ok {
		t.Fatal("float-move pointer binding not stored")
	}
	if pb.Action != PointerActionFloatMove {
		t.Errorf("action = %q, want float-move", pb.Action)
	}
	if len(pb.Command) != 0 {
		t.Errorf("float-move binding got command %v", pb.Command)
	}
	list := run(t, m, "list-bindings")
	if !strings.Contains(list, "Super+Shift+Left") || !strings.Contains(list, "float-move") {
		t.Errorf("list-bindings missing float-move binding:\n%s", list)
	}
	help := run(t, m, "help", "bind-pointer")
	if !strings.Contains(help, "float-move") {
		t.Errorf("help bind-pointer does not mention float-move:\n%s", help)
	}
	if _, err := m.Dispatch([]string{"bind-pointer", "Super+Left", "float-move", "extra"}); err == nil {
		t.Error("bind-pointer accepted extra argument after float-move")
	}
	run(t, m, "unbind-pointer", "Super+Shift+Left")
	if _, ok := m.LookupPointerBinding(0x110, ModSuper|ModShift); ok {
		t.Error("unbind-pointer did not remove float-move binding")
	}
}
