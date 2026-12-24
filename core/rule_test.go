package core

import (
	"strings"
	"testing"
)

func TestRuleFloatByAppID(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "float*", "float")
	run(t, m, "rule", "add", "-app-id", "mpv", "-title", "*- playlist", "float")

	m.WindowAdded(10)
	m.WindowAppID(10, "floating-calculator")
	if !m.Windows[10].Floating {
		t.Errorf("glob app-id rule did not float the window")
	}

	m.WindowAdded(11)
	m.WindowAppID(11, "mpv")
	if m.Windows[11].Floating {
		t.Errorf("two-criteria rule applied with only the app-id matching")
	}
	m.WindowTitle(11, "video.mkv - playlist")
	if !m.Windows[11].Floating {
		t.Errorf("two-criteria rule did not apply once both matched")
	}

	// A window that matches nothing is unaffected.
	m.WindowAdded(12)
	m.WindowAppID(12, "foot")
	if m.Windows[12].Floating {
		t.Errorf("non-matching window floated")
	}
}

func TestRuleReevaluatesOnTitleChange(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-title", "*important*", "float")
	m.WindowAdded(10)
	m.WindowAppID(10, "foot")
	m.WindowDimensions(10, 960, 1080) // window is now displayed
	m.WindowTitle(10, "very important document")
	if !m.Windows[10].Floating {
		t.Errorf("rule did not re-evaluate on title change")
	}
	// The rule still matches: another title change is a no-op (no ping-pong).
	m.WindowTitle(10, "still very important")
	if !m.Windows[10].Floating {
		t.Errorf("rule stopped applying while title still matched")
	}
	// The rule no longer matches: the property it owned reverts.
	m.WindowTitle(10, "just a note")
	if m.Windows[10].Floating {
		t.Errorf("rule-owned float did not revert after rule stopped matching")
	}
}

func TestRuleRespectsManualOverride(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-title", "*term*", "float")
	m.WindowAdded(10)
	m.WindowAppID(10, "foot")
	m.WindowDimensions(10, 960, 1080)
	m.WindowTitle(10, "term")
	if !m.Windows[10].Floating {
		t.Fatalf("setup: rule did not float the window")
	}
	// User manually toggles the window back to tiled...
	run(t, m, "toggle-float")
	if m.Windows[10].Floating {
		t.Fatalf("setup: toggle-float did not tile the window")
	}
	// ...and a title change that keeps the same rule match must not fight it.
	m.WindowTitle(10, "term 2")
	if m.Windows[10].Floating {
		t.Errorf("rule fought a manual toggle on unchanged effect")
	}
}

func TestRuleRegexNegationAndCase(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "re:^dev-(term|editor)$", "-i", "float")
	run(t, m, "rule", "add", "-not-app-id", "*popup*", "-title", "!*dialog*", "ssd")

	m.WindowAdded(10)
	m.WindowAppID(10, "DEV-term")
	if !m.Windows[10].Floating {
		t.Errorf("case-insensitive regex did not match")
	}
	m.WindowAdded(11)
	m.WindowAppID(11, "dev-other")
	if m.Windows[11].Floating {
		t.Errorf("regex matched a non-matching app-id")
	}
	// -not-app-id *popup* and not title *dialog* -> ssd
	if m.Windows[11].DecorationOverride != "ssd" {
		t.Errorf("negated criteria: decoration = %q, want ssd", m.Windows[11].DecorationOverride)
	}
	m.WindowAdded(12)
	m.WindowAppID(12, "my-popup")
	if m.Windows[12].DecorationOverride != "" {
		t.Errorf("negated app-id matched a popup window")
	}
	m.WindowAdded(13)
	m.WindowAppID(13, "foot")
	m.WindowTitle(13, "a dialog")
	if m.Windows[13].DecorationOverride != "" {
		t.Errorf("negated title matched a dialog window")
	}
}

func TestRuleLastMatchWinsPerProperty(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "x", "float")
	run(t, m, "rule", "add", "-app-id", "x", "no-float")
	run(t, m, "rule", "add", "-app-id", "x", "ssd")
	run(t, m, "rule", "add", "-app-id", "x", "border-width", "4")
	m.WindowAdded(10)
	m.WindowAppID(10, "x")
	if m.Windows[10].Floating {
		t.Errorf("last matching rule should win: window floated")
	}
	if m.Windows[10].DecorationOverride != "ssd" {
		t.Errorf("decoration = %q, want ssd", m.Windows[10].DecorationOverride)
	}
	if !m.Windows[10].HasBorderWidthOverride || m.Windows[10].BorderWidthOverride != 4 {
		t.Errorf("border width override = %v/%d, want true/4",
			m.Windows[10].HasBorderWidthOverride, m.Windows[10].BorderWidthOverride)
	}
}

func TestRuleNoFloatOverridesDialogAutoFloat(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "gimp", "no-float")
	m.WindowAdded(10)
	m.WindowAppID(10, "gimp")
	m.WindowAdded(11)
	m.WindowAppID(11, "gimp")
	m.WindowParent(11, 10)
	if m.Windows[11].Floating {
		t.Errorf("no-float rule did not override the dialog auto-float")
	}
}

func TestRuleWorkspaceAndDecoration(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "Slack", "workspace", "9")
	run(t, m, "rule", "add", "-app-id", "emacs", "ssd")
	m.WindowAdded(10)
	m.WindowAppID(10, "Slack")
	if m.Windows[10].Workspace != "9" {
		t.Errorf("workspace rule: window on %q, want 9", m.Windows[10].Workspace)
	}
	m.WindowAdded(11)
	m.WindowAppID(11, "emacs")
	if m.Windows[11].DecorationOverride != "ssd" {
		t.Errorf("ssd rule: override = %q", m.Windows[11].DecorationOverride)
	}
}

func TestRuleOutputAndOutputFocused(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "remote", "output", "HDMI-A-1")
	m.WindowAdded(10)
	m.WindowAppID(10, "remote")
	if w := m.Windows[10]; w.Workspace != "2" {
		t.Errorf("output rule: window on %q, want workspace 2", w.Workspace)
	}
	run(t, m, "view", "5")
	run(t, m, "rule", "add", "-app-id", "here", "output-focused")
	m.WindowAdded(11)
	m.WindowAppID(11, "here")
	if w := m.Windows[11]; w.Workspace != "5" {
		t.Errorf("output-focused rule: window on %q, want 5", w.Workspace)
	}
}

func TestRuleLayoutOnEmptyWorkspace(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "lone", "layout", "monocle", "main-ratio=0.75", "smart-gaps=on")
	m.WindowAdded(10)
	m.WindowAppID(10, "lone")
	ws := m.Workspaces["1"]
	if ws.Layout != LayoutMonocle {
		t.Errorf("layout rule: workspace layout = %q, want monocle", ws.Layout)
	}
	if ws.Params.MainRatio != 0.75 || !ws.Params.SmartGaps {
		t.Errorf("layout rule params not applied: %+v", ws.Params)
	}

	// A non-empty workspace keeps its layout.
	run(t, m, "rule", "add", "-app-id", "lated", "layout", "tabbed")
	m.WindowAdded(11)
	m.WindowAppID(11, "lated")
	if ws.Layout != LayoutMonocle {
		t.Errorf("layout rule changed a non-empty workspace to %q", ws.Layout)
	}
}

func TestRuleFullscreen(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "vid", "fullscreen")
	run(t, m, "rule", "add", "-app-id", "vid", "no-float")
	m.WindowAdded(10)
	m.WindowAppID(10, "vid")
	w := m.Windows[10]
	if w.FullscreenOn != m.FocusedOutput {
		t.Errorf("fullscreen rule: FullscreenOn = %d, want %d", w.FullscreenOn, m.FocusedOutput)
	}
	arr := m.Arrange()
	if p := arr.Placements[10]; p.Fullscreen != m.FocusedOutput {
		t.Errorf("arrangement fullscreen = %d, want %d", p.Fullscreen, m.FocusedOutput)
	}
}

func TestRuleFloatGeometry(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "dlg", "float")
	run(t, m, "rule", "add", "-app-id", "dlg", "size", "800x600")
	run(t, m, "rule", "add", "-app-id", "dlg", "center")
	run(t, m, "rule", "add", "-app-id", "tool", "float")
	run(t, m, "rule", "add", "-app-id", "tool", "pos", "10,20")
	run(t, m, "rule", "add", "-app-id", "tool", "size", "300x200")

	m.WindowAdded(10)
	m.WindowAppID(10, "dlg")
	w := m.Windows[10]
	if !w.Floating {
		t.Fatalf("dlg did not float")
	}
	want := Rect{X: (1920 - 800) / 2, Y: (1080 - 600) / 2, W: 800, H: 600}
	if w.FloatRect != want {
		t.Errorf("centered+size rect = %+v, want %+v", w.FloatRect, want)
	}
	m.WindowAdded(11)
	m.WindowAppID(11, "tool")
	if got, want := m.Windows[11].FloatRect, (Rect{X: 10, Y: 20, W: 300, H: 200}); got != want {
		t.Errorf("pos+size rect = %+v, want %+v", got, want)
	}
}

func TestRuleScratchpad(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "notes", "scratchpad", "notes")
	m.WindowAdded(10)
	m.WindowAppID(10, "notes")
	w := m.Windows[10]
	if w.Scratchpad != "notes" {
		t.Fatalf("Scratchpad = %q, want notes", w.Scratchpad)
	}
	if w.Workspace != scratchpadWorkspace("notes") {
		t.Fatalf("scratchpad window workspace = %q", w.Workspace)
	}
	if p := m.Arrange().Placements[10]; p.Visible {
		t.Errorf("parked scratchpad window is visible")
	}
	// Summon: moves to the focused workspace, floats and centers.
	run(t, m, "scratchpad", "notes")
	if w.Workspace != "1" {
		t.Errorf("summoned scratchpad window workspace = %q, want 1", w.Workspace)
	}
	if !w.Floating {
		t.Errorf("summoned scratchpad window is not floating")
	}
	want := Rect{X: (1920 - 960) / 2, Y: (1080 - 540) / 2, W: 960, H: 540}
	if w.FloatRect != want {
		t.Errorf("summoned rect = %+v, want %+v", w.FloatRect, want)
	}
	if p := m.Arrange().Placements[10]; !p.Visible {
		t.Errorf("summoned scratchpad window is not visible")
	}
	// Toggle again: parked back out of sight.
	run(t, m, "scratchpad", "notes")
	if w.Workspace != scratchpadWorkspace("notes") {
		t.Errorf("re-parked scratchpad window workspace = %q", w.Workspace)
	}
	// Scratchpad workspaces are hidden from workspace cycling.
	for _, n := range m.cycleWorkspaces() {
		if n == scratchpadWorkspace("notes") {
			t.Errorf("scratchpad workspace leaked into cycle list")
		}
	}
}

func TestRuleSticky(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "stick", "sticky")
	m.WindowAdded(10)
	m.WindowAppID(10, "stick")
	m.WindowAdded(11)
	m.WindowAppID(11, "foot")
	if !m.Windows[10].Sticky {
		t.Fatalf("sticky rule did not mark the window")
	}
	run(t, m, "view", "3")
	if w := m.Windows[10]; w.Workspace != "3" {
		t.Errorf("sticky window workspace after view = %q, want 3", w.Workspace)
	}
	if w := m.Windows[11]; w.Workspace != "1" {
		t.Errorf("non-sticky window moved to %q", w.Workspace)
	}
	arr := m.Arrange()
	if !arr.Placements[10].Visible {
		t.Errorf("sticky window not visible on the new workspace")
	}
	if arr.Placements[11].Visible {
		t.Errorf("non-sticky window still visible on hidden workspace")
	}
}

func TestRuleBorderOverrides(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "bord", "border-width", "5")
	run(t, m, "rule", "add", "-app-id", "bord", "border-color-focused", "0xff0000ff")
	run(t, m, "rule", "add", "-app-id", "bord", "border-color-unfocused", "0x00ff00ff")
	m.WindowAdded(10)
	m.WindowAppID(10, "bord")
	w := m.Windows[10]
	if !w.HasBorderWidthOverride || w.BorderWidthOverride != 5 {
		t.Fatalf("border width override = %v/%d", w.HasBorderWidthOverride, w.BorderWidthOverride)
	}
	arr := m.Arrange()
	p := arr.Placements[10]
	if p.Border.Width != 5 {
		t.Errorf("placement border width = %d, want 5", p.Border.Width)
	}
	if p.Border.Color != 0xff0000ff {
		t.Errorf("focused border color = %#x, want 0xff0000ff", p.Border.Color)
	}
	// Inset follows the per-window width: 1920x1080 slot -> 1910x1070.
	if p.Rect.W != 1910 || p.Rect.H != 1070 {
		t.Errorf("inset rect = %dx%d, want 1910x1070", p.Rect.W, p.Rect.H)
	}
	// Unfocused color when focus is elsewhere.
	m.WindowAdded(11)
	m.WindowAppID(11, "other")
	p = m.Arrange().Placements[10]
	if p.Border.Color != 0x00ff00ff {
		t.Errorf("unfocused border color = %#x, want 0x00ff00ff", p.Border.Color)
	}
	// Snapshot exposes the overrides.
	s := m.Snapshot()
	found := false
	for _, ws := range s.Windows {
		if ws.ID == 10 {
			found = true
			if ws.BorderWidthOverride == nil || *ws.BorderWidthOverride != 5 {
				t.Errorf("snapshot border width override = %v", ws.BorderWidthOverride)
			}
		}
	}
	if !found {
		t.Errorf("window 10 missing from snapshot")
	}
}

func TestRuleResetAndReapply(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "app", "float")
	m.WindowAdded(10)
	m.WindowAppID(10, "app")
	if !m.Windows[10].Floating {
		t.Fatalf("rule did not float")
	}
	st := m.SnapshotConfigState()
	m.ResetConfigState()
	if m.Windows[10].Floating {
		t.Errorf("ResetConfigState did not revert rule-owned float")
	}
	m.RestoreConfigState(st)
	m.reapplyRules()
	if !m.Windows[10].Floating {
		t.Errorf("re-applied rules did not float after config restore")
	}
	// Reload sequence: reset then re-add config rules.
	m.ResetConfigState()
	run(t, m, "rule", "add", "-app-id", "app", "float")
	if !m.Windows[10].Floating {
		t.Errorf("rule add after reset did not re-float the window")
	}
}

func TestRuleListAndDel(t *testing.T) {
	m := NewModel()
	run(t, m, "rule", "add", "-app-id", "a", "float")
	run(t, m, "rule", "add", "-title", "b", "csd")
	// Adding a duplicate is a no-op.
	run(t, m, "rule", "add", "-app-id", "a", "float")
	out := run(t, m, "rule", "list")
	if len(strings.Split(out, "\n")) != 2 {
		t.Errorf("rule list:\n%s", out)
	}
	if !strings.Contains(out, "0: ") || !strings.Contains(out, "1: ") {
		t.Errorf("rule list is not indexed/deterministic:\n%s", out)
	}
	run(t, m, "rule", "del", "-app-id", "a", "float")
	out = run(t, m, "rule", "list")
	if strings.Contains(out, "app-id") {
		t.Errorf("rule not deleted:\n%s", out)
	}
	if _, err := m.Dispatch([]string{"rule", "del", "-app-id", "nope", "float"}); err == nil {
		t.Error("deleting a nonexistent rule succeeded")
	}
	// Errors.
	for _, bad := range [][]string{
		{"rule", "add", "float"},                       // no criteria
		{"rule", "add", "-app-id", "x", "explode"},     // bad action
		{"rule", "add", "-app-id", "[", "float"},       // bad glob
		{"rule", "add", "-app-id", "re:(", "float"},    // bad regex
		{"rule", "add", "-app-id", "x", "workspace"},   // missing arg
		{"rule", "add", "-app-id", "x", "float", "yo"}, // extra arg
		{"rule", "add", "-app-id", "x", "size", "bad"}, // bad size
		{"rule", "add", "-app-id", "x", "pos", "1"},    // bad pos
		{"rule", "add", "-app-id", "x", "border-width", "-1"},
		{"rule", "add", "-app-id", "x", "border-color-focused", "zz"},
		{"rule", "add", "-title", "x", "-bogus", "float"},
	} {
		if _, err := m.Dispatch(bad); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", bad)
		}
	}
}

func TestRuleTestCommand(t *testing.T) {
	m := NewModel()
	run(t, m, "rule", "add", "-app-id", "re:^foo", "-i", "float")
	run(t, m, "rule", "add", "-title", "*bar*", "workspace", "4")
	out := run(t, m, "rule", "test", "FOOBAR", "a bar here")
	if !strings.Contains(out, `input app_id="FOOBAR" title="a bar here"`) {
		t.Errorf("rule test header:\n%s", out)
	}
	if !strings.Contains(out, "rule 0:") || !strings.Contains(out, "-> match") {
		t.Errorf("rule test matches:\n%s", out)
	}
	if !strings.Contains(out, "result: float=on workspace=4") {
		t.Errorf("rule test result:\n%s", out)
	}
	out = run(t, m, "rule", "test", "nope", "nothing")
	if !strings.Contains(out, "-> no match") || !strings.Contains(out, "result: (none)") {
		t.Errorf("rule test negative case:\n%s", out)
	}
}

func TestRestoreWindowRuleProperties(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAppID(10, "foot")
	run(t, m, "restore-window", "10", "workspace", "2",
		"floating", "10", "20", "300", "200",
		"sticky", "on", "scratchpad", "notes", "decoration", "ssd",
		"border-width", "4",
		"border-color-focused", "0xff0000ff",
		"border-color-unfocused", "0x00ff00ff",
		"border-color-urgent", "0x0000ffff")
	w := m.Windows[10]
	if !w.Sticky || w.Scratchpad != "notes" || w.DecorationOverride != "ssd" {
		t.Errorf("restored props: sticky=%v scratchpad=%q decoration=%q", w.Sticky, w.Scratchpad, w.DecorationOverride)
	}
	if !w.HasBorderWidthOverride || w.BorderWidthOverride != 4 {
		t.Errorf("restored border width = %v/%d", w.HasBorderWidthOverride, w.BorderWidthOverride)
	}
	if !w.HasBorderColorFocusedOverride || w.BorderColorFocusedOverride != 0xff0000ff ||
		!w.HasBorderColorUnfocusedOverride || w.BorderColorUnfocusedOverride != 0x00ff00ff ||
		!w.HasBorderColorUrgentOverride || w.BorderColorUrgentOverride != 0x0000ffff {
		t.Errorf("restored border colors not all set")
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}
