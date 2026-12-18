package core

import (
	"math"
	"strings"
	"testing"
)

// TestInvariantCheckerDetectsCorruption deliberately corrupts the model in
// each of the ways the invariants are supposed to forbid and asserts that
// checkInvariants notices. Without this, a bug in checkInvariants that made
// it always return nil would silently neuter the entire property suite.
func TestInvariantCheckerDetectsCorruption(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(m *Model)
		wantMsg string
	}{
		{
			name: "window in two workspaces",
			corrupt: func(m *Model) {
				ws := m.ensureWorkspace("evil")
				ws.Root = newLeaf(m.newNodeID(), 10)
				ws.Focus = 10
			},
			wantMsg: "is in workspaces",
		},
		{
			name: "window in no workspace",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				ws.Root = nil
				ws.Floating = nil
				ws.Focus = 0
				ws.FocusHistory = nil
			},
			wantMsg: "is in no workspace",
		},
		{
			name: "workspace references dead window",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				ws.Root = newLeaf(m.newNodeID(), 999)
				ws.Focus = 999
			},
			wantMsg: "dead window",
		},
		{
			name: "focus is a dead window",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Focus = 999
			},
			wantMsg: "is dead",
		},
		{
			name: "focus is zero on non-empty workspace",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Focus = 0
			},
			wantMsg: "no focus",
		},
		{
			name: "empty workspace with focus",
			corrupt: func(m *Model) {
				m.ensureWorkspace("empty").Focus = 10
			},
			wantMsg: "has focus",
		},
		{
			name: "two outputs showing the same workspace",
			corrupt: func(m *Model) {
				m.Outputs[2].Workspace = "1"
			},
			wantMsg: "both show workspace",
		},
		{
			name: "output showing nonexistent workspace",
			corrupt: func(m *Model) {
				m.Outputs[1].Workspace = "ghost"
			},
			wantMsg: "nonexistent workspace",
		},
		{
			name: "focused output does not exist",
			corrupt: func(m *Model) {
				m.FocusedOutput = 42
			},
			wantMsg: "does not exist",
		},
		{
			name: "window mislabeled with wrong workspace",
			corrupt: func(m *Model) {
				m.Windows[10].Workspace = "2"
			},
			wantMsg: "thinks it is on",
		},
		{
			name: "container with one child",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				ws.Root = newContainer(m.newNodeID(), AxisHorizontal, []*Node{newLeaf(m.newNodeID(), 10)}, []float64{1})
			},
			wantMsg: "want at least 2",
		},
		{
			name: "weights do not sum to one",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Root.Weights[0] = 0.1
			},
			wantMsg: "weights sum",
		},
		{
			name: "weight below minWeight",
			corrupt: func(m *Model) {
				root := m.Workspaces["1"].Root
				root.Weights[0] = 0.01
				root.Weights[1] = 0.5
				root.Weights[2] = 0.49
			},
			wantMsg: "below minWeight",
		},
		{
			name: "weight is NaN",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Root.Weights[0] = math.NaN()
			},
			wantMsg: "not finite",
		},
		{
			name: "weights length mismatch",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Root.Weights = m.Workspaces["1"].Root.Weights[:1]
			},
			wantMsg: "weights for",
		},
		{
			name: "container with AxisNone",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Root.Axis = AxisNone
			},
			wantMsg: "invalid axis",
		},
		{
			name: "duplicate node ID",
			corrupt: func(m *Model) {
				root := m.Workspaces["1"].Root
				root.Children[1].ID = root.Children[0].ID
			},
			wantMsg: "duplicate node ID",
		},
		{
			name: "invalid pending axis",
			corrupt: func(m *Model) {
				m.Workspaces["1"].Root.PendingAxis = SplitAxis(7)
			},
			wantMsg: "pending axis",
		},
		{
			name: "focused container does not exist",
			corrupt: func(m *Model) {
				m.Workspaces["1"].FocusContainer = 999
			},
			wantMsg: "does not exist",
		},
		{
			name: "focused container is a leaf",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				leaf, _ := findLeaf(ws.Root, ws.Focus)
				ws.FocusContainer = leaf.ID
			},
			wantMsg: "is not a container",
		},
		{
			name: "focused container does not contain focused window",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				sub := newContainer(m.newNodeID(), AxisVertical,
					[]*Node{newLeaf(m.newNodeID(), 10), newLeaf(m.newNodeID(), 11)},
					[]float64{0.5, 0.5})
				ws.Root = newContainer(m.newNodeID(), AxisHorizontal,
					[]*Node{sub, newLeaf(m.newNodeID(), 12)},
					[]float64{0.5, 0.5})
				ws.Focus = 12
				ws.FocusHistory = nil
				ws.FocusContainer = sub.ID
			},
			wantMsg: "does not contain",
		},
		{
			name: "tree leaf marked floating",
			corrupt: func(m *Model) {
				m.Windows[10].Floating = true
			},
			wantMsg: "marked floating",
		},
		{
			name: "floating list entry not marked floating",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				m.removeWindowFromTree(ws, 10)
				m.Windows[10].Floating = false
				ws.Floating = append(ws.Floating, 10)
			},
			wantMsg: "not marked floating",
		},
		{
			name: "focus history duplicate",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				ws.FocusHistory = []WindowID{10, 10}
			},
			wantMsg: "duplicate",
		},
		{
			name: "focus history dead window",
			corrupt: func(m *Model) {
				ws := m.Workspaces["1"]
				ws.FocusHistory = []WindowID{999}
			},
			wantMsg: "dead window",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := twoOutputs()
			m.WindowAdded(10)
			m.WindowAdded(11)
			m.WindowAdded(12)
			if err := checkInvariants(m); err != nil {
				t.Fatalf("invariants violated before corruption: %v", err)
			}
			tc.corrupt(m)
			err := checkInvariants(m)
			if err == nil {
				t.Fatalf("checkInvariants did not detect: %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("error %q does not contain %q", err, tc.wantMsg)
			}
		})
	}
}
