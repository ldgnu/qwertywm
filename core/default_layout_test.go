package core

import (
	"strings"
	"testing"
)

func TestDefaultLayoutStartsSplithAndAppearsInSettings(t *testing.T) {
	m := NewModel()
	if m.DefaultLayout != LayoutSplith {
		t.Fatalf("NewModel DefaultLayout = %q, want splith", m.DefaultLayout)
	}
	snap := m.Snapshot()
	if snap.Settings.DefaultLayout != LayoutSplith {
		t.Errorf("snapshot settings default_layout = %q, want splith", snap.Settings.DefaultLayout)
	}
	out := run(t, m, "set", "default-layout", "fibonacci")
	if out != "" {
		t.Errorf("set default-layout returned output %q", out)
	}
	snap = m.Snapshot()
	if snap.Settings.DefaultLayout != LayoutFibonacci {
		t.Errorf("snapshot settings default_layout = %q, want fibonacci", snap.Settings.DefaultLayout)
	}
	// The JSON field name is part of the query surface.
	jsonOut := run(t, m, "get", "settings")
	if !strings.Contains(jsonOut, "\"default_layout\": \"fibonacci\"") {
		t.Errorf("get settings does not expose default_layout:\n%s", jsonOut)
	}
}

func TestSetDefaultLayoutUpdatesNewAndImplicitWorkspaces(t *testing.T) {
	m := twoOutputs()
	// Workspace 1 and 2 exist from startup and use the default layout.
	run(t, m, "set", "default-layout", "fibonacci")
	for _, name := range []string{"1", "2"} {
		if got := m.Workspaces[name].Layout; got != LayoutFibonacci {
			t.Errorf("workspace %q layout = %q, want fibonacci", name, got)
		}
	}
	if got := m.Workspaces["1"].Layout; got != LayoutFibonacci {
		t.Errorf("workspace 1 layout = %q, want fibonacci", got)
	}

	// A workspace created later inherits the new default.
	run(t, m, "view", "5")
	if got := m.Workspaces["5"].Layout; got != LayoutFibonacci {
		t.Errorf("new workspace 5 layout = %q, want fibonacci", got)
	}

	// An explicit layout is not touched when the default changes again.
	run(t, m, "layout", "monocle")
	if got := m.Workspaces["5"].Layout; got != LayoutMonocle {
		t.Fatalf("workspace 5 layout = %q, want monocle", got)
	}
	run(t, m, "set", "default-layout", "columns")
	if got := m.Workspaces["5"].Layout; got != LayoutMonocle {
		t.Errorf("explicit workspace 5 layout changed to %q", got)
	}
	for _, name := range []string{"1", "2"} {
		if got := m.Workspaces[name].Layout; got != LayoutColumns {
			t.Errorf("implicit workspace %q layout = %q, want columns", name, got)
		}
	}
	if got := m.DefaultLayout; got != LayoutColumns {
		t.Errorf("Model.DefaultLayout = %q, want columns", got)
	}
}

func TestSetDefaultLayoutNoopAndValidation(t *testing.T) {
	m := twoOutputs()
	m.ClearChanged()
	run(t, m, "set", "default-layout", "splith")
	if m.Changed() {
		t.Error("setting default-layout to the current default marked changed")
	}

	run(t, m, "set", "default-layout", "fibonacci")
	m.ClearChanged()
	run(t, m, "set", "default-layout", "fibonacci")
	if m.Changed() {
		t.Error("setting default-layout to its current value marked changed")
	}

	for _, bad := range [][]string{
		{"set", "default-layout"},
		{"set", "default-layout", "bogus"},
		{"set", "default-layout", "splith", "extra"},
	} {
		if _, err := m.Dispatch(bad); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", bad)
		}
	}
	if got := m.DefaultLayout; got != LayoutFibonacci {
		t.Errorf("invalid set default-layout changed model to %q", got)
	}
}
