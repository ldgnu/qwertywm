package core

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

func scrollTestModel(n int) *Model {
	m := twoOutputs()
	for id := 10; id < 10+n; id++ {
		m.WindowAdded(WindowID(id))
	}
	return m
}

func TestScrollLayoutGeometry(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1920, H: 1080}
	p := params(func(p *LayoutParams) { p.MainRatio = 0.5 })
	rects, off := arrangeScroll(area, 3, p, 0, -1)
	if off != 0 {
		t.Fatalf("offset = %d, want 0", off)
	}
	want := []Rect{
		{X: 0, Y: 0, W: 960, H: 1080},
		{X: 960, Y: 0, W: 960, H: 1080},
		{X: 1920, Y: 0, W: 960, H: 1080},
	}
	if len(rects) != len(want) {
		t.Fatalf("got %d rects, want %d", len(rects), len(want))
	}
	for i := range want {
		if rects[i] != want[i] {
			t.Errorf("rect[%d] = %v, want %v", i, rects[i], want[i])
		}
	}
}

func TestScrollLayoutGaps(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	p := params(func(p *LayoutParams) {
		p.MainRatio = 0.5
		p.InnerGap = 10
		p.OuterGap = 20
	})
	rects, _ := arrangeScroll(area, 3, p, 0, -1)
	colW := int32(480) // (1000 - 2*20) * 0.5
	usableX := int32(20)
	for i, r := range rects {
		wantX := usableX + int32(i)*(colW+10)
		if r.X != wantX || r.W != colW || r.Y != 20 || r.H != 560 {
			t.Errorf("rect[%d] = %v, want x=%d w=%d y=20 h=560", i, r, wantX, colW)
		}
	}
}

func TestScrollFocusRevealsColumn(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1920, H: 1080}
	p := params(func(p *LayoutParams) { p.MainRatio = 0.5 })
	rects, off := arrangeScroll(area, 4, p, 0, 2)
	if off != 960 {
		t.Fatalf("offset = %d, want 960 (minimal reveal)", off)
	}
	focused := rects[2]
	if !area.ContainsRect(focused) {
		t.Errorf("focused column %v not inside area %v", focused, area)
	}
	// Columns never overlap each other.
	for i := range rects {
		for j := i + 1; j < len(rects); j++ {
			if rects[i].Overlaps(rects[j]) {
				t.Errorf("rect[%d]=%v overlaps rect[%d]=%v", i, rects[i], j, rects[j])
			}
		}
	}
}

func TestScrollOffsetClamped(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1920, H: 1080}
	p := params(func(p *LayoutParams) { p.MainRatio = 0.5 })
	s := scrollLayoutMetrics(area, 4, p)
	if got := s.maxOffset(); got != 1920 {
		t.Fatalf("maxOffset = %d, want 1920", got)
	}
	if got := s.clampOffset(99999); got != 1920 {
		t.Errorf("clampOffset(99999) = %d, want 1920", got)
	}
	if got := s.clampOffset(-50); got != 0 {
		t.Errorf("clampOffset(-50) = %d, want 0", got)
	}
	// Fewer columns than fit: the strip never scrolls.
	s2 := scrollLayoutMetrics(area, 2, p)
	if got := s2.maxOffset(); got != 0 {
		t.Errorf("maxOffset with 2 columns = %d, want 0", got)
	}
}

func TestScrollFocusCommandMovesAndPersists(t *testing.T) {
	m := scrollTestModel(4)
	run(t, m, "layout", "scroll")
	ws := m.Workspaces["1"]
	ws.Params.MainRatio = 0.5
	run(t, m, "scroll", "reset")
	// Start at the first column, then walk right: column 1 already fits in
	// the viewport, so the offset stays 0 until the strip needs to scroll.
	run(t, m, "focus", "main")
	if ws.ScrollOffset != 0 {
		t.Fatalf("offset after focus main = %d, want 0", ws.ScrollOffset)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 11 || ws.ScrollOffset != 0 {
		t.Fatalf("focus right: focus=%d offset=%d, want 11/0", ws.Focus, ws.ScrollOffset)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 12 || ws.ScrollOffset != 960 {
		t.Fatalf("focus right again: focus=%d offset=%d, want 12/960", ws.Focus, ws.ScrollOffset)
	}
	run(t, m, "focus", "right")
	if ws.Focus != 13 || ws.ScrollOffset != 1920 {
		t.Fatalf("focus right to end: focus=%d offset=%d, want 13/1920", ws.Focus, ws.ScrollOffset)
	}
	// At the right edge, focus right is a no-op.
	run(t, m, "focus", "right")
	if ws.Focus != 13 || ws.ScrollOffset != 1920 {
		t.Errorf("focus right at edge: focus=%d offset=%d, want 13/1920", ws.Focus, ws.ScrollOffset)
	}
	run(t, m, "focus", "left")
	if ws.Focus != 12 || ws.ScrollOffset != 1920 {
		t.Fatalf("focus left: focus=%d offset=%d, want 12/1920 (already visible)", ws.Focus, ws.ScrollOffset)
	}
	run(t, m, "focus", "left")
	if ws.Focus != 11 || ws.ScrollOffset != 960 {
		t.Fatalf("focus left again: focus=%d offset=%d, want 11/960", ws.Focus, ws.ScrollOffset)
	}
	// Center column 1 (window 11): left=960, (960-960)/2=480.
	run(t, m, "scroll", "center")
	if ws.ScrollOffset != 480 {
		t.Errorf("centered offset = %d, want 480", ws.ScrollOffset)
	}
	run(t, m, "scroll", "reset")
	if ws.ScrollOffset != 0 {
		t.Errorf("reset offset = %d, want 0", ws.ScrollOffset)
	}
	run(t, m, "scroll", "offset", "120")
	if ws.ScrollOffset != 120 {
		t.Errorf("offset = %d, want 120", ws.ScrollOffset)
	}
}

func TestScrollResizeChangesColumnWidth(t *testing.T) {
	m := scrollTestModel(3)
	run(t, m, "layout", "scroll")
	ws := m.Workspaces["1"]
	before := ws.Params.MainRatio
	run(t, m, "resize", "left", "96", "px")
	want := before + 96.0/1920.0
	if math.Abs(ws.Params.MainRatio-want) > 1e-9 {
		t.Errorf("MainRatio = %v, want %v", ws.Params.MainRatio, want)
	}
	run(t, m, "resize", "shrink", "width", "20", "ppt")
	if math.Abs(ws.Params.MainRatio-(want-0.2)) > 1e-9 {
		t.Errorf("MainRatio after shrink = %v, want %v", ws.Params.MainRatio, want-0.2)
	}
	// Height resizes are a no-op in the scroll layout.
	run(t, m, "resize", "grow", "height", "50")
	if math.Abs(ws.Params.MainRatio-(want-0.2)) > 1e-9 {
		t.Errorf("height resize changed MainRatio to %v", ws.Params.MainRatio)
	}
}

func TestScrollFloatingAndFullscreenCompatible(t *testing.T) {
	m := scrollTestModel(3)
	run(t, m, "layout", "scroll")
	run(t, m, "toggle-float")
	run(t, m, "toggle-fullscreen")
	arr := m.Arrange()
	out := m.Outputs[1]
	fw := m.FocusedWindow()
	if fw == nil {
		t.Fatal("no focused window")
	}
	p := arr.Placements[fw.ID]
	if !p.Visible || p.Rect != out.Rect {
		t.Errorf("fullscreen placement = %+v, want visible at %v", p, out.Rect)
	}
	if len(arr.Order) == 0 {
		t.Error("empty render order")
	}
	// Leaving fullscreen puts the floating window back in the float layer
	// without disturbing the tiled columns.
	run(t, m, "toggle-fullscreen")
	arr = m.Arrange()
	tiled := 0
	for _, id := range []WindowID{10, 11} {
		pi := arr.Placements[id]
		if pi.Visible {
			tiled++
		}
	}
	if tiled != 2 {
		t.Errorf("visible tiled columns = %d, want 2", tiled)
	}
}

func TestScrollSnapshotExposesOffset(t *testing.T) {
	m := scrollTestModel(3)
	run(t, m, "layout", "scroll")
	run(t, m, "set", "main-ratio", "0.5")
	run(t, m, "focus", "main")
	run(t, m, "focus", "right")
	run(t, m, "scroll", "offset", "50")
	snap := m.Snapshot()
	found := false
	for _, ws := range snap.Workspaces {
		if ws.Name != "1" {
			continue
		}
		found = true
		if ws.Layout != LayoutScroll {
			t.Errorf("snapshot layout = %q, want scroll", ws.Layout)
		}
		if ws.ScrollOffset != 50 {
			t.Errorf("snapshot scroll_offset = %d, want 50", ws.ScrollOffset)
		}
	}
	if !found {
		t.Fatal("workspace 1 missing from snapshot")
	}
}

// TestScrollPropertyGeometry drives random areas, counts, ratios, gaps and
// offsets through arrangeScroll and checks the layout invariants: positive
// sizes, no overlapping columns, focused column fully visible, and full
// determinism.
func TestScrollPropertyGeometry(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for iter := 0; iter < 2000; iter++ {
		area := Rect{
			X: int32(rng.Intn(400)),
			Y: int32(rng.Intn(300)),
			W: int32(200 + rng.Intn(3000)),
			H: int32(200 + rng.Intn(2000)),
		}
		count := 1 + rng.Intn(12)
		p := params(func(p *LayoutParams) {
			p.MainRatio = 0.1 + rng.Float64()*0.8
			p.InnerGap = int32(rng.Intn(40))
			p.OuterGap = int32(rng.Intn(30))
			p.SmartGaps = rng.Intn(2) == 0
		})
		offset := int32(rng.Intn(6000) - 500)
		focus := rng.Intn(count+1) - 1

		rects, eff := arrangeScroll(area, count, p, offset, focus)
		rects2, eff2 := arrangeScroll(area, count, p, offset, focus)
		if eff != eff2 {
			t.Fatalf("non-deterministic offset: %d vs %d", eff, eff2)
		}
		if len(rects) != count {
			t.Fatalf("count=%d: got %d rects", count, len(rects))
		}
		usable := applyOuterGap(area, p.Clamp().OuterGap)
		if p.Clamp().SmartGaps && count == 1 {
			usable = area
		}
		for i, r := range rects {
			if r != rects2[i] {
				t.Fatalf("non-deterministic rect[%d]: %v vs %v", i, r, rects2[i])
			}
			if r.W < 1 || r.H < 1 {
				t.Fatalf("count=%d area=%v: rect[%d]=%v non-positive", count, area, i, r)
			}
			if r.W > usable.W {
				t.Fatalf("count=%d area=%v: column wider than usable area: %v", count, area, r)
			}
			if r.Y != usable.Y || r.H != usable.H {
				t.Fatalf("rect[%d]=%v not full height of usable %v", i, r, usable)
			}
			for j := i + 1; j < len(rects); j++ {
				if r.Overlaps(rects[j]) {
					t.Fatalf("count=%d area=%v gaps=%d: rect[%d]=%v overlaps rect[%d]=%v",
						count, area, p.InnerGap, i, r, j, rects[j])
				}
			}
		}
		if focus >= 0 && focus < count {
			if !usable.ContainsRect(rects[focus]) {
				t.Fatalf("count=%d area=%v offset=%d: focused column %v not fully visible in %v",
					count, area, offset, rects[focus], usable)
			}
		}
		if eff < 0 || eff > scrollLayoutMetrics(area, count, p).maxOffset() {
			t.Fatalf("effective offset %d out of range", eff)
		}
	}
}

func TestScrollArrangeFocusVisibleAfterWindowClosed(t *testing.T) {
	m := scrollTestModel(4)
	run(t, m, "layout", "scroll")
	ws := m.Workspaces["1"]
	ws.Params.MainRatio = 0.5
	// Focus the last column, scroll there, then close it: the stored offset
	// is now past the strip end and must degrade gracefully.
	run(t, m, "focus", "left")
	m.WindowClosed(13)
	arr := m.Arrange()
	usable := m.Outputs[1].Usable()
	for _, id := range ws.TiledLeaves() {
		r := arr.Placements[id].Rect
		for _, other := range ws.TiledLeaves() {
			if other == id {
				continue
			}
			if r.Overlaps(arr.Placements[other].Rect) {
				t.Errorf("window %d rect %v overlaps %d rect %v", id, r, other, arr.Placements[other].Rect)
			}
		}
	}
	fw := m.FocusedWindow()
	if !usable.ContainsRect(arr.Placements[fw.ID].Rect) {
		t.Errorf("focused window %d rect %v not fully visible after close", fw.ID, arr.Placements[fw.ID].Rect)
	}
	// Arrange must not have mutated the model.
	if got := ws.ScrollOffset; got > scrollLayoutMetrics(usable, len(ws.TiledLeaves()), ws.Params).maxOffset() {
		t.Errorf("Arrange mutated ScrollOffset to %d", got)
	}
}

func TestScrollCommandRequiresScrollLayout(t *testing.T) {
	m := scrollTestModel(2)
	_, err := m.Dispatch([]string{"scroll", "center"})
	if err == nil {
		t.Fatal("scroll center on non-scroll layout: want error")
	}
}

func TestScrollLayoutInCycleAndHelp(t *testing.T) {
	if !ValidLayout(LayoutScroll) {
		t.Fatal("scroll not a valid layout")
	}
	m := scrollTestModel(2)
	out := run(t, m, "help", "layout")
	if !strings.Contains(out, "scroll") {
		t.Errorf("help layout does not mention scroll:\n%s", out)
	}
	run(t, m, "layout", "scroll")
	if got := m.Workspaces["1"].Layout; got != LayoutScroll {
		t.Errorf("layout = %q, want scroll", got)
	}
	run(t, m, "cycle-layout", "scroll,columns,floating")
	if got := m.Workspaces["1"].Layout; got != LayoutColumns {
		t.Errorf("cycle-layout from scroll = %q, want columns", got)
	}
}
