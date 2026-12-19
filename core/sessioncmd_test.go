package core

import (
	"strings"
	"testing"
)

func TestRestoreWorkspaceVisibilityLayoutAndParams(t *testing.T) {
	m := twoOutputs()
	// DP-1 (1) shows ws 1, HDMI-A-1 (2) shows ws 2. Focus starts on DP-1.
	run(t, m, "restore-workspace", "HDMI-A-1", "5", "fibonacci",
		"main-ratio=0.75", "main-count=2", "main-location=right")
	if got := m.Outputs[2].Workspace; got != "5" {
		t.Errorf("HDMI-A-1 workspace = %q, want 5", got)
	}
	if m.FocusedOutput != 1 {
		t.Errorf("focused output = %d, want 1 (restore must not steal focus)", m.FocusedOutput)
	}
	ws := m.Workspaces["5"]
	if ws == nil {
		t.Fatal("workspace 5 not created")
	}
	if ws.Layout != LayoutFibonacci || ws.Params.MainRatio != 0.75 ||
		ws.Params.MainCount != 2 || ws.Params.MainLocation != MainRight {
		t.Errorf("workspace 5 = layout %q params %+v", ws.Layout, ws.Params)
	}
	// Params clamp out-of-range values instead of rejecting.
	run(t, m, "restore-workspace", "HDMI-A-1", "5", "splith", "main-ratio=9", "main-count=0")
	if ws.Params.MainRatio != 0.9 || ws.Params.MainCount != 1 {
		t.Errorf("params not clamped: %+v", ws.Params)
	}
	if ws.Layout != LayoutSplith {
		t.Errorf("layout = %q, want splith", ws.Layout)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestRestoreWorkspaceHiddenAndSwap(t *testing.T) {
	m := twoOutputs()
	// Hidden workspace: "-" does not make it visible anywhere.
	if err := checkInvariantsAfter(t, m, "restore-workspace", "-", "9", "columns", "main-ratio=0.4"); err != nil {
		t.Fatal(err)
	}
	if got := m.workspaceVisibleOn("9"); got != 0 {
		t.Errorf("hidden workspace 9 visible on output %d", got)
	}
	if ws := m.Workspaces["9"]; ws == nil || ws.Layout != LayoutColumns || ws.Params.MainRatio != 0.4 {
		t.Errorf("workspace 9 = %+v", ws)
	}
	// Workspace 1 is on DP-1; asking for it on HDMI-A-1 swaps DP-1 to HDMI's
	// previous workspace (2) so each workspace stays visible once.
	if err := checkInvariantsAfter(t, m, "restore-workspace", "HDMI-A-1", "1", "splith"); err != nil {
		t.Fatal(err)
	}
	if m.Outputs[2].Workspace != "1" || m.Outputs[1].Workspace != "2" {
		t.Errorf("after swap DP-1=%q HDMI=%q, want 2/1", m.Outputs[1].Workspace, m.Outputs[2].Workspace)
	}
	// Unknown output does not view anywhere but still ensures workspace.
	if err := checkInvariantsAfter(t, m, "restore-workspace", "NOPE", "8", "tabbed"); err != nil {
		t.Fatal(err)
	}
	if m.Workspaces["8"] == nil || m.workspaceVisibleOn("8") != 0 {
		t.Errorf("unknown-output restore mishandled workspace 8")
	}
}

func TestRestoreWorkspaceLockedMode(t *testing.T) {
	m := twoOutputs()
	run(t, m, "workspace-mode", "locked")
	run(t, m, "restore-workspace", "HDMI-A-1", "3", "stacking")
	if got := m.Outputs[2].Workspace; got != "3@HDMI-A-1" {
		t.Errorf("locked HDMI workspace = %q, want 3@HDMI-A-1", got)
	}
	// Already-internal names are not double-suffixed.
	run(t, m, "restore-workspace", "HDMI-A-1", "3@HDMI-A-1", "splith")
	if got := m.Outputs[2].Workspace; got != "3@HDMI-A-1" {
		t.Errorf("locked restore created %q, want 3@HDMI-A-1", got)
	}
	if m.Workspaces["3@HDMI-A-1"].Layout != LayoutSplith {
		t.Errorf("layout = %q", m.Workspaces["3@HDMI-A-1"].Layout)
	}
}

func TestRestoreWorkspaceErrors(t *testing.T) {
	m := twoOutputs()
	for _, args := range [][]string{
		{"restore-workspace"},
		{"restore-workspace", "HDMI-A-1", "1"},
		{"restore-workspace", "HDMI-A-1", "1", "bogus"},
		{"restore-workspace", "HDMI-A-1", "1", "splith", "main-ratio=abc"},
		{"restore-workspace", "HDMI-A-1", "1", "splith", "main-ratio=NaN"},
		{"restore-workspace", "HDMI-A-1", "1", "splith", "main-count=x"},
		{"restore-workspace", "HDMI-A-1", "1", "splith", "main-location=middle"},
		{"restore-workspace", "HDMI-A-1", "1", "splith", "bogus=1"},
		{"restore-workspace", "HDMI-A-1", "1", "splith", "noequals"},
	} {
		if _, err := m.Dispatch(args); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", args)
		}
	}
}

func TestRestoreWindowAllOptions(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	// Window 10 starts on ws 1 (DP-1), tiled. Restore it onto workspace 4
	// floating with a rect, fullscreen and focus.
	if err := checkInvariantsAfter(t, m, "restore-window", "10", "workspace", "4",
		"floating", "100", "120", "500", "400", "fullscreen", "on", "focus"); err != nil {
		t.Fatal(err)
	}
	w := m.Windows[10]
	if w.Workspace != "4" || !w.Floating {
		t.Errorf("window 10 = ws %q floating %v", w.Workspace, w.Floating)
	}
	if w.FloatRect != (Rect{X: 100, Y: 120, W: 500, H: 400}) {
		t.Errorf("FloatRect = %v", w.FloatRect)
	}
	if w.FullscreenOn == 0 {
		t.Error("window 10 not fullscreen")
	}
	if m.Workspaces["4"].Focus != 10 {
		t.Errorf("workspace 4 focus = %d, want 10", m.Workspaces["4"].Focus)
	}
	if m.Outputs[1].Workspace != "1" || m.Workspaces["1"].Focus != 11 {
		t.Errorf("origin ws focus = %d, output workspace %q", m.Workspaces["1"].Focus, m.Outputs[1].Workspace)
	}
	// Fullscreen off + tiled + move back to ws1 + focus.
	if err := checkInvariantsAfter(t, m, "restore-window", "10", "workspace", "1",
		"tiled", "fullscreen", "off", "focus"); err != nil {
		t.Fatal(err)
	}
	w = m.Windows[10]
	if w.Workspace != "1" || w.Floating || w.FullscreenOn != 0 {
		t.Errorf("window 10 after tiled/off = ws %q floating %v fullscreen %d", w.Workspace, w.Floating, w.FullscreenOn)
	}
	if m.FocusedWindow() == nil || m.FocusedWindow().ID != 10 {
		t.Errorf("focused window = %+v, want 10", m.FocusedWindow())
	}
}

func TestRestoreWindowClampsRectAndFocusOutput(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	// Output 1 is 1920x1080 at origin; clamp an oversized/offscreen rect.
	run(t, m, "restore-window", "10", "floating", "1700", "900", "500", "400")
	w := m.Windows[10]
	if w.FloatRect != (Rect{X: 1420, Y: 680, W: 500, H: 400}) {
		t.Errorf("clamped rect = %v, want 1420,680 500x400", w.FloatRect)
	}
	// Move to workspace 5 on HDMI-A-1 (focused output DP-1); focus follows
	// the window's visible workspace output.
	run(t, m, "restore-workspace", "HDMI-A-1", "5", "splith")
	run(t, m, "restore-window", "10", "workspace", "5", "focus")
	w = m.Windows[10]
	if w.Workspace != "5" {
		t.Errorf("window workspace = %q, want 5", w.Workspace)
	}
	if m.FocusedOutput != 2 {
		t.Errorf("focused output = %d, want 2 (workspace 5 is on HDMI-A-1)", m.FocusedOutput)
	}
	if m.Workspaces["5"].Focus != 10 {
		t.Errorf("workspace 5 focus = %d", m.Workspaces["5"].Focus)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestRestoreWindowNoOpAndErrors(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	// No options is a no-op that keeps the window intact.
	if err := checkInvariantsAfter(t, m, "restore-window", "10"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"restore-window"},
		{"restore-window", "abc"},
		{"restore-window", "999"},
		{"restore-window", "10", "bogus"},
		{"restore-window", "10", "workspace"},
		{"restore-window", "10", "floating", "0", "0", "0", "100"},
		{"restore-window", "10", "floating", "0", "0", "100", "-5"},
		{"restore-window", "10", "floating", "40000", "0", "100", "100"},
		{"restore-window", "10", "floating", "0", "0", "20000", "100"},
		{"restore-window", "10", "floating", "a", "0", "100", "100"},
		{"restore-window", "10", "fullscreen"},
		{"restore-window", "10", "fullscreen", "maybe"},
	} {
		if _, err := m.Dispatch(args); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", args)
		}
	}
	// Unknown ID must not create or corrupt anything.
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestRestoreWindowUnknownIDErrorMentionsWindow(t *testing.T) {
	m := twoOutputs()
	_, err := m.Dispatch([]string{"restore-window", "42", "focus"})
	if err == nil || !strings.Contains(err.Error(), "no such window 42") {
		t.Errorf("error = %v, want no such window 42", err)
	}
}

// TestRestoreSequenceOverMultipleOutputs drives a realistic restore sequence
// (workspaces/layouts/params, windows moved/floated/fullscreen/focused) and
// checks the model invariants after every step.
func TestRestoreSequenceOverMultipleOutputs(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11)
	m.WindowAdded(12)
	steps := [][]string{
		{"restore-workspace", "DP-1", "2", "fibonacci", "main-ratio=0.6", "main-count=1", "main-location=left"},
		{"restore-workspace", "HDMI-A-1", "11", "columns", "main-ratio=0.5", "main-count=2"},
		{"restore-window", "10", "workspace", "2", "floating", "10", "20", "300", "200"},
		{"restore-window", "11", "workspace", "11", "focus"},
		{"restore-window", "12", "workspace", "11", "fullscreen", "on"},
		{"restore-window", "10", "tiled"},
		{"restore-window", "12", "fullscreen", "off"},
		{"restore-window", "11", "focus"},
		{"focus-output", "DP-1"},
	}
	for _, args := range steps {
		if err := checkInvariantsAfter(t, m, args...); err != nil {
			t.Fatalf("Dispatch(%v): %v", args, err)
		}
	}
}

func checkInvariantsAfter(t *testing.T, m *Model, args ...string) error {
	t.Helper()
	if _, err := m.Dispatch(args); err != nil {
		return err
	}
	return checkInvariants(m)
}

func TestRestoreWindowFloatingWithoutRectAndFullscreenOff(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowDimensions(10, 800, 600)
	run(t, m, "toggle-fullscreen")
	if m.Windows[10].FullscreenOn == 0 {
		t.Fatal("setup: window not fullscreen")
	}
	if err := checkInvariantsAfter(t, m, "restore-window", "10", "floating", "fullscreen", "off"); err != nil {
		t.Fatal(err)
	}
	w := m.Windows[10]
	if !w.Floating {
		t.Error("window not floating")
	}
	if w.FullscreenOn != 0 {
		t.Errorf("fullscreen = %d, want off", w.FullscreenOn)
	}
	// "floating" without a rect centers using the known actual dimensions
	// (1920x1080 output, 800x600 window).
	if w.FloatRect != (Rect{X: 560, Y: 240, W: 800, H: 600}) {
		t.Errorf("default floating rect = %v, want 560,240 800x600", w.FloatRect)
	}
	// Without known dimensions it still gets a non-empty centered rect.
	m.WindowAdded(11)
	if err := checkInvariantsAfter(t, m, "restore-window", "11", "floating"); err != nil {
		t.Fatal(err)
	}
	if m.Windows[11].FloatRect.Empty() {
		t.Error("floating without rect produced empty FloatRect")
	}
}

func TestRestoreWindowLockedWorkspaceResolution(t *testing.T) {
	m := twoOutputs()
	run(t, m, "workspace-mode", "locked")
	// Establish locked workspaces on each output.
	run(t, m, "restore-workspace", "DP-1", "1", "splith")
	run(t, m, "restore-workspace", "HDMI-A-1", "3", "stacking")
	if m.Outputs[1].Workspace != "1@DP-1" || m.Outputs[2].Workspace != "3@HDMI-A-1" {
		t.Fatalf("setup locked workspaces: %q / %q", m.Outputs[1].Workspace, m.Outputs[2].Workspace)
	}
	m.WindowAdded(10)
	m.WindowAdded(11)
	// Internal locked workspace name is used verbatim (no double suffix).
	if err := checkInvariantsAfter(t, m, "restore-window", "10", "workspace", "3@HDMI-A-1"); err != nil {
		t.Fatal(err)
	}
	if m.Windows[10].Workspace != "3@HDMI-A-1" {
		t.Errorf("window 10 workspace = %q, want 3@HDMI-A-1", m.Windows[10].Workspace)
	}
	// A plain (user-facing) workspace name resolves against the focused
	// output in locked mode instead of creating a bare hidden workspace.
	run(t, m, "focus-output", "DP-1")
	if err := checkInvariantsAfter(t, m, "restore-window", "11", "workspace", "9"); err != nil {
		t.Fatal(err)
	}
	if m.Windows[11].Workspace != "9@DP-1" {
		t.Errorf("window 11 workspace = %q, want 9@DP-1", m.Windows[11].Workspace)
	}
	if _, exists := m.Workspaces["9"]; exists {
		t.Error("plain workspace 9 was created in locked mode")
	}
}
