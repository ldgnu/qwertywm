package core

import (
	"fmt"
	"testing"
)

func params(mod ...func(*LayoutParams)) LayoutParams {
	p := DefaultLayoutParams()
	for _, f := range mod {
		f(&p)
	}
	return p
}

func TestTileSingleWindowFillsArea(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1920, H: 1080}
	got := ComputeLayout(LayoutTile, area, 1, params())
	if len(got) != 1 {
		t.Fatalf("got %d rects, want 1", len(got))
	}
	if got[0] != area {
		t.Errorf("single window = %v, want %v", got[0], area)
	}
}

func TestTileTwoWindowsSplitAtRatio(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	got := ComputeLayout(LayoutTile, area, 2, params(func(p *LayoutParams) { p.MainRatio = 0.6 }))
	want := []Rect{
		{X: 0, Y: 0, W: 600, H: 600},
		{X: 600, Y: 0, W: 400, H: 600},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rect[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestTileStackSplitsEvenly(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 900}
	got := ComputeLayout(LayoutTile, area, 4, params(func(p *LayoutParams) { p.MainRatio = 0.5 }))
	// Main: 1 window at 500 wide. Stack: 3 windows at 300 tall each.
	if got[0] != (Rect{X: 0, Y: 0, W: 500, H: 900}) {
		t.Errorf("main = %v", got[0])
	}
	for i, want := range []Rect{
		{X: 500, Y: 0, W: 500, H: 300},
		{X: 500, Y: 300, W: 500, H: 300},
		{X: 500, Y: 600, W: 500, H: 300},
	} {
		if got[i+1] != want {
			t.Errorf("stack[%d] = %v, want %v", i, got[i+1], want)
		}
	}
}

func TestTileMainCount(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 800}
	got := ComputeLayout(LayoutTile, area, 4, params(func(p *LayoutParams) {
		p.MainRatio = 0.5
		p.MainCount = 2
	}))
	// 2 main windows split the left half vertically, 2 stack windows the right.
	if got[0] != (Rect{X: 0, Y: 0, W: 500, H: 400}) || got[1] != (Rect{X: 0, Y: 400, W: 500, H: 400}) {
		t.Errorf("main = %v, %v", got[0], got[1])
	}
	if got[2] != (Rect{X: 500, Y: 0, W: 500, H: 400}) || got[3] != (Rect{X: 500, Y: 400, W: 500, H: 400}) {
		t.Errorf("stack = %v, %v", got[2], got[3])
	}
}

func TestTileMainCountExceedsWindows(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 800}
	got := ComputeLayout(LayoutTile, area, 2, params(func(p *LayoutParams) { p.MainCount = 5 }))
	// All windows are main windows: they split the full area vertically.
	if got[0] != (Rect{X: 0, Y: 0, W: 1000, H: 400}) || got[1] != (Rect{X: 0, Y: 400, W: 1000, H: 400}) {
		t.Errorf("got %v", got)
	}
}

func TestTileMainLocations(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 800}
	cases := []struct {
		loc  MainLocation
		main Rect
	}{
		{MainLeft, Rect{X: 0, Y: 0, W: 500, H: 800}},
		{MainRight, Rect{X: 500, Y: 0, W: 500, H: 800}},
		{MainTop, Rect{X: 0, Y: 0, W: 1000, H: 400}},
		{MainBottom, Rect{X: 0, Y: 400, W: 1000, H: 400}},
	}
	for _, tc := range cases {
		t.Run(string(tc.loc), func(t *testing.T) {
			got := ComputeLayout(LayoutTile, area, 2, params(func(p *LayoutParams) {
				p.MainRatio = 0.5
				p.MainLocation = tc.loc
			}))
			if got[0] != tc.main {
				t.Errorf("main = %v, want %v", got[0], tc.main)
			}
		})
	}
}

func TestTileOffsetOutput(t *testing.T) {
	// An output positioned at x=1920 (to the right of another) must produce
	// rects in its own coordinate space, not at the origin.
	area := Rect{X: 1920, Y: 0, W: 1000, H: 600}
	got := ComputeLayout(LayoutTile, area, 2, params(func(p *LayoutParams) { p.MainRatio = 0.5 }))
	if got[0] != (Rect{X: 1920, Y: 0, W: 500, H: 600}) {
		t.Errorf("main = %v", got[0])
	}
	if got[1] != (Rect{X: 2420, Y: 0, W: 500, H: 600}) {
		t.Errorf("stack = %v", got[1])
	}
}

func TestGaps(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	got := ComputeLayout(LayoutTile, area, 2, params(func(p *LayoutParams) {
		p.MainRatio = 0.5
		p.InnerGap = 10
		p.OuterGap = 20
	}))
	// Usable after outer gap: 40,40 -> 960x560... wait: x=20,y=20,w=960,h=560.
	// Main gets (960-10)*0.5 = 475, stack gets 960-475-10 = 475.
	want0 := Rect{X: 20, Y: 20, W: 475, H: 560}
	want1 := Rect{X: 20 + 475 + 10, Y: 20, W: 475, H: 560}
	if got[0] != want0 {
		t.Errorf("main = %v, want %v", got[0], want0)
	}
	if got[1] != want1 {
		t.Errorf("stack = %v, want %v", got[1], want1)
	}
}

func TestSmartGapsSingleWindow(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	p := params(func(p *LayoutParams) {
		p.InnerGap = 10
		p.OuterGap = 20
		p.SmartGaps = true
	})
	got := ComputeLayout(LayoutTile, area, 1, p)
	if got[0] != area {
		t.Errorf("smart gaps single window = %v, want full area %v", got[0], area)
	}
	// With two windows the gaps come back.
	got = ComputeLayout(LayoutTile, area, 2, p)
	if got[0].X != 20 || got[0].Y != 20 {
		t.Errorf("smart gaps two windows: main = %v, want outer gap applied", got[0])
	}
	// The same smart-gaps rule applies to fibonacci.
	got = ComputeLayout(LayoutFibonacci, area, 1, p)
	if got[0] != area {
		t.Errorf("fibonacci smart gaps single window = %v, want %v", got[0], area)
	}
}

func checkTiledGeometry(t *testing.T, name string, area Rect, got []Rect, cover bool) {
	t.Helper()
	var total int64
	for i, r := range got {
		if r.W < 1 || r.H < 1 {
			t.Errorf("%s: rect[%d] = %v has non-positive size", name, i, r)
			continue
		}
		if !area.ContainsRect(r) {
			t.Errorf("%s: rect[%d] = %v escapes area %v", name, i, r, area)
		}
		total += int64(r.W) * int64(r.H)
		for j := i + 1; j < len(got); j++ {
			if r.Overlaps(got[j]) {
				t.Errorf("%s: rect[%d]=%v overlaps rect[%d]=%v", name, i, r, j, got[j])
			}
		}
	}
	if cover && total != int64(area.W)*int64(area.H) {
		t.Errorf("%s: rects cover %d px, want %d (exact area coverage)", name, total, int64(area.W)*int64(area.H))
	}
}

func TestFibonacciNoGapsGeometry(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	cases := []struct {
		count int
		want  []Rect
	}{
		{1, []Rect{{0, 0, 1000, 600}}},
		{2, []Rect{
			{0, 0, 500, 600},
			{500, 0, 500, 600},
		}},
		{3, []Rect{
			{0, 0, 500, 600},
			{500, 0, 500, 300},
			{500, 300, 500, 300},
		}},
		{4, []Rect{
			{0, 0, 500, 600},
			{500, 0, 500, 300},
			{500, 300, 250, 300},
			{750, 300, 250, 300},
		}},
		{5, []Rect{
			{0, 0, 500, 600},
			{500, 0, 500, 300},
			{500, 300, 250, 300},
			{750, 300, 250, 150},
			{750, 450, 250, 150},
		}},
	}
	for _, tc := range cases {
		name := fmt.Sprintf("n=%d", tc.count)
		got := ComputeLayout(LayoutFibonacci, area, tc.count, params())
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %d rects, want %d", name, len(got), len(tc.want))
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("%s: rect[%d] = %v, want %v", name, i, got[i], tc.want[i])
			}
		}
		checkTiledGeometry(t, "fibonacci/"+name, area, got, true)
	}
}

func TestFibonacciWithGapsGeometry(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	p := params(func(p *LayoutParams) {
		p.InnerGap = 10
		p.OuterGap = 20
	})
	usable := Rect{X: 20, Y: 20, W: 960, H: 560}
	cases := []struct {
		count int
		want  []Rect
	}{
		{1, []Rect{{20, 20, 960, 560}}},
		{2, []Rect{
			{20, 20, 475, 560},
			{505, 20, 475, 560},
		}},
		{3, []Rect{
			{20, 20, 475, 560},
			{505, 20, 475, 275},
			{505, 305, 475, 275},
		}},
		{4, []Rect{
			{20, 20, 475, 560},
			{505, 20, 475, 275},
			{505, 305, 232, 275},
			{747, 305, 233, 275},
		}},
		{5, []Rect{
			{20, 20, 475, 560},
			{505, 20, 475, 275},
			{505, 305, 232, 275},
			{747, 305, 233, 132},
			{747, 447, 233, 133},
		}},
	}
	for _, tc := range cases {
		name := fmt.Sprintf("n=%d", tc.count)
		got := ComputeLayout(LayoutFibonacci, area, tc.count, p)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %d rects, want %d", name, len(got), len(tc.want))
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("%s: rect[%d] = %v, want %v", name, i, got[i], tc.want[i])
			}
		}
		checkTiledGeometry(t, "fibonacci-gaps/"+name, usable, got, false)
	}
}

func TestFibonacciDegenerateGeometry(t *testing.T) {
	// Tiny usable area with gaps that cannot be honored: geometry must
	// degrade deterministically to positive, contained, non-overlapping rects.
	area := Rect{X: 5, Y: 5, W: 40, H: 40}
	p := params(func(p *LayoutParams) {
		p.InnerGap = 10
		p.OuterGap = 5
	})
	usable := Rect{X: 10, Y: 10, W: 30, H: 30}
	got := ComputeLayout(LayoutFibonacci, area, 10, p)
	if len(got) != 10 {
		t.Fatalf("got %d rects, want 10", len(got))
	}
	checkTiledGeometry(t, "fibonacci-degenerate", usable, got, false)
	again := ComputeLayout(LayoutFibonacci, area, 10, p)
	for i := range got {
		if got[i] != again[i] {
			t.Errorf("degenerate fibonacci non-deterministic at %d: %v vs %v", i, got[i], again[i])
		}
	}
	// With zero gaps the same area still tiles exactly.
	p0 := params()
	got = ComputeLayout(LayoutFibonacci, area, 10, p0)
	checkTiledGeometry(t, "fibonacci-zero-gap", area, got, true)
}

func TestFibonacciFallbackNoOverlap(t *testing.T) {
	// Inner gap larger than half the width: dwindle with gaps cannot split,
	// but the zero-gap dwindle must produce a full non-overlapping spiral.
	t.Run("dwindle_degrades_gaps", func(t *testing.T) {
		area := Rect{X: 0, Y: 0, W: 4, H: 30}
		got := ComputeLayout(LayoutFibonacci, area, 5, params(func(p *LayoutParams) {
			p.InnerGap = 20
		}))
		want := []Rect{
			{0, 0, 2, 30},
			{2, 0, 2, 15},
			{2, 15, 1, 15},
			{3, 15, 1, 7},
			{3, 22, 1, 8},
		}
		if len(got) != len(want) {
			t.Fatalf("got %d rects, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("rect[%d] = %v, want %v", i, got[i], want[i])
			}
		}
		checkTiledGeometry(t, "fibonacci/w4h30", area, got, true)
	})

	// Zero-gap dwindle also runs out of whole pixels on a 5x5 area with 10
	// windows; the 2D grid fallback must still cover 25px without overlaps.
	t.Run("grid_fallback", func(t *testing.T) {
		area := Rect{X: 0, Y: 0, W: 5, H: 5}
		got := ComputeLayout(LayoutFibonacci, area, 10, params())
		if len(got) != 10 {
			t.Fatalf("got %d rects, want 10", len(got))
		}
		checkTiledGeometry(t, "fibonacci/w5h5n10", area, got, true)
		again := ComputeLayout(LayoutFibonacci, area, 10, params())
		for i := range got {
			if got[i] != again[i] {
				t.Errorf("grid fallback non-deterministic at %d: %v vs %v", i, got[i], again[i])
			}
		}
	})

	// Gaps larger than both dimensions degrade to the zero-gap dwindle.
	t.Run("small_area_large_gaps", func(t *testing.T) {
		area := Rect{X: 0, Y: 0, W: 20, H: 10}
		got := ComputeLayout(LayoutFibonacci, area, 4, params(func(p *LayoutParams) {
			p.InnerGap = 12
		}))
		checkTiledGeometry(t, "fibonacci/w20h10", area, got, true)
	})
}

func TestFibonacciInsufficientPixels(t *testing.T) {
	// Fewer pixels than windows: cannot place non-overlapping positive rects,
	// but must degrade deterministically inside the area without panics,
	// negative coordinates or out-of-area geometry.
	cases := []struct {
		name  string
		area  Rect
		count int
	}{
		{"1x1_n2", Rect{X: 0, Y: 0, W: 1, H: 1}, 2},
		{"3x1_n4", Rect{X: 0, Y: 0, W: 3, H: 1}, 4},
		{"2x2_n5", Rect{X: 10, Y: 20, W: 2, H: 2}, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputeLayout(LayoutFibonacci, tc.area, tc.count, params())
			if len(got) != tc.count {
				t.Fatalf("got %d rects, want %d", len(got), tc.count)
			}
			for i, r := range got {
				if r.W < 1 || r.H < 1 {
					t.Errorf("rect[%d] = %v has non-positive size", i, r)
				}
				if !tc.area.ContainsRect(r) {
					t.Errorf("rect[%d] = %v escapes area %v", i, r, tc.area)
				}
				if r.X < tc.area.X || r.Y < tc.area.Y {
					t.Errorf("rect[%d] = %v has negative/out-of-origin coords", i, r)
				}
			}
			again := ComputeLayout(LayoutFibonacci, tc.area, tc.count, params())
			for i := range got {
				if got[i] != again[i] {
					t.Errorf("non-deterministic at %d: %v vs %v", i, got[i], again[i])
				}
			}
		})
	}
}

func TestSplitEvenHugeGapNoOverflow(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	const hugeGap int32 = 1_000_000_000
	for _, ax := range []axis{axisX, axisY} {
		got := splitEven(area, 4, ax, hugeGap)
		if len(got) != 4 {
			t.Fatalf("axis %d: got %d rects, want 4", ax, len(got))
		}
		checkTiledGeometry(t, fmt.Sprintf("splitEven/huge/axis%d", ax), area, got, false)
	}
	// The columns layout routes straight through splitEven with the raw gap.
	got := ComputeLayout(LayoutColumns, area, 4, params(func(p *LayoutParams) {
		p.InnerGap = hugeGap
	}))
	checkTiledGeometry(t, "columns/huge-gap", area, got, false)
	// Fibonacci degrades the gap to zero and still returns a clean spiral.
	got = ComputeLayout(LayoutFibonacci, area, 4, params(func(p *LayoutParams) {
		p.InnerGap = hugeGap
	}))
	checkTiledGeometry(t, "fibonacci/huge-gap", area, got, true)
	// The master/stack tile layout must also keep its split inside the area
	// when the inner gap exceeds the output.
	for _, loc := range []MainLocation{MainLeft, MainRight, MainTop, MainBottom} {
		got = ComputeLayout(LayoutTile, area, 4, params(func(p *LayoutParams) {
			p.InnerGap = hugeGap
			p.MainLocation = loc
		}))
		for i, r := range got {
			if r.W < 1 || r.H < 1 || !area.ContainsRect(r) {
				t.Errorf("tile/%s huge gap rect[%d] = %v invalid", loc, i, r)
			}
		}
	}
}

func TestFibonacciWeirdSizeInvariants(t *testing.T) {
	areas := []Rect{
		{0, 0, 1, 1},
		{0, 0, 2, 2},
		{0, 0, 3, 1},
		{0, 0, 1, 5},
		{0, 0, 4, 30},
		{0, 0, 5, 5},
		{0, 0, 20, 10},
		{0, 0, 30, 30},
	}
	for _, area := range areas {
		for count := 1; count <= 12; count++ {
			for _, inner := range []int32{0, 1, 5, 20} {
				for _, outer := range []int32{0, 1, 5, 20} {
					p := LayoutParams{InnerGap: inner, OuterGap: outer}
					name := fmt.Sprintf("%v/n=%d/inner=%d/outer=%d", area, count, inner, outer)
					got := ComputeLayout(LayoutFibonacci, area, count, p)
					if len(got) != count {
						t.Fatalf("%s: got %d rects, want %d", name, len(got), count)
					}
					usable := applyOuterGap(area, outer)
					fits := int64(usable.W)*int64(usable.H) >= int64(count)
					var covered int64
					for i, r := range got {
						if r.W < 1 || r.H < 1 {
							t.Errorf("%s: rect[%d] = %v non-positive", name, i, r)
						}
						if !usable.ContainsRect(r) {
							t.Errorf("%s: rect[%d] = %v escapes usable %v", name, i, r, usable)
						}
						covered += int64(r.W) * int64(r.H)
					}
					if fits {
						for i := range got {
							for j := i + 1; j < len(got); j++ {
								if got[i].Overlaps(got[j]) {
									t.Errorf("%s: rect[%d]=%v overlaps rect[%d]=%v", name, i, got[i], j, got[j])
								}
							}
						}
						if inner == 0 && covered != int64(usable.W)*int64(usable.H) {
							t.Errorf("%s: covered %d px, want %d", name, covered, int64(usable.W)*int64(usable.H))
						}
					}
					again := ComputeLayout(LayoutFibonacci, area, count, p)
					for i := range got {
						if got[i] != again[i] {
							t.Errorf("%s: non-deterministic at %d: %v vs %v", name, i, got[i], again[i])
						}
					}
				}
			}
		}
	}
}

func TestMonocle(t *testing.T) {
	area := Rect{X: 100, Y: 200, W: 800, H: 600}
	got := ComputeLayout(LayoutMonocle, area, 3, params())
	for i, r := range got {
		if r != area {
			t.Errorf("monocle[%d] = %v, want %v", i, r, area)
		}
	}
}

func TestRemainderPixelsAreDistributed(t *testing.T) {
	// 1000 / 3 = 333r1: the union of the stack must still exactly tile the
	// area with no gap and no overlap.
	area := Rect{X: 0, Y: 0, W: 100, H: 1000}
	got := ComputeLayout(LayoutTile, area, 3, params(func(p *LayoutParams) { p.MainCount = 3 }))
	var total int32
	for _, r := range got {
		total += r.H
	}
	if total != 1000 {
		t.Errorf("heights sum to %d, want 1000", total)
	}
	if got[2].Y+got[2].H != 1000 {
		t.Errorf("last window ends at %d, want 1000", got[2].Y+got[2].H)
	}
}

// TestLayoutInvariants sweeps a broad range of inputs and checks the
// properties every layout must uphold regardless of parameters.
func TestLayoutInvariants(t *testing.T) {
	areas := []Rect{
		{0, 0, 1920, 1080},
		{1920, 0, 2560, 1440},
		{-1280, -720, 1280, 720},
		{0, 0, 640, 480},
		{0, 0, 100, 100},
		{0, 0, 30, 30}, // pathologically small
	}
	for _, layout := range []LayoutName{LayoutTile, LayoutMonocle, LayoutFibonacci} {
		for _, area := range areas {
			for count := 1; count <= 10; count++ {
				for _, ratio := range []float64{0.1, 0.5, 0.9} {
					for _, mainCount := range []int{1, 2, 5} {
						for _, loc := range []MainLocation{MainLeft, MainRight, MainTop, MainBottom} {
							for _, gap := range []int32{0, 5} {
								p := LayoutParams{
									MainRatio:    ratio,
									MainCount:    mainCount,
									MainLocation: loc,
									InnerGap:     gap,
									OuterGap:     gap,
								}
								checkLayoutInvariants(t, layout, area, count, p)
							}
						}
					}
				}
			}
		}
	}
}

func checkLayoutInvariants(t *testing.T, layout LayoutName, area Rect, count int, p LayoutParams) {
	t.Helper()
	name := fmt.Sprintf("%s/%v/n=%d/%+v", layout, area, count, p)
	got := ComputeLayout(layout, area, count, p)
	if len(got) != count {
		t.Fatalf("%s: got %d rects, want %d", name, len(got), count)
	}
	for i, r := range got {
		if r.W < 1 || r.H < 1 {
			t.Errorf("%s: rect[%d] = %v has non-positive size", name, i, r)
		}
		if !area.ContainsRect(r) {
			t.Errorf("%s: rect[%d] = %v escapes area %v", name, i, r, area)
		}
	}
	// Tiled windows must not overlap (monocle windows intentionally do).
	if layout != LayoutMonocle && area.W >= int32(count)*2 && area.H >= int32(count)*2 {
		for i := range got {
			for j := i + 1; j < len(got); j++ {
				if got[i].Overlaps(got[j]) {
					t.Errorf("%s: rect[%d]=%v overlaps rect[%d]=%v", name, i, got[i], j, got[j])
				}
			}
		}
	}
	// Determinism.
	again := ComputeLayout(layout, area, count, p)
	for i := range got {
		if got[i] != again[i] {
			t.Errorf("%s: non-deterministic: %v then %v", name, got[i], again[i])
		}
	}
}
