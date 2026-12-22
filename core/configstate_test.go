package core

import (
	"reflect"
	"testing"
)

// applySampleConfig sets one of every kind of config-derived field, the way
// the real config file does.
func applySampleConfig(t *testing.T, m *Model) {
	t.Helper()
	run(t, m, "set", "border-width", "5")
	run(t, m, "set", "border-color-focused", "0x112233")
	run(t, m, "set", "smart-borders", "on")
	run(t, m, "set", "gaps", "4", "8")
	run(t, m, "set", "smart-gaps", "on")
	run(t, m, "set", "focus-follows-cursor", "on")
	run(t, m, "set", "xcursor-theme", "Bibata", "32")
	run(t, m, "workspace-mode", "locked")
	run(t, m, "bind", "Super+Return", "spawn", "kitty")
	run(t, m, "bind", "Super+q", "close")
	run(t, m, "bind-pointer", "Super+Left", "move")
	run(t, m, "rule", "add", "-app-id", "pulsemixer", "float")
	run(t, m, "rule", "add", "-title", "ncpamixer", "float")
	run(t, m, "keyboard-layout", "-model", "pc105", "-variant", "deadtilde", "latam")
	run(t, m, "input", "*", "tap", "enabled")
}

func TestResetConfigStateClearsDerivedStateAndPreservesRuntime(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	// The current default is fibonacci; workspaces 1 and 2 got it on the
	// change, exactly like after the first config load.
	run(t, m, "set", "default-layout", "fibonacci")
	applySampleConfig(t, m)

	m.ResetConfigState()

	// Bindings, pointer bindings, rules and input config are gone.
	if len(m.Bindings) != 0 {
		t.Errorf("Bindings after reset = %d, want 0", len(m.Bindings))
	}
	if len(m.PointerBindings) != 0 {
		t.Errorf("PointerBindings after reset = %d, want 0", len(m.PointerBindings))
	}
	if m.Bindings == nil || m.PointerBindings == nil {
		t.Error("reset left a nil binding map")
	}
	if len(m.Rules) != 0 {
		t.Errorf("Rules after reset = %d, want 0", len(m.Rules))
	}
	if len(m.KeyboardLayouts) != 0 {
		t.Errorf("KeyboardLayouts after reset = %d, want 0", len(m.KeyboardLayouts))
	}
	if len(m.InputSettings) != 0 {
		t.Errorf("InputSettings after reset = %d, want 0", len(m.InputSettings))
	}

	// Visual/behavior settings are back to their defaults.
	if m.Borders != DefaultBorders() {
		t.Errorf("Borders after reset = %+v, want %+v", m.Borders, DefaultBorders())
	}
	if m.FocusFollowsCursor {
		t.Error("FocusFollowsCursor still on after reset")
	}
	if m.XcursorTheme != "" || m.XcursorSize != 0 {
		t.Errorf("xcursor after reset = %q/%d, want empty", m.XcursorTheme, m.XcursorSize)
	}
	if m.Mode != ModeIndependent {
		t.Errorf("Mode after reset = %q, want independent", m.Mode)
	}
	if m.DefaultParams != DefaultLayoutParams() {
		t.Errorf("DefaultParams after reset = %+v, want defaults", m.DefaultParams)
	}

	// Runtime state and DefaultLayout are preserved: no workspace gets
	// retargeted by the reset.
	if m.DefaultLayout != LayoutFibonacci {
		t.Errorf("DefaultLayout after reset = %q, want fibonacci preserved", m.DefaultLayout)
	}
	if len(m.Windows) != 2 {
		t.Errorf("windows after reset = %d, want 2", len(m.Windows))
	}
	for _, name := range []string{"1", "2"} {
		ws, ok := m.Workspaces[name]
		if !ok {
			t.Fatalf("workspace %q disappeared on reset", name)
		}
		if ws.Layout != LayoutFibonacci {
			t.Errorf("workspace %q layout after reset = %q, want fibonacci preserved", name, ws.Layout)
		}
		if ws.Params != DefaultLayoutParams() {
			t.Errorf("workspace %q params after reset = %+v, want defaults", name, ws.Params)
		}
	}
	if !m.Changed() {
		t.Error("reset did not mark the model changed")
	}
}

func TestResetConfigStateThenReapplyDropsRemovedSettings(t *testing.T) {
	m := twoOutputs()
	applySampleConfig(t, m)

	// Re-sourcing a config that sets only a subset of the options.
	m.ResetConfigState()
	run(t, m, "set", "gaps", "1", "1")
	run(t, m, "bind", "Super+Return", "spawn", "foot")

	if len(m.Bindings) != 1 {
		t.Errorf("Bindings after reapply = %d, want 1", len(m.Bindings))
	}
	if len(m.Rules) != 0 {
		t.Errorf("Rules after reapply = %d, want 0 (removed from config)", len(m.Rules))
	}
	if m.Borders.Width != DefaultBorders().Width {
		t.Errorf("border width after reapply = %d, want default (removed from config)", m.Borders.Width)
	}
	if m.Mode != ModeIndependent {
		t.Errorf("workspace mode after reapply = %q, want default independent", m.Mode)
	}
	if got := m.Workspaces["1"].Params.InnerGap; got != 1 {
		t.Errorf("gap after reapply = %d, want 1", got)
	}
	if got := m.Workspaces["1"].Params.SmartGaps; got {
		t.Error("smart-gaps survived the reset")
	}
}

func TestSnapshotRestoreConfigStateRoundTrip(t *testing.T) {
	m := twoOutputs()
	run(t, m, "set", "default-layout", "fibonacci")
	applySampleConfig(t, m)

	prev := m.SnapshotConfigState()
	m.ResetConfigState()
	run(t, m, "set", "gaps", "9", "9")
	run(t, m, "bind", "Super+x", "close")

	m.RestoreConfigState(prev)

	if !reflect.DeepEqual(m.Borders, prev.Borders) {
		t.Errorf("Borders = %+v, want %+v", m.Borders, prev.Borders)
	}
	if !reflect.DeepEqual(m.Bindings, prev.Bindings) {
		t.Errorf("Bindings differ after restore")
	}
	if len(m.Bindings) != 2 {
		t.Errorf("Bindings after restore = %d, want 2", len(m.Bindings))
	}
	if !reflect.DeepEqual(m.PointerBindings, prev.PointerBindings) {
		t.Errorf("PointerBindings differ after restore")
	}
	if !reflect.DeepEqual(m.Rules, prev.Rules) {
		t.Errorf("Rules differ after restore")
	}
	if !reflect.DeepEqual(m.KeyboardLayouts, prev.KeyboardLayouts) {
		t.Errorf("KeyboardLayouts differ after restore")
	}
	if !reflect.DeepEqual(m.InputSettings, prev.InputSettings) {
		t.Errorf("InputSettings differ after restore")
	}
	if m.Mode != prev.Mode || m.XcursorTheme != prev.XcursorTheme || m.XcursorSize != prev.XcursorSize {
		t.Errorf("settings differ after restore")
	}
	if m.Workspaces["1"].Params != prev.WorkspaceParams["1"] {
		t.Errorf("workspace params after restore = %+v, want %+v", m.Workspaces["1"].Params, prev.WorkspaceParams["1"])
	}
	// Snapshot maps must not alias the live maps.
	m.Bindings[bindingKey{}] = Binding{}
	if len(prev.Bindings) != 2 {
		t.Error("snapshot aliases the live Bindings map")
	}
}
