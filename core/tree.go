package core

import (
	"fmt"
	"math"
)

// SplitAxis identifies the axis along which a container lays out its
// children. Leaves and empty nodes have AxisNone.
type SplitAxis uint8

const (
	// AxisNone is the axis of a leaf node.
	AxisNone SplitAxis = 0
	// AxisHorizontal lays children out side by side (left to right): sway
	// "splith" / "split h".
	AxisHorizontal SplitAxis = 1
	// AxisVertical stacks children top to bottom: sway "splitv" / "split v".
	AxisVertical SplitAxis = 2
)

// NodeID uniquely identifies a node in a workspace's tiling tree. IDs are
// allocated monotonically by the model and are never reused.
type NodeID uint64

// Node is a node in the n-ary tiling tree. A leaf has Window != 0; a
// container has Window == 0, a valid Axis and at least two children with a
// parallel normalized Weights slice.
type Node struct {
	ID       NodeID
	Window   WindowID  // != 0 => leaf; == 0 => container
	Axis     SplitAxis // container only: AxisHorizontal or AxisVertical
	Children []*Node
	Weights  []float64 // parallel to Children; len == len(Children) >= 2; sum == 1

	// PendingAxis is set by "split h|v" and consumed by the next insertion
	// that wraps this node. AxisNone means inherit from the parent.
	PendingAxis SplitAxis
}

// newLeaf returns a leaf node for window.
func newLeaf(nodeID NodeID, window WindowID) *Node {
	return &Node{ID: nodeID, Window: window}
}

// newContainer returns a container node. The children and weights slices are
// copied so callers cannot mutate the tree through their own slices.
func newContainer(nodeID NodeID, axis SplitAxis, children []*Node, weights []float64) *Node {
	return &Node{
		ID:       nodeID,
		Axis:     axis,
		Children: append([]*Node(nil), children...),
		Weights:  append([]float64(nil), weights...),
	}
}

// walkTree visits every node in pre-order (parent before children).
func walkTree(root *Node, fn func(*Node)) {
	if root == nil {
		return
	}
	fn(root)
	for _, c := range root.Children {
		walkTree(c, fn)
	}
}

// leaves returns the window IDs of all leaves in pre-order.
func leaves(root *Node) []WindowID {
	if root == nil {
		return nil
	}
	var out []WindowID
	walkTree(root, func(n *Node) {
		if n.Window != 0 {
			out = append(out, n.Window)
		}
	})
	return out
}

// findLeaf returns the leaf for window and the chain of ancestor containers
// from the root down to the leaf's parent. If the leaf is the root, the
// ancestor slice is empty. Returns nil, nil when not found.
func findLeaf(root *Node, window WindowID) (*Node, []*Node) {
	return findNode(root, func(n *Node) bool {
		return n.Window != 0 && n.Window == window
	})
}

// findLeafNode is findLeaf without building the ancestor chain; it does not
// allocate.
func findLeafNode(root *Node, window WindowID) *Node {
	if window == 0 {
		return nil
	}
	return findLeafNodeSearch(root, window)
}

func findLeafNodeSearch(n *Node, window WindowID) *Node {
	if n == nil {
		return nil
	}
	if n.Window != 0 {
		if n.Window == window {
			return n
		}
		return nil
	}
	for _, c := range n.Children {
		if found := findLeafNodeSearch(c, window); found != nil {
			return found
		}
	}
	return nil
}

// findNodeByID returns the node with the given ID and its ancestor chain.
func findNodeByID(root *Node, id NodeID) (*Node, []*Node) {
	if id == 0 {
		return nil, nil
	}
	return findNode(root, func(n *Node) bool { return n.ID == id })
}

// findNodeByIDNode is findNodeByID without building the ancestor chain; it
// does not allocate.
func findNodeByIDNode(root *Node, id NodeID) *Node {
	if id == 0 || root == nil {
		return nil
	}
	if root.ID == id {
		return root
	}
	if root.Window != 0 {
		return nil
	}
	for _, c := range root.Children {
		if found := findNodeByIDNode(c, id); found != nil {
			return found
		}
	}
	return nil
}

func findNode(root *Node, match func(*Node) bool) (*Node, []*Node) {
	if root == nil {
		return nil, nil
	}
	if match(root) {
		return root, nil
	}
	// Keep one reusable ancestor stack; only copy it when a match is found.
	var stack []*Node
	var recurse func(n *Node) *Node
	recurse = func(n *Node) *Node {
		for _, c := range n.Children {
			if c == nil {
				continue
			}
			if match(c) {
				stack = append(stack, n)
				return c
			}
			stack = append(stack, n)
			if found := recurse(c); found != nil {
				return found
			}
			stack = stack[:len(stack)-1]
		}
		return nil
	}
	found := recurse(root)
	if found == nil {
		return nil, nil
	}
	path := make([]*Node, len(stack))
	copy(path, stack)
	return found, path
}

// parentOf returns the parent container of target, or nil if target is the
// root or not in the tree.
func parentOf(root, target *Node) *Node {
	if root == nil || target == nil || root == target {
		return nil
	}
	for _, c := range root.Children {
		if c == target {
			return root
		}
		if p := parentOf(c, target); p != nil {
			return p
		}
	}
	return nil
}

// locateParent returns the parent of target and target's index within that
// parent's Children. For the root (or a node not in the tree) it returns
// nil, -1.
func locateParent(root, target *Node) (*Node, int) {
	if root == nil || target == nil || root == target {
		return nil, -1
	}
	for i, c := range root.Children {
		if c == target {
			return root, i
		}
		if p, idx := locateParent(c, target); p != nil {
			return p, idx
		}
	}
	return nil, -1
}

// minWeight returns the smallest allowed weight for a child of a container
// with n children. It guarantees n*minWeight <= 0.5 so a valid normalized
// distribution always exists.
func minWeight(n int) float64 {
	if n <= 0 {
		return 0.05
	}
	w := 0.5 / float64(n)
	if w < 0.05 {
		return w
	}
	return 0.05
}

// normalizeWeights rescales weights in place so they sum to 1. Non-finite
// or negative values are treated as zero; if no positive weight remains,
// weights are distributed equally.
func normalizeWeights(weights []float64) {
	if len(weights) == 0 {
		return
	}
	var sum float64
	for i, w := range weights {
		if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 {
			weights[i] = 0
			continue
		}
		sum += weights[i]
	}
	if sum <= 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		each := 1 / float64(len(weights))
		for i := range weights {
			weights[i] = each
		}
		return
	}
	var running float64
	for i := range weights {
		weights[i] /= sum
		running += weights[i]
	}
	// Nudge the last entry so the floating-point sum is as close to 1 as
	// possible, keeping the last weight valid.
	if last := 1 - (running - weights[len(weights)-1]); last >= 0 && !math.IsNaN(last) {
		weights[len(weights)-1] = last
	}
}

// normalizeWeightsMin normalizes weights so they sum to 1 while also
// enforcing minWeight(len(weights)) for every entry. It preserves the
// relative proportions of weights above the minimum.
func normalizeWeightsMin(weights []float64) {
	normalizeWeights(weights)
	n := len(weights)
	if n < 2 {
		return
	}
	minW := minWeight(n)
	slack := 1 - float64(n)*minW
	if slack < 0 {
		slack = 0
	}
	var extraSum float64
	for _, w := range weights {
		if w > minW {
			extraSum += w - minW
		}
	}
	if extraSum <= 0 {
		each := 1 / float64(n)
		for i := range weights {
			weights[i] = each
		}
		return
	}
	for i, w := range weights {
		extra := w - minW
		if extra < 0 {
			extra = 0
		}
		weights[i] = minW + extra*slack/extraSum
	}
}

func averageWeight(weights []float64) float64 {
	if len(weights) == 0 {
		return 0.5
	}
	var sum float64
	for _, w := range weights {
		if !math.IsNaN(w) && !math.IsInf(w, 0) && w > 0 {
			sum += w
		}
	}
	if sum <= 0 {
		return 1 / float64(len(weights)+1)
	}
	return sum / float64(len(weights))
}

func insertNodeAt(children []*Node, idx int, n *Node) []*Node {
	if idx < 0 {
		idx = 0
	}
	if idx > len(children) {
		idx = len(children)
	}
	out := make([]*Node, 0, len(children)+1)
	out = append(out, children[:idx]...)
	out = append(out, n)
	out = append(out, children[idx:]...)
	return out
}

func insertFloatAt(weights []float64, idx int, w float64) []float64 {
	if idx < 0 {
		idx = 0
	}
	if idx > len(weights) {
		idx = len(weights)
	}
	out := make([]float64, 0, len(weights)+1)
	out = append(out, weights[:idx]...)
	out = append(out, w)
	out = append(out, weights[idx:]...)
	return out
}

// insertSibling inserts newNode into the tree next to target along axis.
//
// If target is a leaf and its parent already has the same axis, newNode is
// inserted as a sibling immediately after target with the average weight of
// the existing children. Otherwise target is wrapped in a new container
// [target, newNode] with weights [0.5, 0.5], replacing target in its parent
// (preserving target's slot and weight) or becoming the new root.
//
// The target's PendingAxis is consumed (cleared). Returns the new root and
// whether target was found.
func insertSibling(root, target *Node, newNode *Node, axis SplitAxis, alloc func() NodeID) (*Node, bool) {
	if root == nil || target == nil || newNode == nil {
		return root, false
	}
	parent, idx := locateParent(root, target)
	if parent == nil && root != target {
		return root, false
	}
	target.PendingAxis = AxisNone
	if target.Window != 0 && parent != nil && parent.Axis == axis {
		newWeight := averageWeight(parent.Weights)
		parent.Children = insertNodeAt(parent.Children, idx+1, newNode)
		parent.Weights = insertFloatAt(parent.Weights, idx+1, newWeight)
		if len(parent.Weights) != len(parent.Children) {
			parent.Weights = make([]float64, len(parent.Children))
			for i := range parent.Weights {
				parent.Weights[i] = 1
			}
		}
		normalizeWeightsMin(parent.Weights)
		return root, true
	}
	if alloc == nil {
		return root, false
	}
	wrapper := newContainer(alloc(), axis, []*Node{target, newNode}, []float64{0.5, 0.5})
	if parent == nil {
		return wrapper, true
	}
	parent.Children[idx] = wrapper
	return root, true
}

// containsWindow reports whether the subtree rooted at n has a leaf for
// window.
func containsWindow(n *Node, window WindowID) bool {
	if n == nil {
		return false
	}
	if n.Window != 0 {
		return n.Window == window
	}
	for _, c := range n.Children {
		if containsWindow(c, window) {
			return true
		}
	}
	return false
}

// removeLeaf removes the leaf for window from the tree, collapsing any
// container that drops to a single child and renormalizing weights in
// containers that keep two or more children. Returns the new root and
// whether the leaf was found. Removing the only leaf returns a nil root.
func removeLeaf(root *Node, window WindowID) (*Node, bool) {
	if root == nil {
		return nil, false
	}
	if root.Window != 0 {
		if root.Window == window {
			return nil, true
		}
		return root, false
	}
	for i, c := range root.Children {
		if !containsWindow(c, window) {
			continue
		}
		newChild, removed := removeLeaf(c, window)
		if !removed {
			return root, false
		}
		if newChild == nil {
			root.Children = append(root.Children[:i], root.Children[i+1:]...)
			if i < len(root.Weights) {
				root.Weights = append(root.Weights[:i], root.Weights[i+1:]...)
			}
		} else {
			root.Children[i] = newChild
		}
		switch len(root.Children) {
		case 0:
			return nil, true
		case 1:
			// Collapse a single-child container; its parent keeps the slot
			// and weight that the container had.
			return root.Children[0], true
		default:
			if len(root.Weights) != len(root.Children) {
				root.Weights = make([]float64, len(root.Children))
				for j := range root.Weights {
					root.Weights[j] = 1
				}
			}
			normalizeWeightsMin(root.Weights)
			return root, true
		}
	}
	return root, false
}

// swapLeafWindows exchanges the WindowIDs of two leaves in the tree.
func swapLeafWindows(root *Node, a, b WindowID) bool {
	if root == nil || a == b {
		return false
	}
	la := findLeafNode(root, a)
	lb := findLeafNode(root, b)
	if la == nil || lb == nil {
		return false
	}
	la.Window, lb.Window = lb.Window, la.Window
	return true
}

// checkTree validates the structural and weight invariants of a tiling
// tree. seenIDs and seenPtrs are shared across calls so that node IDs and
// node pointers cannot be reused between workspaces or subtrees.
func checkTree(root *Node, seenIDs map[NodeID]bool, seenPtrs map[*Node]bool) error {
	if root == nil {
		return nil
	}
	if seenIDs == nil {
		seenIDs = map[NodeID]bool{}
	}
	if seenPtrs == nil {
		seenPtrs = map[*Node]bool{}
	}
	var walk func(n *Node) error
	walk = func(n *Node) error {
		if n == nil {
			return fmt.Errorf("nil node in tree")
		}
		if seenPtrs[n] {
			return fmt.Errorf("tree contains a cycle or shared node")
		}
		seenPtrs[n] = true
		if n.ID == 0 {
			return fmt.Errorf("node has zero ID")
		}
		if seenIDs[n.ID] {
			return fmt.Errorf("duplicate node ID %d", n.ID)
		}
		seenIDs[n.ID] = true
		switch n.PendingAxis {
		case AxisNone, AxisHorizontal, AxisVertical:
		default:
			return fmt.Errorf("node %d has invalid pending axis %d", n.ID, n.PendingAxis)
		}
		if n.Window != 0 {
			if len(n.Children) != 0 {
				return fmt.Errorf("leaf node %d has %d children", n.ID, len(n.Children))
			}
			if len(n.Weights) != 0 {
				return fmt.Errorf("leaf node %d has weights", n.ID)
			}
			if n.Axis != AxisNone {
				return fmt.Errorf("leaf node %d has axis %d", n.ID, n.Axis)
			}
			return nil
		}
		if n.Axis != AxisHorizontal && n.Axis != AxisVertical {
			return fmt.Errorf("container %d has invalid axis %d", n.ID, n.Axis)
		}
		if len(n.Children) < 2 {
			return fmt.Errorf("container %d has %d children (want at least 2)", n.ID, len(n.Children))
		}
		if len(n.Weights) != len(n.Children) {
			return fmt.Errorf("container %d has %d weights for %d children", n.ID, len(n.Weights), len(n.Children))
		}
		const eps = 1e-9
		mw := minWeight(len(n.Children))
		var sum float64
		for i, w := range n.Weights {
			if math.IsNaN(w) || math.IsInf(w, 0) {
				return fmt.Errorf("container %d weight %d is not finite", n.ID, i)
			}
			if w < mw-eps {
				return fmt.Errorf("container %d weight %d = %v is below minWeight %v", n.ID, i, w, mw)
			}
			sum += w
		}
		if math.Abs(sum-1) > 1e-9 {
			return fmt.Errorf("container %d weights sum to %v, want 1", n.ID, sum)
		}
		for _, c := range n.Children {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}
