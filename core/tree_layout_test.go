package core

import (
	"fmt"
	"testing"
)

func treeParams(mod ...func(*LayoutParams)) LayoutParams {
	p := DefaultLayoutParams()
	for _, f := range mod {
		f(&p)
	}
	return p
}

func TestTreeLayoutSingleAndEmpty(t *testing.T) {
	area := Rect{X: 10, Y: 20, W: 1000, H: 600}
	if got := ComputeTreeLayout(nil, area, treeParams(), nil); len(got) != 0 {
		t.Errorf("nil root layout = %v, want empty", got)
	}
	leaf := newLeaf(1, 7)
	got := ComputeTreeLayout(leaf, area, treeParams(), nil)
	if got[7] != area {
		t.Errorf("single leaf = %v, want %v", got[7], area)
	}
	// Skipped single leaf produces no rects.
	got = ComputeTreeLayout(leaf, area, treeParams(), map[WindowID]bool{7: true})
	if len(got) != 0 {
		t.Errorf("skipped single leaf = %v, want empty", got)
	}
}

func TestTreeLayoutEqualColumns(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	children := []*Node{newLeaf(2, 1), newLeaf(3, 2), newLeaf(4, 3)}
	root := newContainer(1, AxisHorizontal, children, []float64{1.0 / 3, 1.0 / 3, 1.0 / 3})
	got := ComputeTreeLayout(root, area, treeParams(), nil)
	want := map[WindowID]Rect{
		1: {X: 0, Y: 0, W: 333, H: 600},
		2: {X: 333, Y: 0, W: 334, H: 600},
		3: {X: 667, Y: 0, W: 333, H: 600},
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("window %d = %v, want %v", id, got[id], w)
		}
	}
}

func TestTreeLayoutVerticalAndNested(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 900}
	// root horizontal: 0.5, 0.5; right child vertical: 0.5, 0.5
	root := newContainer(1, AxisHorizontal,
		[]*Node{newLeaf(2, 1), newContainer(3, AxisVertical, []*Node{newLeaf(4, 2), newLeaf(5, 3)}, []float64{0.5, 0.5})},
		[]float64{0.5, 0.5})
	got := ComputeTreeLayout(root, area, treeParams(), nil)
	if got[1] != (Rect{X: 0, Y: 0, W: 500, H: 900}) {
		t.Errorf("left = %v", got[1])
	}
	if got[2] != (Rect{X: 500, Y: 0, W: 500, H: 450}) {
		t.Errorf("right top = %v", got[2])
	}
	if got[3] != (Rect{X: 500, Y: 450, W: 500, H: 450}) {
		t.Errorf("right bottom = %v", got[3])
	}
}

func TestTreeLayoutGapsPerContainer(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	root := newContainer(1, AxisHorizontal,
		[]*Node{newLeaf(2, 1), newLeaf(3, 2), newLeaf(4, 3)},
		[]float64{1.0 / 3, 1.0 / 3, 1.0 / 3})
	p := treeParams(func(p *LayoutParams) { p.OuterGap = 20; p.InnerGap = 10 })
	got := ComputeTreeLayout(root, area, p, nil)
	// usable = 960x560 at 20,20; avail = 960 - 20 = 940.
	if got[1] != (Rect{X: 20, Y: 20, W: 313, H: 560}) {
		t.Errorf("child 1 = %v", got[1])
	}
	if got[2] != (Rect{X: 343, Y: 20, W: 314, H: 560}) {
		t.Errorf("child 2 = %v", got[2])
	}
	if got[3] != (Rect{X: 667, Y: 20, W: 313, H: 560}) {
		t.Errorf("child 3 = %v", got[3])
	}
}

func TestTreeLayoutGapsNested(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	root := newContainer(1, AxisHorizontal,
		[]*Node{newLeaf(2, 1), newContainer(3, AxisVertical, []*Node{newLeaf(4, 2), newLeaf(5, 3)}, []float64{0.5, 0.5})},
		[]float64{0.5, 0.5})
	p := treeParams(func(p *LayoutParams) { p.InnerGap = 10 })
	got := ComputeTreeLayout(root, area, p, nil)
	// root avail = 1000-10=990; left 495, right 495; right starts at 505.
	if got[1] != (Rect{X: 0, Y: 0, W: 495, H: 600}) {
		t.Errorf("left = %v", got[1])
	}
	// vertical avail = 600-10=590; top 295, bottom 295 at y=305.
	if got[2] != (Rect{X: 505, Y: 0, W: 495, H: 295}) {
		t.Errorf("right top = %v", got[2])
	}
	if got[3] != (Rect{X: 505, Y: 305, W: 495, H: 295}) {
		t.Errorf("right bottom = %v", got[3])
	}
}

func TestTreeLayoutSmartGaps(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	root := newContainer(1, AxisHorizontal,
		[]*Node{newLeaf(2, 1), newLeaf(3, 2)}, []float64{0.5, 0.5})
	p := treeParams(func(p *LayoutParams) {
		p.InnerGap = 10
		p.OuterGap = 20
		p.SmartGaps = true
	})
	// Two active leaves: gaps stay.
	got := ComputeTreeLayout(root, area, p, nil)
	if got[1].X != 20 || got[1].Y != 20 {
		t.Errorf("two leaves should keep outer gap: %v", got[1])
	}
	// Skip one leaf: one active leaf => smart gaps drop both gaps.
	got = ComputeTreeLayout(root, area, p, map[WindowID]bool{2: true})
	if got[1] != (Rect{X: 0, Y: 0, W: 1000, H: 600}) {
		t.Errorf("remaining leaf with smart gaps = %v", got[1])
	}
	if _, ok := got[2]; ok {
		t.Errorf("skipped leaf got a rect: %v", got[2])
	}
}

func TestTreeLayoutSkipRenormalizesWeights(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	root := newContainer(1, AxisHorizontal,
		[]*Node{newLeaf(2, 1), newLeaf(3, 2), newLeaf(4, 3)},
		[]float64{0.2, 0.3, 0.5})
	got := ComputeTreeLayout(root, area, treeParams(), map[WindowID]bool{1: true})
	// Active weights 0.3 and 0.5 renormalize to 3/8 and 5/8.
	if got[2] != (Rect{X: 0, Y: 0, W: 375, H: 600}) {
		t.Errorf("window 2 = %v", got[2])
	}
	if got[3] != (Rect{X: 375, Y: 0, W: 625, H: 600}) {
		t.Errorf("window 3 = %v", got[3])
	}
	if _, ok := got[1]; ok {
		t.Errorf("skipped window got rect")
	}
}

func TestTreeLayoutManyChildrenAndCoverage(t *testing.T) {
	area := Rect{X: 0, Y: 0, W: 1000, H: 600}
	for n := 2; n <= 20; n++ {
		children := make([]*Node, n)
		weights := make([]float64, n)
		for i := 0; i < n; i++ {
			children[i] = newLeaf(NodeID(i+2), WindowID(i+1))
			weights[i] = 1
		}
		root := newContainer(1, AxisHorizontal, children, weights)
		normalizeWeights(root.Weights)
		got := ComputeTreeLayout(root, area, treeParams(), nil)
		if len(got) != n {
			t.Fatalf("n=%d got %d rects", n, len(got))
		}
		var total int32
		for i := 1; i <= n; i++ {
			r, ok := got[WindowID(i)]
			if !ok {
				t.Fatalf("n=%d missing window %d", n, i)
			}
			if r.W < 1 || r.H < 1 {
				t.Errorf("n=%d window %d has non-positive size %v", n, i, r)
			}
			if !area.ContainsRect(r) {
				t.Errorf("n=%d window %d escapes area: %v", n, i, r)
			}
			total += r.W
			for j := i + 1; j <= n; j++ {
				if r.Overlaps(got[WindowID(j)]) {
					t.Errorf("n=%d windows %d and %d overlap", n, i, j)
				}
			}
		}
		if total != area.W {
			t.Errorf("n=%d widths sum %d, want %d", n, total, area.W)
		}
	}
}

func TestTreeLayoutSmallAreasDoNotPanic(t *testing.T) {
	areas := []Rect{
		{0, 0, 0, 0},
		{0, 0, 1, 1},
		{0, 0, 5, 5},
		{0, 0, 30, 30},
		{-100, -100, 20, 20},
	}
	root := newContainer(1, AxisHorizontal, []*Node{
		newLeaf(2, 1),
		newContainer(3, AxisVertical, []*Node{newLeaf(4, 2), newLeaf(5, 3), newLeaf(6, 4)}, []float64{1.0 / 3, 1.0 / 3, 1.0 / 3}),
	}, []float64{0.4, 0.6})
	for _, area := range areas {
		for _, p := range []LayoutParams{
			treeParams(),
			treeParams(func(p *LayoutParams) { p.InnerGap = 10; p.OuterGap = 10 }),
		} {
			got := ComputeTreeLayout(root, area, p, nil)
			if len(got) != 4 {
				t.Errorf("area %v params %+v: got %d rects, want 4", area, p, len(got))
			}
			for id, r := range got {
				if !area.Empty() && (r.W < 1 || r.H < 1) {
					t.Errorf("area %v params %+v window %d has invalid size %v", area, p, id, r)
				}
				if r.W < 0 || r.H < 0 {
					t.Errorf("area %v window %d has negative size %v", area, id, r)
				}
			}
		}
	}
}

func TestTreeLayoutDeterministicAndIdempotent(t *testing.T) {
	root := newContainer(1, AxisHorizontal, []*Node{
		newLeaf(2, 1),
		newContainer(3, AxisVertical, []*Node{newLeaf(4, 2), newLeaf(5, 3)}, []float64{0.3, 0.7}),
	}, []float64{0.25, 0.75})
	area := Rect{X: 13, Y: 7, W: 997, H: 613}
	p := treeParams(func(p *LayoutParams) { p.InnerGap = 3; p.OuterGap = 5 })
	skip := map[WindowID]bool{}
	first := ComputeTreeLayout(root, area, p, skip)
	second := ComputeTreeLayout(root, area, p, skip)
	if len(first) != len(second) {
		t.Fatalf("map lengths differ")
	}
	for id, r := range first {
		if second[id] != r {
			t.Errorf("window %d non-deterministic: %v vs %v", id, r, second[id])
		}
	}
	// Tree must not be mutated.
	if err := checkTree(root, nil, nil); err != nil {
		t.Fatalf("tree corrupted by ComputeTreeLayout: %v", err)
	}
}

func TestTreeLayoutPropertySweep(t *testing.T) {
	for n := 1; n <= 8; n++ {
		children := make([]*Node, n)
		weights := make([]float64, n)
		for i := 0; i < n; i++ {
			children[i] = newLeaf(NodeID(i+2), WindowID(i+1))
			weights[i] = 1
		}
		normalizeWeights(weights)
		for _, axis := range []SplitAxis{AxisHorizontal, AxisVertical} {
			// Rebuild with a chosen axis for the root container.
			var r *Node
			if n == 1 {
				r = newLeaf(10, 1)
			} else {
				r = newContainer(10, axis, children, weights)
			}
			for _, area := range []Rect{
				{0, 0, 100, 100},
				{0, 0, 1000, 600},
				{0, 0, 37, 23},
			} {
				for _, gap := range []int32{0, 4} {
					p := treeParams(func(p *LayoutParams) { p.InnerGap = gap; p.OuterGap = gap })
					got := ComputeTreeLayout(r, area, p, nil)
					if len(got) != n {
						t.Fatalf("axis=%d n=%d area=%v gap=%d: got %d rects", axis, n, area, gap, len(got))
					}
					name := fmt.Sprintf("axis=%d/n=%d/%v/gap=%d", axis, n, area, gap)
					if err := checkTree(r, nil, nil); err != nil {
						t.Fatalf("%s: tree corrupted: %v", name, err)
					}
				}
			}
		}
	}
}
