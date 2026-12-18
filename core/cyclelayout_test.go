package core

import "testing"

func TestCycleLayout(t *testing.T) {
	m := twoOutputs()
	ws := m.focusedWorkspace()
	// Default state: splith.
	if got := currentLayoutSpec(ws); got != "splith" {
		t.Fatalf("initial layout spec = %q, want splith", got)
	}

	// splith is in the list, so the first invocation advances to the next
	// entry after it: left (legacy tile + main-location).
	run(t, m, "cycle-layout", "monocle,splith,left,top")
	if ws.Layout != LayoutTile || ws.Params.MainLocation != MainLeft {
		t.Fatalf("after cycle 1: layout=%v loc=%v, want tile/left", ws.Layout, ws.Params.MainLocation)
	}
	run(t, m, "cycle-layout", "monocle,splith,left,top")
	if ws.Layout != LayoutTile || ws.Params.MainLocation != MainTop {
		t.Fatalf("after cycle 2: layout=%v loc=%v, want tile/top", ws.Layout, ws.Params.MainLocation)
	}
	// Monocle preserves the main location for the trip back to tile.
	run(t, m, "cycle-layout", "monocle,splith,left,top")
	if ws.Layout != LayoutMonocle {
		t.Fatalf("after cycle 3: layout=%v, want monocle", ws.Layout)
	}
	run(t, m, "cycle-layout", "monocle,splith,left,top")
	if ws.Layout != LayoutSplith {
		t.Fatalf("after cycle 4: layout=%v, want splith", ws.Layout)
	}
	if ws.Params.MainLocation != MainTop {
		t.Errorf("main location not preserved across cycle: %v", ws.Params.MainLocation)
	}

	// New sway-like layouts cycle too without losing the location.
	run(t, m, "cycle-layout", "stacking,tabbed,splith,splitv")
	if ws.Layout != LayoutSplitV {
		t.Fatalf("from splith: layout=%v, want splitv", ws.Layout)
	}
	run(t, m, "cycle-layout", "stacking,tabbed,splith,splitv")
	if ws.Layout != LayoutStacking {
		t.Fatalf("from splitv (wrap): layout=%v, want stacking", ws.Layout)
	}
	run(t, m, "cycle-layout", "stacking,tabbed,splith,splitv")
	if ws.Layout != LayoutTabbed {
		t.Fatalf("from stacking: layout=%v, want tabbed", ws.Layout)
	}

	// A current state outside the list jumps to the first entry.
	run(t, m, "set-layout", "tile")
	run(t, m, "set", "main-location", "right")
	run(t, m, "cycle-layout", "monocle,left,top")
	if ws.Layout != LayoutMonocle {
		t.Fatalf("from outside the list: layout=%v, want monocle (first entry)", ws.Layout)
	}

	// The cycle is per workspace: the other workspace stays on the default
	// splith layout.
	run(t, m, "focus-output", "right")
	if got := currentLayoutSpec(m.focusedWorkspace()); got != "splith" {
		t.Errorf("cycle-layout leaked to another workspace: %q", got)
	}

	// Errors.
	for _, bad := range [][]string{
		{"cycle-layout"},
		{"cycle-layout", "monocle"},
		{"cycle-layout", "monocle,sideways"},
		{"cycle-layout", "monocle,left", "extra"},
	} {
		if _, err := m.Dispatch(bad); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", bad)
		}
	}
}
