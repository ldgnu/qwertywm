package helper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restartTestOldState() State {
	return State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		FocusedWindow: 1,
		Outputs: []Output{
			{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "2", Focused: true},
			{Name: "DP-3", X: 1920, Width: 1920, Height: 1080, Workspace: "11"},
		},
		Workspaces: []Workspace{
			{Name: "1", Layout: "splith"},
			{Name: "2", Output: "HDMI-A-1", Visible: true, Layout: "fibonacci",
				Params: LayoutParams{MainRatio: 0.6, MainCount: 1, MainLocation: "left"}},
			{Name: "4", Output: "HDMI-A-1", Layout: "stacking"},
			{Name: "11", Output: "DP-3", Visible: true, Layout: "columns"},
		},
		Windows: []Window{
			{ID: 1, AppID: "kitty", Title: "term", Workspace: "2", Focused: true, PID: 100, Identifier: "id-a"},
			{ID: 2, AppID: "kitty", Title: "term2", Workspace: "4", Floating: true, Fullscreen: true,
				X: 0, Y: 0, Width: 1920, Height: 1080,
				FloatRect: &WindowRect{X: 50, Y: 60, Width: 500, Height: 400},
				PID:       100, Identifier: "id-b"},
			{ID: 3, AppID: "zen", Title: "Inbox", Workspace: "11", Floating: true,
				X: 10, Y: 20, Width: 300, Height: 200, PID: 200},
			{ID: 4, AppID: "mpv", Title: "video", Workspace: "2", PID: 300, Identifier: "id-d"},
		},
	}
}

func restartTestNewState() State {
	return State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		Outputs: []Output{
			{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "1", Focused: true},
			{Name: "DP-3", X: 1920, Width: 1920, Height: 1080, Workspace: "11"},
		},
		Workspaces: []Workspace{
			{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"},
			{Name: "11", Output: "DP-3", Visible: true, Layout: "splith"},
		},
		Windows: []Window{
			{ID: 10, AppID: "kitty", Title: "term", Workspace: "1", Focused: true, PID: 100, Identifier: "id-a"},
			{ID: 11, AppID: "zen", Title: "Inbox", Workspace: "1", PID: 200},
			{ID: 12, AppID: "kitty", Title: "term2", Workspace: "1", PID: 100, Identifier: "id-b"},
			{ID: 13, AppID: "mpv", Title: "video", Workspace: "1", PID: 300, Identifier: "id-d"},
		},
	}
}

func TestPlanRestartMapsByIdentifierFallbackAndRestoresState(t *testing.T) {
	old := restartTestOldState()
	cur := restartTestNewState()
	plan := PlanRestart(old, cur)

	// Workspaces: visible on existing outputs, hidden layouts preserved.
	for _, want := range []string{
		"restore-workspace HDMI-A-1 2 fibonacci main-ratio=0.6 main-count=1 main-location=left",
		"restore-workspace DP-3 11 columns",
		"restore-workspace - 1 splith",
		"restore-workspace - 4 stacking",
		"focus-output HDMI-A-1",
	} {
		if !containsCmd(plan.WorkspaceCmds, want) {
			t.Errorf("missing workspace cmd %q in %v", want, plan.WorkspaceCmds)
		}
	}
	if len(plan.Unmatched) != 0 {
		t.Fatalf("unmatched = %+v", plan.Unmatched)
	}
	if len(plan.Matches) != 4 {
		t.Fatalf("matches = %+v", plan.Matches)
	}

	// Identifier matches (1->10, 2->12, 4->13) plus fallback (3->11).
	byOld := make(map[uint64]RestartMatch)
	for _, m := range plan.Matches {
		byOld[m.OldID] = m
	}
	if byOld[1].NewID != 10 || byOld[1].By != "identifier" {
		t.Errorf("old 1 match = %+v", byOld[1])
	}
	if byOld[2].NewID != 12 || byOld[2].By != "identifier" {
		t.Errorf("old 2 match = %+v", byOld[2])
	}
	if byOld[3].NewID != 11 || !strings.Contains(byOld[3].By, "app_id") {
		t.Errorf("old 3 fallback match = %+v", byOld[3])
	}
	if byOld[4].NewID != 13 || byOld[4].By != "identifier" {
		t.Errorf("old 4 match = %+v", byOld[4])
	}

	// Window commands in old id order; fullscreen floating uses FloatRect.
	wantCmds := []string{
		"restore-window 10 workspace 2 tiled fullscreen off",
		"restore-window 12 workspace 4 floating 50 60 500 400 fullscreen on",
		"restore-window 11 workspace 11 floating 10 20 300 200 fullscreen off",
		"restore-window 13 workspace 2 tiled fullscreen off",
	}
	if len(plan.WindowCmds) != len(wantCmds) {
		t.Fatalf("window cmds = %v", plan.WindowCmds)
	}
	for i, wc := range plan.WindowCmds {
		if got := strings.Join(wc.Args, " "); got != wantCmds[i] {
			t.Errorf("window cmd[%d] = %q, want %q", i, got, wantCmds[i])
		}
	}
	if got := strings.Join(plan.FocusArgs, " "); got != "restore-window 10 focus" {
		t.Errorf("focus args = %q", got)
	}
	if !strings.Contains(FormatRestartPlan(plan), "restart plan:") {
		t.Error("FormatRestartPlan missing header")
	}
}

func TestPlanRestartFallbackDeterministicAndPidPreference(t *testing.T) {
	old := State{
		FocusedOutput: "HDMI-A-1",
		Outputs:       []Output{{Name: "HDMI-A-1", Workspace: "1"}},
		Workspaces:    []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []Window{
			{ID: 1, AppID: "kitty", Title: "same", Workspace: "1", PID: 10},
			{ID: 2, AppID: "kitty", Title: "same", Workspace: "1", PID: 20},
			{ID: 3, AppID: "firefox", Title: "web", Workspace: "1", PID: 30},
		},
	}
	cur := State{
		Outputs:    []Output{{Name: "HDMI-A-1", Workspace: "1"}},
		Workspaces: []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []Window{
			{ID: 30, AppID: "kitty", Title: "same", Workspace: "1", PID: 20},
			{ID: 31, AppID: "kitty", Title: "same", Workspace: "1", PID: 10},
		},
	}
	plan := PlanRestart(old, cur)
	byOld := map[uint64]uint64{}
	for _, m := range plan.Matches {
		byOld[m.OldID] = m.NewID
	}
	if byOld[1] != 31 || byOld[2] != 30 {
		t.Errorf("pid-preferring matches = %v, want 1->31 2->30", byOld)
	}
	if len(plan.Unmatched) != 1 || plan.Unmatched[0].ID != 3 {
		t.Errorf("unmatched = %+v, want old window 3", plan.Unmatched)
	}

	// Without PID, identical windows map FIFO in sorted id order.
	old.Windows[0].PID = 0
	old.Windows[1].PID = 0
	cur.Windows[0].PID = 0
	cur.Windows[1].PID = 0
	plan = PlanRestart(old, cur)
	byOld = map[uint64]uint64{}
	for _, m := range plan.Matches {
		byOld[m.OldID] = m.NewID
	}
	if byOld[1] != 30 || byOld[2] != 31 {
		t.Errorf("fifo matches = %v, want 1->30 2->31", byOld)
	}
}

func TestRestartReady(t *testing.T) {
	old := State{Windows: []Window{
		{ID: 1, AppID: "kitty", Identifier: "a"},
		{ID: 2, AppID: "kitty", Identifier: "b"},
	}}
	if RestartReady(State{}, State{}) != true {
		t.Error("empty old state should be ready immediately")
	}
	if RestartReady(old, State{Windows: []Window{{ID: 10, Identifier: "a"}}}) {
		t.Error("ready with a missing window")
	}
	cur := State{Windows: []Window{
		{ID: 10, Identifier: "a"},
		{ID: 11, Identifier: "b"},
	}}
	if !RestartReady(old, cur) {
		t.Error("expected ready when all identifiers are present")
	}
}

func TestRestartRectForWindow(t *testing.T) {
	full := Window{Floating: true, Fullscreen: true, X: 0, Y: 0, Width: 1920, Height: 1080,
		FloatRect: &WindowRect{X: 50, Y: 60, Width: 500, Height: 400}}
	if r := restartRectForWindow(full); r == nil || r.X != 50 || r.W != 500 {
		t.Errorf("fullscreen float rect = %+v", r)
	}
	if r := restartRectForWindow(Window{Floating: true, Fullscreen: true, Width: 1920, Height: 1080}); r != nil {
		t.Errorf("fullscreen without float rect should not reuse output rect: %+v", r)
	}
	if r := restartRectForWindow(Window{Floating: true, X: 1, Y: 2, Width: 30, Height: 40}); r == nil || r.X != 1 || r.W != 30 {
		t.Errorf("placement float rect = %+v", r)
	}
	if r := restartRectForWindow(Window{Floating: true, Width: 99999, Height: 1}); r != nil {
		t.Errorf("invalid rect accepted: %+v", r)
	}
}

func TestRestartSnapshotWriteLoadPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snap.json")
	snap := RestartSnapshot{
		Version: RestartSnapshotVersion,
		SavedAt: "2026-12-22T00:00:00Z",
		Socket:  "/run/user/1000/weir.wayland-1.sock",
		State:   restartTestOldState(),
	}
	if err := WriteRestartSnapshot(path, snap); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("snapshot mode = %o, want 600", fi.Mode().Perm())
	}
	got, err := LoadRestartSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.State.FocusedWindow != 1 || len(got.State.Windows) != 4 ||
		got.State.Windows[1].FloatRect == nil || got.State.Windows[1].FloatRect.Width != 500 {
		t.Errorf("loaded snapshot = %+v", got)
	}

	// Symlinks are rejected.
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRestartSnapshot(link); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlink load err = %v", err)
	}

	// Unsupported version is rejected.
	bad := filepath.Join(dir, "bad.json")
	if err := WriteRestartSnapshot(bad, RestartSnapshot{Version: 99}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRestartSnapshot(bad); err == nil || !strings.Contains(err.Error(), "version") {
		t.Errorf("bad version load err = %v", err)
	}
}
