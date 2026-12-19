package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestFloatingLayoutCascadeDeterministicAndPure(t *testing.T) {
	m := twoOutputs()
	m.Borders.Width = 0
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	run(t, m, "layout", "floating")
	if ws.Layout != LayoutFloating {
		t.Fatalf("layout = %q, want floating", ws.Layout)
	}

	before := modelSignature(m)
	arr1 := m.Arrange()
	arr2 := m.Arrange()
	if !reflect.DeepEqual(arr1, arr2) {
		t.Fatal("Arrange not deterministic in floating layout")
	}
	if after := modelSignature(m); after != before {
		t.Error("Arrange mutated the model in floating layout")
	}

	// Two-thirds of 1920x1080 = 1280x720, centered, then offset by idx*32.
	want0 := Rect{X: 320, Y: 180, W: 1280, H: 720}
	want1 := Rect{X: 352, Y: 212, W: 1280, H: 720}
	if got := arr1.Placements[10].Rect; got != want0 {
		t.Errorf("window 10 cascade rect = %v, want %v", got, want0)
	}
	if got := arr1.Placements[11].Rect; got != want1 {
		t.Errorf("window 11 cascade rect = %v, want %v", got, want1)
	}
	if ws.Root == nil || len(ws.TiledLeaves()) != 2 {
		t.Fatal("floating layout removed leaves from the tiling tree")
	}
	for _, id := range []WindowID{10, 11} {
		p := arr1.Placements[id]
		if !p.Visible {
			t.Errorf("window %d not visible", id)
		}
		if p.Tiled != 0 {
			t.Errorf("window %d Tiled edges = %v, want none", id, p.Tiled)
		}
		if p.Border != m.borderFor(ws, id) {
			t.Errorf("window %d border = %+v, want floating border %+v", id, p.Border, m.borderFor(ws, id))
		}
	}
	// Focused window 11 renders on top of the floating layer.
	if len(arr1.Order) == 0 || arr1.Order[len(arr1.Order)-1] != 11 {
		t.Errorf("render order = %v, want focused window 11 last", arr1.Order)
	}
	if !arr1.Placements[11].Focused {
		t.Error("focused placement not marked focused")
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFloatingLayoutUsesFloatRectWhenSet(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	ws := m.Workspaces["1"]
	run(t, m, "layout", "floating")
	w := m.Windows[10]
	w.FloatRect = Rect{X: 100, Y: 150, W: 400, H: 300}
	before := modelSignature(m)
	arr := m.Arrange()
	if got := arr.Placements[10].Rect; got != w.FloatRect {
		t.Errorf("placement = %v, want FloatRect %v", got, w.FloatRect)
	}
	if after := modelSignature(m); after != before {
		t.Error("Arrange mutated the model")
	}
	if ws.Layout != LayoutFloating {
		t.Errorf("layout = %q", ws.Layout)
	}
}

func TestFloatingLayoutPreservesTreeAcrossSwitch(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	m.WindowAdded(12)
	ws := m.Workspaces["1"]
	beforeArr := m.Arrange()
	beforeLeaves := append([]WindowID(nil), ws.TiledLeaves()...)
	root := ws.Root

	run(t, m, "layout", "floating")
	if ws.Root != root {
		t.Error("switching to floating replaced the tree root")
	}
	if got := ws.TiledLeaves(); !reflect.DeepEqual(got, beforeLeaves) {
		t.Errorf("floating leaves = %v, want %v", got, beforeLeaves)
	}
	// Move/resize in floating must not remove leaves from the tree either.
	run(t, m, "move", "right")
	run(t, m, "move", "down", "40")
	run(t, m, "resize", "grow", "width", "50")
	if ws.Root != root {
		t.Error("floating move/resize replaced the tree root")
	}
	if got := ws.TiledLeaves(); !reflect.DeepEqual(got, beforeLeaves) {
		t.Errorf("leaves after floating operations = %v, want %v", got, beforeLeaves)
	}
	if m.Windows[12].Floating {
		t.Error("floating layout marked tree leaf window Floating=true")
	}

	run(t, m, "layout", "splith")
	if ws.Root != root {
		t.Error("switching back to splith replaced the tree root")
	}
	afterArr := m.Arrange()
	for _, id := range beforeLeaves {
		if afterArr.Placements[id].Rect != beforeArr.Placements[id].Rect {
			t.Errorf("window %d rect changed across floating trip: %v != %v",
				id, afterArr.Placements[id].Rect, beforeArr.Placements[id].Rect)
		}
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFloatingLayoutPreservesNestedSplitWhenReturning(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	// Focus window 10 and give it a vertical wrapper: root horizontal
	// [vertical[10,12], 11] after adding 12.
	run(t, m, "focus", "main")
	run(t, m, "split", "v")
	m.WindowAdded(12)
	ws := m.Workspaces["1"]
	if ws.Root == nil || ws.Root.Axis != AxisHorizontal || len(ws.Root.Children) != 2 || ws.Root.Children[0].Axis != AxisVertical {
		t.Fatalf("setup tree = %+v", ws.Root)
	}
	before := m.Arrange()
	run(t, m, "layout", "floating")
	run(t, m, "move", "left", "15")
	run(t, m, "resize", "grow", "height", "30")
	run(t, m, "layout", "splith")
	after := m.Arrange()
	for _, id := range ws.TiledLeaves() {
		if after.Placements[id].Rect != before.Placements[id].Rect {
			t.Errorf("window %d rect after floating round-trip = %v, want %v",
				id, after.Placements[id].Rect, before.Placements[id].Rect)
		}
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFloatingLayoutMoveAndResizeOperateOnFloatRect(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	run(t, m, "layout", "floating")
	// Focus 11; its default cascade rect is 2/3 centered + 32px.
	w := m.Windows[11]
	if w.FloatRect.Empty() {
		// FloatRect stays empty until an operation initializes it.
	}

	run(t, m, "move", "left")
	want := floatingCascadeRect(Rect{X: 0, Y: 0, W: 1920, H: 1080}, 1)
	want.X -= FloatMoveStep
	if w.FloatRect != want {
		t.Errorf("after move left: FloatRect = %v, want %v", w.FloatRect, want)
	}
	if w.Floating {
		t.Error("move turned floating-layout leaf into Floating=true")
	}
	if leaf, _ := findLeaf(ws.Root, 11); leaf == nil {
		t.Error("move removed leaf from tree")
	}

	before := w.FloatRect
	run(t, m, "move", "down", "30")
	if w.FloatRect != (Rect{X: before.X, Y: before.Y + 30, W: before.W, H: before.H}) {
		t.Errorf("move down 30: %v", w.FloatRect)
	}
	if w.Floating {
		t.Error("move px turned floating-layout leaf into Floating=true")
	}

	before = w.FloatRect
	run(t, m, "resize", "grow", "width", "20")
	if w.FloatRect.W != before.W+20 || w.FloatRect.H != before.H {
		t.Errorf("resize grow width: %v, want from %v", w.FloatRect, before)
	}
	run(t, m, "resize", "shrink", "height", "10")
	if w.FloatRect.H != before.H-10 {
		t.Errorf("resize shrink height: %v", w.FloatRect)
	}
	before = w.FloatRect
	run(t, m, "resize", "left", "25")
	if w.FloatRect.X != before.X-25 || w.FloatRect.W != before.W+25 {
		t.Errorf("resize left 25: %v, want from %v", w.FloatRect, before)
	}
	run(t, m, "resize", "right", "15")
	if w.FloatRect.W != before.W+25+15 {
		t.Errorf("resize right 15: %v", w.FloatRect)
	}
	run(t, m, "snap", "left")
	if w.FloatRect.X != 0 {
		t.Errorf("snap left X = %d, want 0", w.FloatRect.X)
	}
	if w.Floating {
		t.Error("resize/snap turned floating-layout leaf into Floating=true")
	}
	if got := ws.TiledLeaves(); len(got) != 2 {
		t.Errorf("leaves after operations = %v, want 2", got)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFloatingLayoutPointerOpKeepsTree(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	run(t, m, "layout", "floating")
	start := floatingCascadeRect(Rect{X: 0, Y: 0, W: 1920, H: 1080}, 1)

	if !m.StartPointerOp(11, PointerActionMove) {
		t.Fatal("StartPointerOp failed in floating layout")
	}
	w := m.Windows[11]
	if w.Floating {
		t.Fatal("StartPointerOp marked floating-layout leaf Floating=true")
	}
	if leaf, _ := findLeaf(ws.Root, 11); leaf == nil {
		t.Fatal("StartPointerOp removed leaf from tree")
	}
	if w.FloatRect != start {
		t.Errorf("initial pointer rect = %v, want cascade %v", w.FloatRect, start)
	}
	m.PointerOpDelta(40, -20)
	if w.FloatRect != (Rect{X: start.X + 40, Y: start.Y - 20, W: start.W, H: start.H}) {
		t.Errorf("after drag: %v", w.FloatRect)
	}
	m.EndPointerOp()

	if !m.StartPointerOp(10, PointerActionResize) {
		t.Fatal("StartPointerOp resize failed in floating layout")
	}
	r0 := m.Windows[10].FloatRect
	m.PointerOpDelta(50, 60)
	if m.Windows[10].FloatRect != (Rect{X: r0.X, Y: r0.Y, W: r0.W + 50, H: r0.H + 60}) {
		t.Errorf("after resize drag: %v, want from %v", m.Windows[10].FloatRect, r0)
	}
	if m.Windows[10].Floating || m.Windows[11].Floating {
		t.Error("pointer ops marked floating-layout leaves Floating=true")
	}
	if got := ws.TiledLeaves(); len(got) != 2 {
		t.Errorf("leaves after pointer ops = %v", got)
	}
	m.EndPointerOp()
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestFloatingLayoutToggleFloatStillWorksAndFocusUsesArrangement(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	ws := m.Workspaces["1"]
	run(t, m, "layout", "floating")
	// Give the windows disjoint rects so directional focus can resolve.
	m.Windows[10].FloatRect = Rect{X: 0, Y: 0, W: 400, H: 400}
	m.Windows[11].FloatRect = Rect{X: 800, Y: 0, W: 400, H: 400}
	run(t, m, "focus", "prev")
	if ws.Focus != 10 {
		t.Fatalf("focus prev = %d, want 10", ws.Focus)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 11 {
		t.Errorf("focus right = %d, want 11", ws.Focus)
	}

	run(t, m, "layout", "splith")
	run(t, m, "layout", "floating")
	// toggle-float retains its normal meaning: it moves the leaf to the
	// workspace's floating list.
	run(t, m, "toggle-float")
	if !m.Windows[11].Floating {
		t.Error("toggle-float did not float the focused window")
	}
	if leaf, _ := findLeaf(ws.Root, 11); leaf != nil {
		t.Error("toggle-float left a floating window in the tiling tree")
	}
	run(t, m, "toggle-float")
	if m.Windows[11].Floating {
		t.Error("second toggle-float did not return window to tiled state")
	}
	if leaf, _ := findLeaf(ws.Root, 11); leaf == nil {
		t.Error("second toggle-float did not reinsert leaf")
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestExtendedLayoutsAcceptedEverywhere(t *testing.T) {
	for _, name := range []string{"fibonacci", "columns", "floating"} {
		m := twoOutputs()
		m.WindowAdded(10)
		ws := m.Workspaces["1"]
		run(t, m, "layout", name)
		if ws.Layout != LayoutName(name) {
			t.Errorf("layout %s -> %s", name, ws.Layout)
		}
		run(t, m, "set-layout", name)
		if ws.Layout != LayoutName(name) {
			t.Errorf("set-layout %s -> %s", name, ws.Layout)
		}
		run(t, m, "set-layout", "splith")
		run(t, m, "layout", "toggle", "splith", name)
		if ws.Layout != LayoutName(name) {
			t.Errorf("layout toggle splith %s -> %s", name, ws.Layout)
		}
		run(t, m, "set-layout", "splith")
		run(t, m, "cycle-layout", "splith,"+name)
		if ws.Layout != LayoutName(name) {
			t.Errorf("cycle-layout splith,%s -> %s", name, ws.Layout)
		}
		if err := checkInvariants(m); err != nil {
			t.Fatalf("%s invariants: %v", name, err)
		}
	}
	m := twoOutputs()
	_, err := m.Dispatch([]string{"layout", "toggle", "bogus"})
	if err == nil || !strings.Contains(err.Error(), "fibonacci") || !strings.Contains(err.Error(), "floating") {
		t.Errorf("invalid layout error does not list extended layouts: %v", err)
	}
}
