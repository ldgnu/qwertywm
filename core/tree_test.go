package core

import (
	"math"
	"testing"
)

func testAlloc() func() NodeID {
	var next NodeID = 1000
	return func() NodeID {
		next++
		return next
	}
}

func mustCheckTree(t *testing.T, root *Node) {
	t.Helper()
	if err := checkTree(root, map[NodeID]bool{}, map[*Node]bool{}); err != nil {
		t.Fatalf("checkTree: %v", err)
	}
}

func TestInsertSiblingSameAxis(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(100, 1)
	b := newLeaf(101, 2)
	root, ok := insertSibling(a, a, b, AxisHorizontal, alloc)
	if !ok || root == nil {
		t.Fatal("insertion failed")
	}
	if root.Window != 0 || root.Axis != AxisHorizontal || len(root.Children) != 2 {
		t.Fatalf("root = %+v", root)
	}
	if root.Children[0] != a || root.Children[1] != b {
		t.Fatal("children are not [a b]")
	}
	if math.Abs(root.Weights[0]-0.5) > 1e-9 || math.Abs(root.Weights[1]-0.5) > 1e-9 {
		t.Fatalf("weights = %v", root.Weights)
	}
	c := newLeaf(102, 3)
	leafB, _ := findLeaf(root, 2)
	root, ok = insertSibling(root, leafB, c, AxisHorizontal, alloc)
	if !ok {
		t.Fatal("second insertion failed")
	}
	if root.Window != 0 || len(root.Children) != 3 {
		t.Fatalf("root after second insert = %+v", root)
	}
	if root.Children[0] != a || root.Children[1] != b || root.Children[2] != c {
		t.Fatal("children order after third sibling")
	}
	for i, w := range root.Weights {
		if math.Abs(w-1.0/3.0) > 1e-9 {
			t.Errorf("weight[%d] = %v, want 1/3", i, w)
		}
	}
	mustCheckTree(t, root)
}

func TestInsertSiblingWrapperOnDifferentAxis(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(1, 1)
	b := newLeaf(2, 2)
	root, _ := insertSibling(a, a, b, AxisHorizontal, alloc)
	// split v on leaf 2 wraps it in a vertical container.
	leafB, _ := findLeaf(root, 2)
	c := newLeaf(3, 3)
	leafB.PendingAxis = AxisVertical
	root, ok := insertSibling(root, leafB, c, AxisVertical, alloc)
	if !ok {
		t.Fatal("insert failed")
	}
	if root.Axis != AxisHorizontal || len(root.Children) != 2 {
		t.Fatalf("root = %+v", root)
	}
	wrapper := root.Children[1]
	if wrapper.Window != 0 || wrapper.Axis != AxisVertical || len(wrapper.Children) != 2 {
		t.Fatalf("wrapper = %+v, want vertical container", wrapper)
	}
	if wrapper.Children[0].Window != 2 || wrapper.Children[1].Window != 3 {
		t.Fatalf("wrapper children = %v, %v", wrapper.Children[0].Window, wrapper.Children[1].Window)
	}
	if leafB.PendingAxis != AxisNone {
		t.Errorf("PendingAxis not consumed: %v", leafB.PendingAxis)
	}
	if w := root.Weights[1]; math.Abs(w-0.5) > 1e-9 {
		t.Errorf("wrapper weight in root = %v, want 0.5 preserved", w)
	}
	mustCheckTree(t, root)
}

func TestInsertSiblingContainerAlwaysWraps(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(1, 1)
	b := newLeaf(2, 2)
	root := newContainer(10, AxisHorizontal, []*Node{a, b}, []float64{0.5, 0.5})
	c := newLeaf(3, 3)
	root2, ok := insertSibling(root, root, c, AxisHorizontal, alloc)
	if !ok {
		t.Fatal("insert failed")
	}
	if root2 == root || root2.Axis != AxisHorizontal || len(root2.Children) != 2 {
		t.Fatalf("expected a new wrapper container, got %+v", root2)
	}
	if root2.Children[0] != root || root2.Children[1] != c {
		t.Fatal("wrapper children order")
	}
	mustCheckTree(t, root2)
}

func TestRemoveLeafCollapsesAndRenormalizes(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(1, 1)
	b := newLeaf(2, 2)
	root, _ := insertSibling(a, a, b, AxisHorizontal, alloc)
	c := newLeaf(3, 3)
	leafA, _ := findLeaf(root, 1)
	root, _ = insertSibling(root, leafA, c, AxisHorizontal, alloc)
	// root horizontal [1,2,3], weights 1/3 each. Remove middle -> weights 0.5/0.5.
	root, ok := removeLeaf(root, 2)
	if !ok {
		t.Fatal("removeLeaf failed")
	}
	if len(root.Children) != 2 || root.Children[0].Window != 1 || root.Children[1].Window != 3 {
		t.Fatalf("children after remove = %+v", root.Children)
	}
	if math.Abs(root.Weights[0]-0.5) > 1e-9 || math.Abs(root.Weights[1]-0.5) > 1e-9 {
		t.Errorf("weights after remove = %v, want 0.5/0.5", root.Weights)
	}
	mustCheckTree(t, root)

	// Now remove one more: container collapses to the surviving leaf.
	root, ok = removeLeaf(root, 1)
	if !ok {
		t.Fatal("second removeLeaf failed")
	}
	if root == nil || root.Window != 3 || root.Children != nil || root.Weights != nil {
		t.Fatalf("root after collapse = %+v", root)
	}
	// Remove final leaf.
	root, ok = removeLeaf(root, 3)
	if !ok || root != nil {
		t.Fatalf("root after final remove = %v, ok=%v", root, ok)
	}
}

func TestNestedRemovePreservesParentWeight(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(1, 1)
	b := newLeaf(2, 2)
	root, _ := insertSibling(a, a, b, AxisHorizontal, alloc)
	// Wrap leaf 2 in vertical container with leaf 3.
	leafB, _ := findLeaf(root, 2)
	c := newLeaf(3, 3)
	root, _ = insertSibling(root, leafB, c, AxisVertical, alloc)
	// Give root non-equal weights; removing 3 collapses the vertical wrapper
	// and root should keep the wrapper's original weight slot.
	root.Weights = []float64{0.3, 0.7}
	root, ok := removeLeaf(root, 3)
	if !ok {
		t.Fatal("remove failed")
	}
	if root.Axis != AxisHorizontal || len(root.Children) != 2 {
		t.Fatalf("root = %+v", root)
	}
	if root.Children[1].Window != 2 {
		t.Fatalf("collapsed child = %+v", root.Children[1])
	}
	if len(root.Weights) != 2 || math.Abs(root.Weights[0]-0.3) > 1e-9 || math.Abs(root.Weights[1]-0.7) > 1e-9 {
		t.Errorf("parent weights changed on collapse: %v", root.Weights)
	}
	mustCheckTree(t, root)
}

func TestFindHelpers(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(1, 1)
	b := newLeaf(2, 2)
	root, _ := insertSibling(a, a, b, AxisHorizontal, alloc)
	leafB, path := findLeaf(root, 2)
	if leafB != b || len(path) != 1 || path[0] != root {
		t.Fatalf("findLeaf(2) = %v, path=%v", leafB, path)
	}
	if parentOf(root, b) != root {
		t.Errorf("parentOf(b) != root")
	}
	if parentOf(root, root) != nil {
		t.Errorf("parentOf(root) should be nil")
	}
	if parentOf(root, a) != root {
		t.Errorf("parentOf(a) != root")
	}
	node, path := findNodeByID(root, root.ID)
	if node != root || len(path) != 0 {
		t.Errorf("findNodeByID(root) = %v, %v", node, path)
	}
	if node, _ := findNodeByID(root, a.ID); node != a {
		t.Errorf("findNodeByID(a) = %v", node)
	}
	if node, _ := findNodeByID(root, 999); node != nil {
		t.Errorf("findNodeByID(999) = %v, want nil", node)
	}
	if got := leaves(root); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("leaves = %v", got)
	}
	if !swapLeafWindows(root, 1, 2) {
		t.Fatal("swapLeafWindows failed")
	}
	if got := leaves(root); got[0] != 2 || got[1] != 1 {
		t.Errorf("leaves after swap = %v", got)
	}
}

func TestMinWeightAndNormalize(t *testing.T) {
	for n := 1; n <= 100; n++ {
		mw := minWeight(n)
		if mw <= 0 || mw > 0.5 {
			t.Errorf("minWeight(%d) = %v", n, mw)
		}
		if float64(n)*mw > 0.5+1e-9 && n >= 2 {
			t.Errorf("n*minWeight(%d) = %v > 0.5", n, float64(n)*mw)
		}
	}
	w := []float64{2, 3, 5}
	normalizeWeights(w)
	if math.Abs(w[0]-0.2) > 1e-12 || math.Abs(w[1]-0.3) > 1e-12 || math.Abs(w[2]-0.5) > 1e-12 {
		t.Errorf("normalize = %v", w)
	}
	bad := []float64{0, 0}
	normalizeWeights(bad)
	if math.Abs(bad[0]-0.5) > 1e-12 || math.Abs(bad[1]-0.5) > 1e-12 {
		t.Errorf("normalize zeros = %v", bad)
	}
	nan := []float64{math.NaN(), 1}
	normalizeWeights(nan)
	if nan[0] != 0 || math.Abs(nan[1]-1) > 1e-12 {
		t.Errorf("normalize NaN = %v", nan)
	}
}

func TestCheckTreeDetectsCorruption(t *testing.T) {
	alloc := testAlloc()
	a := newLeaf(1, 1)
	b := newLeaf(2, 2)
	valid, _ := insertSibling(a, a, b, AxisHorizontal, alloc)
	if err := checkTree(valid, nil, nil); err != nil {
		t.Fatalf("valid tree rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*Node)
	}{
		{"zero id", func(n *Node) { n.ID = 0 }},
		{"duplicate id", func(n *Node) { n.Children[1].ID = n.Children[0].ID }},
		{"one child", func(n *Node) { n.Children = n.Children[:1]; n.Weights = n.Weights[:1] }},
		{"weights length", func(n *Node) { n.Weights = n.Weights[:1] }},
		{"weights sum", func(n *Node) { n.Weights[0] = 0.2 }},
		{"weight below min", func(n *Node) { n.Weights[0] = 0.001; n.Weights[1] = 0.999 }},
		{"weight NaN", func(n *Node) { n.Weights[0] = math.NaN() }},
		{"bad axis", func(n *Node) { n.Axis = AxisNone }},
		{"leaf with children", func(n *Node) { n.Children[0] = &Node{ID: 99, Window: 3, Children: []*Node{a}} }},
		{"bad pending", func(n *Node) { n.PendingAxis = SplitAxis(7) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Build a fresh valid tree for each mutation.
			alloc := testAlloc()
			x := newLeaf(1, 1)
			y := newLeaf(2, 2)
			root, _ := insertSibling(x, x, y, AxisHorizontal, alloc)
			tc.mutate(root)
			if err := checkTree(root, nil, nil); err == nil {
				t.Fatalf("checkTree accepted corrupted tree (%s)", tc.name)
			}
		})
	}
}
