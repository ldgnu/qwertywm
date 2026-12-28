package core

import (
	"strings"
	"testing"
)

// addScratchpadWindow creates a window that a "scratchpad <name>" rule parks
// on the named scratchpad and returns its id.
func addScratchpadWindow(m *Model, id WindowID, app, name string) *Window {
	m.WindowAdded(id)
	m.WindowAppID(id, app)
	return m.Windows[id]
}

func TestScratchpadRuleParksWindowHidden(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "mpv", "scratchpad", "music")
	w := addScratchpadWindow(m, 10, "mpv", "music")
	if w.Scratchpad != "music" {
		t.Errorf("window scratchpad = %q, want music", w.Scratchpad)
	}
	if !w.Floating {
		t.Error("scratchpad window is not floating")
	}
	if w.Workspace != "scratchpad:music" {
		t.Errorf("window workspace = %q, want scratchpad:music", w.Workspace)
	}
	if got := m.workspaceVisibleOn("scratchpad:music"); got != 0 {
		t.Errorf("scratchpad workspace visible on output %d", got)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}

	snap := m.Snapshot()
	for _, ws := range snap.Workspaces {
		if isScratchpadWorkspace(ws.Name) {
			t.Errorf("snapshot leaks scratchpad workspace %q", ws.Name)
		}
	}
	if len(snap.Scratchpads) != 1 || snap.Scratchpads[0].Name != "music" ||
		snap.Scratchpads[0].Window != 10 || snap.Scratchpads[0].Shown {
		t.Errorf("scratchpad snapshot = %+v", snap.Scratchpads)
	}
	found := false
	for _, ws := range snap.Windows {
		if ws.ID == 10 {
			found = true
			if ws.Scratchpad != "music" {
				t.Errorf("window snapshot scratchpad = %q", ws.Scratchpad)
			}
		}
	}
	if !found {
		t.Error("parked scratchpad window missing from snapshot")
	}
	for _, name := range m.cycleWorkspaces() {
		if isScratchpadWorkspace(name) {
			t.Errorf("cycleWorkspaces includes %q", name)
		}
	}
	if _, err := m.Dispatch([]string{"view", "scratchpad:music"}); err == nil {
		t.Error("viewing a scratchpad workspace succeeded, want error")
	}
}

func TestScratchpadToggleFocusAndIdempotence(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	m.WindowAdded(11) // focused on ws 1
	run(t, m, "rule", "add", "-app-id", "mpv", "scratchpad", "music")
	addScratchpadWindow(m, 12, "mpv", "music")
	if m.Workspaces["1"].Focus != 11 {
		t.Fatalf("focus after parking = %d, want 11", m.Workspaces["1"].Focus)
	}

	// Toggle shows: floating, centered, focused on the current workspace.
	if err := checkInvariantsAfter(t, m, "scratchpad", "toggle", "music"); err != nil {
		t.Fatal(err)
	}
	w := m.Windows[12]
	if w.Workspace != "1" || !w.Floating {
		t.Errorf("shown window = ws %q floating=%v", w.Workspace, w.Floating)
	}
	if m.Workspaces["1"].Focus != 12 {
		t.Errorf("focus = %d, want scratchpad 12", m.Workspaces["1"].Focus)
	}
	area := m.outputAreaForWorkspace("1")
	ww := area.W * scratchpadDefaultNum / scratchpadDefaultDen
	wh := area.H * scratchpadDefaultNum / scratchpadDefaultDen
	if want := area.CenterIn(ww, wh); w.FloatRect != want {
		t.Errorf("float rect = %+v, want centered %+v", w.FloatRect, want)
	}
	if sc := m.Scratchpads["music"]; sc == nil || !sc.Shown || sc.ShownWorkspace != "1" {
		t.Errorf("scratchpad state = %+v", sc)
	}
	if !strings.Contains(run(t, m, "scratchpad", "list"), "music window=12") {
		t.Error("list does not report the window")
	}

	// Showing again is idempotent and keeps focus on the scratchpad.
	if err := checkInvariantsAfter(t, m, "scratchpad", "show", "music"); err != nil {
		t.Fatal(err)
	}
	if m.Workspaces["1"].Focus != 12 {
		t.Errorf("focus after idempotent show = %d, want 12", m.Workspaces["1"].Focus)
	}

	// Toggle hides: parked again and focus returns to the previous window.
	if err := checkInvariantsAfter(t, m, "scratchpad", "toggle", "music"); err != nil {
		t.Fatal(err)
	}
	if w.Workspace != "scratchpad:music" {
		t.Errorf("hidden window workspace = %q", w.Workspace)
	}
	if m.Workspaces["1"].Focus != 11 {
		t.Errorf("focus after hide = %d, want previous 11", m.Workspaces["1"].Focus)
	}
	if sc := m.Scratchpads["music"]; sc.Shown {
		t.Error("scratchpad still marked shown after hide")
	}
	// Hiding an already hidden scratchpad is a no-op.
	if err := checkInvariantsAfter(t, m, "scratchpad", "hide", "music"); err != nil {
		t.Fatal(err)
	}
}

func TestScratchpadMultipleSizeAndSpawn(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "mpv", "scratchpad", "music")
	run(t, m, "rule", "add", "-app-id", "foot", "scratchpad", "notes")
	run(t, m, "scratchpad", "add", "notes", "size", "900x600", "spawn", "foot", "-e", "vim")
	addScratchpadWindow(m, 10, "mpv", "music")
	addScratchpadWindow(m, 11, "foot", "notes")
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
	list := run(t, m, "scratchpad", "list")
	if !strings.Contains(list, "notes window=11 size=900x600") {
		t.Errorf("list missing notes options:\n%s", list)
	}
	if !strings.Contains(list, `spawn="foot -e vim"`) {
		t.Errorf("list missing spawn:\n%s", list)
	}

	run(t, m, "scratchpad", "show", "music")
	sc := m.Scratchpads["music"]
	area := m.outputAreaForWorkspace("1")
	if sc.Shown && (m.Windows[10].FloatRect.W != area.W*3/5 || m.Windows[10].FloatRect.H != area.H*3/5) {
		t.Errorf("default size = %+v", m.Windows[10].FloatRect)
	}
	if m.Scratchpads["notes"].Shown {
		t.Error("showing music also showed notes")
	}
	run(t, m, "scratchpad", "toggle", "notes")
	nw := m.Windows[11]
	if nw.Workspace != "1" || !nw.Floating {
		t.Fatalf("notes window = ws %q floating=%v", nw.Workspace, nw.Floating)
	}
	if nw.FloatRect.W != 900 || nw.FloatRect.H != 600 {
		t.Errorf("notes size = %dx%d, want 900x600", nw.FloatRect.W, nw.FloatRect.H)
	}
	if m.Workspaces["1"].Focus != 11 {
		t.Errorf("focus = %d, want notes 11", m.Workspaces["1"].Focus)
	}
	// Hiding notes restores focus to the other scratchpad that was shown.
	run(t, m, "scratchpad", "hide", "notes")
	if m.Workspaces["1"].Focus != 10 {
		t.Errorf("focus after hiding notes = %d, want 10", m.Workspaces["1"].Focus)
	}
}

func TestScratchpadSpawnWithoutWindow(t *testing.T) {
	m := twoOutputs()
	run(t, m, "scratchpad", "add", "notes", "spawn", "foot")
	before := len(m.SpawnRequests)
	run(t, m, "scratchpad", "toggle", "notes")
	if len(m.SpawnRequests) != before+1 || m.SpawnRequests[len(m.SpawnRequests)-1] != "foot" {
		t.Errorf("spawn requests = %v", m.SpawnRequests[before:])
	}
	if m.Scratchpads["notes"].Shown {
		t.Error("scratchpad shown without a window")
	}
	// A scratchpad without window or spawn reports a clear error.
	run(t, m, "scratchpad", "add", "empty")
	if _, err := m.Dispatch([]string{"scratchpad", "show", "empty"}); err == nil ||
		!strings.Contains(err.Error(), "has no window") {
		t.Errorf("show empty scratchpad err = %v", err)
	}
}

func TestScratchpadHidesOnWorkspaceAndOutputSwitch(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "mpv", "scratchpad", "music")
	addScratchpadWindow(m, 10, "mpv", "music")
	run(t, m, "scratchpad", "show", "music")
	if !m.Scratchpads["music"].Shown {
		t.Fatal("scratchpad not shown")
	}
	if err := checkInvariantsAfter(t, m, "view", "2"); err != nil {
		t.Fatal(err)
	}
	if m.Scratchpads["music"].Shown {
		t.Error("changing workspace did not hide the scratchpad")
	}
	if m.Windows[10].Workspace != "scratchpad:music" {
		t.Errorf("window workspace = %q, want parked", m.Windows[10].Workspace)
	}

	// Showing on DP-1 then focusing HDMI-A-1 hides it.
	run(t, m, "view", "1")
	run(t, m, "scratchpad", "show", "music")
	if err := checkInvariantsAfter(t, m, "focus-output", "HDMI-A-1"); err != nil {
		t.Fatal(err)
	}
	if m.Scratchpads["music"].Shown {
		t.Error("focusing another output did not hide the scratchpad")
	}
	// It can be summoned on the newly focused output.
	run(t, m, "scratchpad", "toggle", "music")
	if got := m.Outputs[2].Workspace; m.Windows[10].Workspace != got {
		t.Errorf("scratchpad workspace = %q, want HDMI output workspace %q", m.Windows[10].Workspace, got)
	}
}

func TestScratchpadPersistenceReloadAndSnapshot(t *testing.T) {
	m := twoOutputs()
	run(t, m, "rule", "add", "-app-id", "mpv", "scratchpad", "music")
	run(t, m, "scratchpad", "add", "music", "size", "800x500")
	addScratchpadWindow(m, 10, "mpv", "music")
	run(t, m, "scratchpad", "show", "music")

	snap := m.Snapshot()
	if len(snap.Scratchpads) != 1 || !snap.Scratchpads[0].Shown ||
		snap.Scratchpads[0].ShownWorkspace != "1" || snap.Scratchpads[0].Width != 800 {
		t.Errorf("snapshot scratchpads = %+v", snap.Scratchpads)
	}
	// reload-config resets config-derived state only: scratchpads, their
	// window assignment and their shown state survive.
	cfg := m.SnapshotConfigState()
	run(t, m, "rule", "add", "-app-id", "foot", "float")
	m.RestoreConfigState(cfg)
	m.Rules = nil
	if sc := m.Scratchpads["music"]; sc == nil || !sc.Shown || sc.Window != 10 {
		t.Errorf("reload lost scratchpad state: %+v", sc)
	}
	if m.Windows[10].Scratchpad != "music" {
		t.Error("reload lost window scratchpad assignment")
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants after reload: %v", err)
	}
}

func TestScratchpadRestoreWindowAndRemove(t *testing.T) {
	m := twoOutputs()
	// A restored session window joins its scratchpad and stays parked.
	m.WindowAdded(10)
	if err := checkInvariantsAfter(t, m, "restore-window", "10", "scratchpad", "notes"); err != nil {
		t.Fatal(err)
	}
	w := m.Windows[10]
	if w.Scratchpad != "notes" || w.Workspace != "scratchpad:notes" || !w.Floating {
		t.Errorf("restored scratchpad window = %+v", w)
	}
	if sc := m.Scratchpads["notes"]; sc == nil || sc.Shown {
		t.Errorf("scratchpad after restore = %+v", sc)
	}

	// remove releases the window back to the focused workspace.
	if err := checkInvariantsAfter(t, m, "scratchpad", "remove", "notes"); err != nil {
		t.Fatal(err)
	}
	if w.Scratchpad != "" {
		t.Errorf("window still assigned after remove: %q", w.Scratchpad)
	}
	if w.Workspace == "scratchpad:notes" {
		t.Error("window left on the removed scratchpad workspace")
	}
	if _, ok := m.Scratchpads["notes"]; ok {
		t.Error("scratchpad definition not removed")
	}
	if _, ok := m.Workspaces["scratchpad:notes"]; ok {
		t.Error("empty scratchpad workspace not cleaned up")
	}

	// Closing the scratchpad window clears the reference.
	run(t, m, "scratchpad", "add", "term", "size", "700x400")
	m.WindowAdded(11)
	run(t, m, "restore-window", "11", "scratchpad", "term")
	m.WindowClosed(11)
	if sc := m.Scratchpads["term"]; sc == nil || sc.Window != 0 || sc.Shown {
		t.Errorf("scratchpad after window close = %+v", sc)
	}
	if err := checkInvariants(m); err != nil {
		t.Fatalf("invariants: %v", err)
	}
}

func TestScratchpadBindingAndErrors(t *testing.T) {
	m := twoOutputs()
	run(t, m, "bind", "Super+n", "scratchpad", "toggle", "notes")
	found := false
	for _, b := range m.Snapshot().Bindings {
		if b.Chord == "Super+n" {
			found = true
			if strings.Join(b.Command, " ") != "scratchpad toggle notes" {
				t.Errorf("binding command = %v", b.Command)
			}
		}
	}
	if !found {
		t.Error("Super+n binding not recorded")
	}
	for _, args := range [][]string{
		{"scratchpad"},
		{"scratchpad", "bogus"},
		{"scratchpad", "show"},
		{"scratchpad", "add"},
		{"scratchpad", "add", "bad name"},
		{"scratchpad", "add", "a:b"},
		{"scratchpad", "add", "x", "size", "10x10"},
		{"scratchpad", "add", "x", "size", "big"},
		{"scratchpad", "add", "x", "bogus"},
		{"scratchpad", "remove", "nope"},
		{"scratchpad", "hide", "bad name"},
		{"rule", "add", "-app-id", "x", "scratchpad"},
		{"rule", "add", "-app-id", "x", "scratchpad", "bad name"},
		{"restore-window", "10", "scratchpad"},
	} {
		if _, err := m.Dispatch(args); err == nil {
			t.Errorf("Dispatch(%v) succeeded, want error", args)
		}
	}
}
