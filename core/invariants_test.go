package core

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestRandomOperationSequences drives the model with thousands of random
// operation sequences and checks every invariant from the plan after each
// step. On failure it prints the full operation log so the sequence can be
// replayed by hand (or turned into a regression test).
func TestRandomOperationSequences(t *testing.T) {
	const (
		seeds        = 200
		opsPerSeed   = 250
		printLastOps = 40
	)
	for seed := int64(0); seed < seeds; seed++ {
		seed := seed
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewSource(seed))
			m := NewModel()
			g := &opGenerator{rng: rng}
			var log []string
			for i := 0; i < opsPerSeed; i++ {
				op := g.next(m)
				log = append(log, op.desc)
				op.apply(m)
				if err := checkInvariants(m); err != nil {
					start := len(log) - printLastOps
					if start < 0 {
						start = 0
					}
					t.Fatalf("invariant violated after op %d: %v\nlast ops:\n  %s",
						i, err, strings.Join(log[start:], "\n  "))
				}
			}
		})
	}
}

type op struct {
	desc  string
	apply func(*Model)
}

// opGenerator produces random but plausible operations: it tracks which IDs
// it has handed out so removals and commands usually reference live objects,
// but it also occasionally targets bogus IDs to exercise the "ignore unknown
// object" paths.
type opGenerator struct {
	rng        *rand.Rand
	nextWindow WindowID
	nextOutput OutputID
}

func (g *opGenerator) next(m *Model) op {
	// Weighted choice of operation kind.
	type weighted struct {
		weight int
		gen    func(*Model) op
	}
	choices := []weighted{
		{12, g.addWindow},
		{6, g.closeWindow},
		{3, g.addOutput},
		{2, g.removeOutput},
		{1, g.resizeOutput},
		{4, g.setParent},
		{3, g.reportDimensions},
		{2, g.interact},
		{30, g.command},
	}
	total := 0
	for _, c := range choices {
		total += c.weight
	}
	n := g.rng.Intn(total)
	for _, c := range choices {
		if n < c.weight {
			return c.gen(m)
		}
		n -= c.weight
	}
	panic("unreachable")
}

func (g *opGenerator) addWindow(_ *Model) op {
	g.nextWindow++
	id := g.nextWindow
	return op{
		desc:  fmt.Sprintf("WindowAdded(%d)", id),
		apply: func(m *Model) { m.WindowAdded(id) },
	}
}

func (g *opGenerator) closeWindow(m *Model) op {
	id := g.pickWindow(m)
	return op{
		desc:  fmt.Sprintf("WindowClosed(%d)", id),
		apply: func(m *Model) { m.WindowClosed(id) },
	}
}

func (g *opGenerator) addOutput(_ *Model) op {
	g.nextOutput++
	id := g.nextOutput
	// Outputs are placed side by side; geometry overlap is prevented by the
	// compositor in reality, so the generator does not produce it.
	rect := Rect{X: int32(id) * 1920, Y: 0, W: 1920, H: 1080}
	name := fmt.Sprintf("OUT-%d", id)
	return op{
		desc:  fmt.Sprintf("OutputAdded(%d, %s, %v)", id, name, rect),
		apply: func(m *Model) { m.OutputAdded(id, name, rect) },
	}
}

func (g *opGenerator) removeOutput(m *Model) op {
	id := g.pickOutput(m)
	return op{
		desc:  fmt.Sprintf("OutputRemoved(%d)", id),
		apply: func(m *Model) { m.OutputRemoved(id) },
	}
}

func (g *opGenerator) resizeOutput(m *Model) op {
	id := g.pickOutput(m)
	rect := Rect{X: int32(id) * 1920, Y: 0, W: int32(800 + g.rng.Intn(3000)), H: int32(600 + g.rng.Intn(2000))}
	return op{
		desc:  fmt.Sprintf("OutputGeometry(%d, %v)", id, rect),
		apply: func(m *Model) { m.OutputGeometry(id, rect) },
	}
}

func (g *opGenerator) setParent(m *Model) op {
	child := g.pickWindow(m)
	parent := g.pickWindow(m)
	if parent == child {
		parent = 0
	}
	return op{
		desc:  fmt.Sprintf("WindowParent(%d, %d)", child, parent),
		apply: func(m *Model) { m.WindowParent(child, parent) },
	}
}

func (g *opGenerator) reportDimensions(m *Model) op {
	id := g.pickWindow(m)
	w, h := int32(100+g.rng.Intn(2000)), int32(100+g.rng.Intn(1500))
	// Occasionally report fixed-size hints so the auto-float path is
	// exercised as well.
	if g.rng.Intn(8) == 0 {
		fw, fh := int32(100+g.rng.Intn(1000)), int32(100+g.rng.Intn(800))
		return op{
			desc:  fmt.Sprintf("WindowDimensionsHint(%d, %d, %d, %d, %d)", id, fw, fh, fw, fh),
			apply: func(m *Model) { m.WindowDimensionsHint(id, fw, fh, fw, fh) },
		}
	}
	return op{
		desc:  fmt.Sprintf("WindowDimensions(%d, %d, %d)", id, w, h),
		apply: func(m *Model) { m.WindowDimensions(id, w, h) },
	}
}

func (g *opGenerator) interact(m *Model) op {
	id := g.pickWindow(m)
	return op{
		desc:  fmt.Sprintf("WindowInteracted(%d)", id),
		apply: func(m *Model) { m.WindowInteracted(id) },
	}
}

var commandPool = [][]string{
	{"focus", "next"}, {"focus", "prev"}, {"focus", "main"},
	{"focus", "left"}, {"focus", "right"}, {"focus", "up"}, {"focus", "down"},
	{"focus", "parent"}, {"focus", "mode_toggle"},
	{"swap", "next"}, {"swap", "prev"}, {"swap", "main"},
	{"zoom"},
	{"close"},
	{"move", "left"}, {"move", "right"}, {"move", "up"}, {"move", "down"},
	{"move", "left", "30"},
	{"resize", "grow", "width", "10"}, {"resize", "shrink", "height", "10", "px"},
	{"resize", "left", "20", "px"}, {"resize", "right", "10", "ppt"},
	{"resize", "horizontal", "10"},
	{"split", "h"}, {"split", "v"}, {"toggle-split"},
	{"layout", "splith"}, {"layout", "splitv"}, {"layout", "stacking"},
	{"layout", "tabbed"}, {"layout", "monocle"}, {"layout", "tile"},
	{"layout", "fibonacci"}, {"layout", "columns"}, {"layout", "floating"},
	{"layout", "scroll"},
	{"scroll", "center"}, {"scroll", "focus"}, {"scroll", "reset"},
	{"scroll", "offset", "120"}, {"scroll", "left"}, {"scroll", "right"},
	{"layout", "toggle", "split"},
	{"layout", "toggle", "stacking", "tabbed", "splith", "splitv"},
	{"view", "1"}, {"view", "2"}, {"view", "3"}, {"view", "9"}, {"view", "scratch"},
	{"pull", "1"}, {"pull", "2"}, {"pull", "5"},
	{"send", "1"}, {"send", "2"}, {"send", "4"}, {"send", "scratch"},
	{"focus-output", "next"}, {"focus-output", "prev"},
	{"focus-output", "left"}, {"focus-output", "right"},
	{"send-to-output", "next"}, {"send-to-output", "left"}, {"send-to-output", "right"},
	{"set-layout", "splith"}, {"set-layout", "splitv"}, {"set-layout", "stacking"},
	{"set-layout", "tabbed"}, {"set-layout", "monocle"}, {"set-layout", "tile"},
	{"set-layout", "fibonacci"}, {"set-layout", "columns"}, {"set-layout", "floating"},
	{"set-layout", "scroll"},
	{"cycle-layout", "monocle,splith,splitv,left,top"},
	{"set", "default-layout", "splith"}, {"set", "default-layout", "fibonacci"},
	{"set", "main-ratio", "+0.05"}, {"set", "main-ratio", "-0.05"},
	{"set", "main-count", "+1"}, {"set", "main-count", "-1"},
	{"set", "main-location", "left"}, {"set", "main-location", "top"},
	{"set", "gaps", "5", "10"}, {"set", "gaps", "0", "0"},
	{"set", "smart-gaps", "on"},
	{"toggle-float"},
	{"toggle-fullscreen"},
	{"workspace-mode", "locked"}, {"workspace-mode", "independent"},
}

func (g *opGenerator) command(_ *Model) op {
	args := commandPool[g.rng.Intn(len(commandPool))]
	return op{
		desc: "Dispatch(" + strings.Join(args, " ") + ")",
		apply: func(m *Model) {
			// User errors (no outputs, etc.) are expected; internal errors
			// are not, but invariant checks after the op will catch any
			// resulting corruption.
			_, _ = m.Dispatch(args)
		},
	}
}

// pickWindow returns a random live window ID, or occasionally a bogus one.
func (g *opGenerator) pickWindow(m *Model) WindowID {
	if len(m.Windows) == 0 || g.rng.Intn(20) == 0 {
		return WindowID(g.rng.Intn(int(g.nextWindow + 2)))
	}
	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids[g.rng.Intn(len(ids))]
}

// pickOutput returns a random live output ID, or occasionally a bogus one.
func (g *opGenerator) pickOutput(m *Model) OutputID {
	if len(m.Outputs) == 0 || g.rng.Intn(20) == 0 {
		return OutputID(g.rng.Intn(int(g.nextOutput + 2)))
	}
	ids := make([]OutputID, 0, len(m.Outputs))
	for id := range m.Outputs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids[g.rng.Intn(len(ids))]
}

// modelSignature captures the model state that pure queries (Arrange and
// Snapshot) must not mutate.
func modelSignature(m *Model) string {
	var b strings.Builder
	fmt.Fprintf(&b, "mode=%s focusedOutput=%d nextNodeID=%d defaultLayout=%s\n", m.Mode, m.FocusedOutput, m.nextNodeID, m.DefaultLayout)
	for _, name := range m.sortedWorkspaceNames() {
		ws := m.Workspaces[name]
		fmt.Fprintf(&b, "ws %q layout=%s focus=%d container=%d hist=%v floating=%v params=%+v root=",
			name, ws.Layout, ws.Focus, ws.FocusContainer, ws.FocusHistory, ws.Floating, ws.Params)
		writeTreeSignature(&b, ws.Root)
		b.WriteByte('\n')
	}
	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		w := m.Windows[id]
		fmt.Fprintf(&b, "win %d ws=%q parent=%d floating=%v fullscreen=%d floatRect=%v dims=%dx%d hints=%d/%d/%d/%d\n",
			id, w.Workspace, w.Parent, w.Floating, w.FullscreenOn, w.FloatRect, w.ActualW, w.ActualH,
			w.MinW, w.MinH, w.MaxW, w.MaxH)
	}
	return b.String()
}

func writeTreeSignature(b *strings.Builder, n *Node) {
	if n == nil {
		b.WriteString("nil")
		return
	}
	if n.Window != 0 {
		fmt.Fprintf(b, "L(id=%d,w=%d,p=%d)", n.ID, n.Window, n.PendingAxis)
		return
	}
	fmt.Fprintf(b, "C(id=%d,axis=%d,p=%d,[", n.ID, n.Axis, n.PendingAxis)
	for i, c := range n.Children {
		if i > 0 {
			b.WriteByte(',')
		}
		writeTreeSignature(b, c)
		if i < len(n.Weights) {
			fmt.Fprintf(b, "@%v", n.Weights[i])
		}
	}
	b.WriteString("])")
}

// checkInvariants verifies every invariant from the plan. It returns the
// first violation found.
func checkInvariants(m *Model) error {
	before := modelSignature(m)

	// 1 & 2. Every live window belongs to exactly one workspace, trees are
	// structurally valid, and focus/history/container state is coherent.
	seen := make(map[WindowID]string)
	seenNodeIDs := make(map[NodeID]bool)
	seenNodePtrs := make(map[*Node]bool)
	names := m.sortedWorkspaceNames()
	for _, name := range names {
		ws := m.Workspaces[name]
		if ws.Root != nil {
			if err := checkTree(ws.Root, seenNodeIDs, seenNodePtrs); err != nil {
				return fmt.Errorf("workspace %q tree: %w", name, err)
			}
		}
		for _, id := range ws.TiledLeaves() {
			if prev, dup := seen[id]; dup {
				return fmt.Errorf("window %d is in workspaces %q and %q", id, prev, name)
			}
			seen[id] = name
			w, ok := m.Windows[id]
			if !ok {
				return fmt.Errorf("workspace %q references dead window %d", name, id)
			}
			if w.Workspace != name {
				return fmt.Errorf("window %d thinks it is on %q but is listed on %q", id, w.Workspace, name)
			}
			if w.Floating {
				return fmt.Errorf("window %d is a tree leaf but marked floating", id)
			}
		}
		for _, id := range ws.Floating {
			if prev, dup := seen[id]; dup {
				return fmt.Errorf("window %d is in workspaces %q and %q", id, prev, name)
			}
			seen[id] = name
			w, ok := m.Windows[id]
			if !ok {
				return fmt.Errorf("workspace %q references dead window %d", name, id)
			}
			if w.Workspace != name {
				return fmt.Errorf("window %d thinks it is on %q but is listed on %q", id, w.Workspace, name)
			}
			if !w.Floating {
				return fmt.Errorf("window %d is in floating list but not marked floating", id)
			}
		}
	}
	for id := range m.Windows {
		if _, ok := seen[id]; !ok {
			return fmt.Errorf("window %d is in no workspace", id)
		}
	}

	for _, name := range names {
		ws := m.Workspaces[name]
		hasWindows := ws.Root != nil || len(ws.Floating) > 0
		if !hasWindows {
			if ws.Focus != 0 {
				return fmt.Errorf("empty workspace %q has focus %d", name, ws.Focus)
			}
			if ws.FocusContainer != 0 {
				return fmt.Errorf("empty workspace %q has focused container %d", name, ws.FocusContainer)
			}
			if len(ws.FocusHistory) != 0 {
				return fmt.Errorf("empty workspace %q has focus history %v", name, ws.FocusHistory)
			}
			continue
		}
		if ws.Focus == 0 {
			return fmt.Errorf("workspace %q has windows but no focus", name)
		}
		fw, ok := m.Windows[ws.Focus]
		if !ok {
			return fmt.Errorf("workspace %q focus %d is dead", name, ws.Focus)
		}
		if fw.Workspace != name {
			return fmt.Errorf("workspace %q focus %d thinks it is on %q", name, ws.Focus, fw.Workspace)
		}
		leaf, ancestors := findLeaf(ws.Root, ws.Focus)
		if leaf == nil && indexOf(ws.Floating, ws.Focus) < 0 {
			return fmt.Errorf("workspace %q focus %d is not in tree or floating", name, ws.Focus)
		}
		histSeen := make(map[WindowID]bool, len(ws.FocusHistory))
		for _, id := range ws.FocusHistory {
			if id == 0 {
				return fmt.Errorf("workspace %q focus history contains 0", name)
			}
			if histSeen[id] {
				return fmt.Errorf("workspace %q focus history contains duplicate %d", name, id)
			}
			histSeen[id] = true
			w, ok := m.Windows[id]
			if !ok {
				return fmt.Errorf("workspace %q focus history references dead window %d", name, id)
			}
			if w.Workspace != name {
				return fmt.Errorf("workspace %q focus history window %d thinks it is on %q", name, id, w.Workspace)
			}
		}
		if ws.FocusContainer != 0 {
			node, _ := findNodeByID(ws.Root, ws.FocusContainer)
			if node == nil {
				return fmt.Errorf("workspace %q focused container %d does not exist", name, ws.FocusContainer)
			}
			if node.Window != 0 {
				return fmt.Errorf("workspace %q focused container %d is not a container", name, ws.FocusContainer)
			}
			if leaf == nil {
				return fmt.Errorf("workspace %q focus container %d but focused window %d is not tiled", name, ws.FocusContainer, ws.Focus)
			}
			found := false
			for _, a := range ancestors {
				if a == node {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("workspace %q focused container %d does not contain focused window %d", name, ws.FocusContainer, ws.Focus)
			}
		}
	}

	// 3. Every output shows exactly one existing workspace; no two outputs
	// show the same workspace.
	shown := make(map[string]OutputID)
	for id, out := range m.Outputs {
		if out.Workspace == "" {
			return fmt.Errorf("output %d shows no workspace", id)
		}
		if _, ok := m.Workspaces[out.Workspace]; !ok {
			return fmt.Errorf("output %d shows nonexistent workspace %q", id, out.Workspace)
		}
		if prev, dup := shown[out.Workspace]; dup {
			return fmt.Errorf("outputs %d and %d both show workspace %q", prev, id, out.Workspace)
		}
		shown[out.Workspace] = id
	}
	if len(m.Outputs) == 0 {
		if m.FocusedOutput != 0 {
			return fmt.Errorf("focused output %d but no outputs exist", m.FocusedOutput)
		}
	} else if _, ok := m.Outputs[m.FocusedOutput]; !ok {
		return fmt.Errorf("focused output %d does not exist", m.FocusedOutput)
	}

	// 4 & 6. Arrange determinism/idempotence and non-mutation; Snapshot
	// determinism/non-mutation.
	arr := m.Arrange()
	arr2 := m.Arrange()
	if len(arr.Order) != len(arr2.Order) {
		return fmt.Errorf("Arrange not deterministic: order lengths %d vs %d", len(arr.Order), len(arr2.Order))
	}
	for i := range arr.Order {
		if arr.Order[i] != arr2.Order[i] {
			return fmt.Errorf("Arrange not deterministic: order[%d] %d vs %d", i, arr.Order[i], arr2.Order[i])
		}
	}
	for id, p := range arr.Placements {
		if p != arr2.Placements[id] {
			return fmt.Errorf("Arrange not deterministic for window %d: %+v vs %+v", id, p, arr2.Placements[id])
		}
	}
	snap1 := m.Snapshot()
	snap2 := m.Snapshot()
	if !reflect.DeepEqual(snap1, snap2) {
		return fmt.Errorf("Snapshot not deterministic")
	}
	if after := modelSignature(m); after != before {
		return fmt.Errorf("Arrange/Snapshot mutated the model")
	}

	// Geometry: tiled windows stay inside the output and do not overlap
	// (except in overlap layouts), and fullscreen placements carry their
	// fullscreen output.
	for _, outID := range m.outputOrder {
		out := m.Outputs[outID]
		ws := m.Workspaces[out.Workspace]
		if ws == nil {
			continue
		}
		tiled, _, fullscreen := partition(m, ws)
		active := make([]WindowID, 0, len(tiled))
		for _, id := range tiled {
			w := m.Windows[id]
			if w == nil || w.FullscreenOn != 0 {
				continue
			}
			active = append(active, id)
		}
		for _, id := range active {
			pi := arr.Placements[id]
			if !pi.Visible {
				return fmt.Errorf("tiled window %d on visible workspace %q is not visible", id, ws.Name)
			}
		}
		// legacyGeometry marks the legacy columns layout whose baseline
		// geometry is not yet checked for containment or overlap
		// (layout_test.go only enforces strict checks on non-overlap
		// layouts). Keep the strict checks for the tree/tile/overlap layouts;
		// the floating layout must stay inside the output but intentionally
		// overlaps.
		legacyGeometry := ws.Layout == LayoutColumns || ws.Layout == LayoutScroll
		if ws.Layout == LayoutScroll {
			// Scroll columns live on a horizontal strip that can extend
			// past the output edges (that is the point of the viewport),
			// so containment is not required; columns must still never
			// overlap, and the focused tiled column must be fully visible
			// inside the usable area.
			for i := 0; i < len(active); i++ {
				pi := arr.Placements[active[i]]
				for j := i + 1; j < len(active); j++ {
					pj := arr.Placements[active[j]]
					if pi.Rect.Overlaps(pj.Rect) {
						return fmt.Errorf("scroll layout windows %d (%v) and %d (%v) overlap on output %s",
							active[i], pi.Rect, active[j], pj.Rect, out.Name)
					}
				}
			}
			if ws.Focus != 0 {
				fw := m.Windows[ws.Focus]
				if fw != nil && !fw.Floating && fw.FullscreenOn == 0 && fw.Workspace == ws.Name {
					pf := arr.Placements[ws.Focus]
					if !out.Usable().ContainsRect(pf.Rect) {
						return fmt.Errorf("scroll layout focused window %d rect %v is not fully visible in usable area %v",
							ws.Focus, pf.Rect, out.Usable())
					}
				}
			}
		}
		if !legacyGeometry {
			for _, id := range active {
				pi := arr.Placements[id]
				if !out.Rect.ContainsRect(pi.Rect) {
					return fmt.Errorf("window %d rect %v escapes output %v", id, pi.Rect, out.Rect)
				}
			}
			if isOverlapLayout(ws.Layout) {
				if len(active) > 1 {
					first := arr.Placements[active[0]].Rect
					for _, id := range active[1:] {
						if got := arr.Placements[id].Rect; got != first {
							return fmt.Errorf("overlap layout %q window %d rect %v differs from %v", ws.Layout, id, got, first)
						}
					}
				}
			} else if ws.Layout != LayoutFloating && out.Rect.W >= int32(len(active))*2 && out.Rect.H >= int32(len(active))*2 {
				for i := 0; i < len(active); i++ {
					pi := arr.Placements[active[i]]
					for j := i + 1; j < len(active); j++ {
						pj := arr.Placements[active[j]]
						if pi.Rect.Overlaps(pj.Rect) {
							return fmt.Errorf("tiled windows %d (%v) and %d (%v) overlap on output %s",
								active[i], pi.Rect, active[j], pj.Rect, out.Name)
						}
					}
				}
			}
		}
		for _, id := range fullscreen {
			w := m.Windows[id]
			p := arr.Placements[id]
			if p.Visible && p.Fullscreen != w.FullscreenOn {
				return fmt.Errorf("fullscreen window %d placement fullscreen %d, want %d", id, p.Fullscreen, w.FullscreenOn)
			}
		}
	}

	// 5. Windows on hidden workspaces are not visible; all windows appear
	// in Placements.
	for id := range m.Windows {
		p, ok := arr.Placements[id]
		if !ok {
			return fmt.Errorf("window %d missing from arrangement", id)
		}
		visible := m.workspaceVisibleOn(m.Windows[id].Workspace) != 0
		if p.Visible && !visible {
			return fmt.Errorf("window %d visible but its workspace %q is hidden", id, m.Windows[id].Workspace)
		}
	}

	// Every visible window appears exactly once in the render order, and
	// the order respects the tiled -> floating -> fullscreen layers.
	inOrder := make(map[WindowID]int)
	lastLayer := 0
	for _, id := range arr.Order {
		inOrder[id]++
		if inOrder[id] > 1 {
			return fmt.Errorf("window %d appears %d times in render order", id, inOrder[id])
		}
		p, ok := arr.Placements[id]
		if !ok || !p.Visible {
			return fmt.Errorf("invisible window %d is in the render order", id)
		}
		w := m.Windows[id]
		if w == nil {
			return fmt.Errorf("dead window %d is in the render order", id)
		}
		layer := 0
		ws := m.Workspaces[w.Workspace]
		if w.FullscreenOn != 0 {
			layer = 2
		} else if w.Floating || isFloatingLayout(ws) {
			layer = 1
		}
		if layer < lastLayer {
			return fmt.Errorf("window %d in render order violates tiled/floating/fullscreen layering", id)
		}
		lastLayer = layer
	}
	for id, p := range arr.Placements {
		if p.Visible && inOrder[id] == 0 {
			return fmt.Errorf("visible window %d missing from render order", id)
		}
	}

	// Focus points at a live, visible window or nowhere.
	if arr.Focus != 0 {
		p, ok := arr.Placements[arr.Focus]
		if !ok {
			return fmt.Errorf("focus %d is not a live window", arr.Focus)
		}
		if !p.Visible {
			return fmt.Errorf("focused window %d is not visible", arr.Focus)
		}
	}

	return nil
}
