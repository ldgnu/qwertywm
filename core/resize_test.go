package core

import (
	"math"
	"testing"
)

func TestParseResizeAmount(t *testing.T) {
	cases := []struct {
		args   []string
		amount int32
		unit   ResizeUnit
		ok     bool
	}{
		{[]string{"10"}, 10, ResizePx, true},
		{[]string{"-20"}, -20, ResizePx, true},
		{[]string{"10px"}, 10, ResizePx, true},
		{[]string{"-10px"}, -10, ResizePx, true},
		{[]string{"10", "px"}, 10, ResizePx, true},
		{[]string{"10ppt"}, 10, ResizePpt, true},
		{[]string{"-5ppt"}, -5, ResizePpt, true},
		{[]string{"10", "ppt"}, 10, ResizePpt, true},
		{[]string{}, 0, ResizePx, false},
		{[]string{"abc"}, 0, ResizePx, false},
		{[]string{"10", "foo"}, 0, ResizePx, false},
		{[]string{"10", "px", "extra"}, 0, ResizePx, false},
		{[]string{"10px", "px"}, 0, ResizePx, false},
		{[]string{"px"}, 0, ResizePx, false},
	}
	for _, tc := range cases {
		amount, unit, ok := parseResizeAmount(tc.args)
		if ok != tc.ok {
			t.Errorf("parseResizeAmount(%v) ok=%v, want %v", tc.args, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if amount != tc.amount || unit != tc.unit {
			t.Errorf("parseResizeAmount(%v) = %d/%v, want %d/%v",
				tc.args, amount, unit, tc.amount, tc.unit)
		}
	}
}

func TestResizeTiledPptAndPx(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	// Root horizontal [10,11], focus 11 (right, index 1).
	if ws.Root.Weights[0] != 0.5 || ws.Root.Weights[1] != 0.5 {
		t.Fatalf("setup weights = %v", ws.Root.Weights)
	}
	run(t, m, "resize", "grow", "width", "10ppt")
	if math.Abs(ws.Root.Weights[0]-0.4) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.6) > 1e-9 {
		t.Errorf("after grow width 10ppt: weights = %v, want [0.4 0.6]", ws.Root.Weights)
	}
	run(t, m, "resize", "shrink", "width", "10", "ppt")
	if math.Abs(ws.Root.Weights[0]-0.5) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.5) > 1e-9 {
		t.Errorf("after shrink width 10 ppt: weights = %v, want [0.5 0.5]", ws.Root.Weights)
	}
	run(t, m, "resize", "grow", "width", "100")
	delta := 100.0 / 1920.0
	if math.Abs(ws.Root.Weights[0]-(0.5-delta)) > 1e-9 || math.Abs(ws.Root.Weights[1]-(0.5+delta)) > 1e-9 {
		t.Errorf("after grow width 100px: weights = %v, want [%v %v]", ws.Root.Weights, 0.5-delta, 0.5+delta)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestResizeTiledPxAccountsForGaps(t *testing.T) {
	m := twoOutputs()
	run(t, m, "set", "gaps", "10", "20")
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	// Usable width 1880, inner gap 10, 2 children => avail 1870.
	run(t, m, "resize", "grow", "width", "100px")
	delta := 100.0 / 1870.0
	if math.Abs(ws.Root.Weights[0]-(0.5-delta)) > 1e-9 || math.Abs(ws.Root.Weights[1]-(0.5+delta)) > 1e-9 {
		t.Errorf("gapped weights = %v, want [%v %v]", ws.Root.Weights, 0.5-delta, 0.5+delta)
	}
}

func TestResizeTiledThreeChildrenNeighborSelection(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 12; id++ {
		m.WindowAdded(id)
	}
	ws := m.Workspaces["1"]
	run(t, m, "focus", "main") // 10
	run(t, m, "focus", "next") // 11 (middle)
	if ws.Focus != 11 {
		t.Fatalf("setup focus = %d, want 11", ws.Focus)
	}
	// grow takes from right neighbor (index 2).
	run(t, m, "resize", "grow", "width", "10ppt")
	w := ws.Root.Weights
	if math.Abs(w[0]-1.0/3) > 1e-9 || math.Abs(w[1]-(1.0/3+0.1)) > 1e-9 || math.Abs(w[2]-(1.0/3-0.1)) > 1e-9 {
		t.Errorf("grow middle weights = %v", w)
	}
	// reset weights; resize left takes from left neighbor (index 0).
	ws.Root.Weights = []float64{1.0 / 3, 1.0 / 3, 1.0 / 3}
	run(t, m, "resize", "left", "10ppt")
	w = ws.Root.Weights
	if math.Abs(w[0]-(1.0/3-0.1)) > 1e-9 || math.Abs(w[1]-(1.0/3+0.1)) > 1e-9 || math.Abs(w[2]-1.0/3) > 1e-9 {
		t.Errorf("resize left middle weights = %v", w)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestResizeTiledClampMinWeightAndNoop(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	// Focus 11 (right/index1). Shrink hugely: focused clamps to minWeight(2)=0.05.
	run(t, m, "resize", "shrink", "width", "100000")
	if math.Abs(ws.Root.Weights[0]-0.95) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.05) > 1e-9 {
		t.Fatalf("clamped weights = %v, want [0.95 0.05]", ws.Root.Weights)
	}
	m.ClearChanged()
	run(t, m, "resize", "shrink", "width", "100000")
	if m.Changed() {
		t.Errorf("clamped no-op resize marked changed")
	}
	run(t, m, "resize", "grow", "width", "100000")
	if math.Abs(ws.Root.Weights[0]-0.05) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.95) > 1e-9 {
		t.Errorf("reverse clamp weights = %v, want [0.05 0.95]", ws.Root.Weights)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestResizeTiledNoAncestorAndOverlapLayoutsNoop(t *testing.T) {
	// Single tiled window: no ancestor container for any axis.
	m := twoOutputs()
	m.WindowAdded(10)
	m.ClearChanged()
	run(t, m, "resize", "grow", "width", "10")
	if m.Changed() {
		t.Errorf("resize without ancestor marked changed")
	}

	// Horizontal pair has no vertical ancestor for height/up/down.
	m2 := twoOutputs()
	m2.WindowAdded(10)
	m2.WindowAdded(11)
	m2.ClearChanged()
	run(t, m2, "resize", "grow", "height", "10")
	if m2.Changed() {
		t.Errorf("resize height on horizontal tree marked changed")
	}
	m2.ClearChanged()
	run(t, m2, "resize", "up", "10")
	if m2.Changed() {
		t.Errorf("resize up on horizontal tree marked changed")
	}

	// Overlap layouts have no visible split to resize.
	for _, layout := range []string{"monocle", "stacking", "tabbed"} {
		m3 := twoOutputs()
		m3.WindowAdded(10)
		m3.WindowAdded(11)
		run(t, m3, "layout", layout)
		m3.ClearChanged()
		run(t, m3, "resize", "grow", "width", "10")
		if m3.Changed() {
			t.Errorf("%s: resize marked changed", layout)
		}
	}
}

func TestResizeContainerTarget(t *testing.T) {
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
		t.Fatalf("setup FocusContainer = %d", ws.FocusContainer)
	}
	// Width resize on focused container resizes it against its left sibling
	// in the root horizontal container.
	run(t, m, "resize", "grow", "width", "10ppt")
	if math.Abs(ws.Root.Weights[0]-0.4) > 1e-9 || math.Abs(ws.Root.Weights[1]-0.6) > 1e-9 {
		t.Errorf("root weights = %v, want [0.4 0.6]", ws.Root.Weights)
	}
	if math.Abs(inner.Weights[0]-0.5) > 1e-9 || math.Abs(inner.Weights[1]-0.5) > 1e-9 {
		t.Errorf("inner weights changed unexpectedly: %v", inner.Weights)
	}
	if ws.FocusContainer != inner.ID {
		t.Errorf("FocusContainer = %d, want %d", ws.FocusContainer, inner.ID)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestResizeFloatingCenterAndEdges(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	run(t, m, "toggle-float")
	w := m.Windows[10]
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}

	run(t, m, "resize", "grow", "width", "100")
	if w.FloatRect != (Rect{X: 50, Y: 100, W: 500, H: 300}) {
		t.Errorf("grow width 100 on floating = %v", w.FloatRect)
	}
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}
	run(t, m, "resize", "shrink", "height", "10ppt")
	if w.FloatRect != (Rect{X: 100, Y: 115, W: 400, H: 270}) {
		t.Errorf("shrink height 10ppt on floating = %v", w.FloatRect)
	}

	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}
	run(t, m, "resize", "left", "50px")
	if w.FloatRect != (Rect{X: 50, Y: 100, W: 450, H: 300}) {
		t.Errorf("resize left 50 on floating = %v", w.FloatRect)
	}
	run(t, m, "resize", "up", "50")
	if w.FloatRect != (Rect{X: 50, Y: 50, W: 450, H: 350}) {
		t.Errorf("resize up 50 on floating = %v", w.FloatRect)
	}
	run(t, m, "resize", "down", "-100")
	if w.FloatRect != (Rect{X: 50, Y: 50, W: 450, H: 250}) {
		t.Errorf("resize down -100 on floating = %v", w.FloatRect)
	}
	run(t, m, "resize", "right", "-50px")
	if w.FloatRect != (Rect{X: 50, Y: 50, W: 400, H: 250}) {
		t.Errorf("resize right -50 on floating = %v", w.FloatRect)
	}

	// Hints clamp directional and centered resizes.
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}
	m.WindowDimensionsHint(10, 200, 150, 500, 0)
	run(t, m, "resize", "grow", "width", "10000")
	if w.FloatRect != (Rect{X: 50, Y: 100, W: 500, H: 300}) {
		t.Errorf("max width clamp = %v", w.FloatRect)
	}
	w.FloatRect = Rect{X: 100, Y: 100, W: 400, H: 300}
	run(t, m, "resize", "up", "-10000")
	if w.FloatRect != (Rect{X: 100, Y: 250, W: 400, H: 150}) {
		t.Errorf("min height clamp = %v", w.FloatRect)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestResizeUsageErrors(t *testing.T) {
	m := twoOutputs()
	for _, bad := range [][]string{
		{"resize"},
		{"resize", "grow"},
		{"resize", "grow", "width"},
		{"resize", "grow", "bogus", "10"},
		{"resize", "grow", "width", "abc"},
		{"resize", "grow", "width", "10", "foo"},
		{"resize", "left"},
		{"resize", "left", "abc"},
		{"resize", "bogus", "10"},
		{"resize", "horizontal", "abc"},
	} {
		if _, err := m.Dispatch(bad); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", bad)
		}
	}
}

func TestResizePropertyWeightsStayValid(t *testing.T) {
	m := twoOutputs()
	for id := WindowID(10); id <= 14; id++ {
		m.WindowAdded(id)
	}
	ops := [][]string{
		{"resize", "grow", "width", "10"},
		{"resize", "shrink", "width", "5", "ppt"},
		{"resize", "left", "20", "px"},
		{"resize", "right", "10", "ppt"},
		{"resize", "grow", "width", "99999"},
		{"resize", "left", "99999", "ppt"},
		{"resize", "shrink", "width", "5px"},
		{"layout", "toggle", "split"},
		{"resize", "grow", "height", "15", "px"},
		{"resize", "shrink", "height", "10ppt"},
		{"resize", "up", "5", "ppt"},
		{"resize", "down", "30"},
		{"resize", "grow", "height", "99999"},
		{"layout", "toggle", "split"},
		{"resize", "grow", "width", "7", "ppt"},
	}
	for i, op := range ops {
		run(t, m, op...)
		if err := checkInvariants(m); err != nil {
			t.Fatalf("op %d %v: invariants: %v", i, op, err)
		}
	}
	ws := m.Workspaces["1"]
	if len(ws.Root.Weights) != 5 {
		t.Fatalf("root children = %d, want 5", len(ws.Root.Weights))
	}
	var sum float64
	for _, w := range ws.Root.Weights {
		sum += w
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Errorf("weights sum = %v, want 1", sum)
	}
}
