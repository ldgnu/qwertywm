package helper

import (
	"strings"
	"testing"
)

func planTestSession() Session {
	return Session{
		Version:       SessionVersion,
		FocusedOutput: "HDMI-A-1",
		Outputs: []SessionOutput{
			{Name: "HDMI-A-1", Workspace: "2", Width: 1920, Height: 1080},
			{Name: "DP-3", Workspace: "11", Width: 1920, Height: 1080},
		},
		Workspaces: []SessionWorkspace{
			{Name: "2", Output: "HDMI-A-1", Visible: true, Layout: "fibonacci",
				Params: LayoutParams{MainRatio: 0.6, MainCount: 1, MainLocation: "left"}},
			{Name: "11", Output: "DP-3", Visible: true, Layout: "columns"},
			{Name: "4", Output: "HDMI-A-1", Layout: "stacking"},
		},
		Launches: []Launch{
			{ID: 0, Argv: []string{"zen"}, Cwd: "/home/u", AppID: "zen", WindowCount: 2},
			{ID: 1, Argv: []string{"kitty"}, Cwd: "/home/u", AppID: "kitty", WindowCount: 1},
		},
		Windows: []SessionWindow{
			{Order: 0, AppID: "zen", Title: "Inbox", Workspace: "2", Output: "HDMI-A-1", Focused: true, LaunchID: 0},
			{Order: 1, AppID: "zen", Title: "Docs", Workspace: "2", Output: "HDMI-A-1", LaunchID: 0},
			{Order: 2, AppID: "kitty", Title: "term", Workspace: "11", Output: "DP-3",
				Floating: true, Rect: &Rect{X: 50, Y: 60, W: 500, H: 400}, Fullscreen: true, LaunchID: 1},
		},
	}
}

func planTestCurrent() State {
	return State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		Settings:      Settings{SessionRestore: true},
		Outputs: []Output{
			{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "1", Focused: true},
			{Name: "DP-3", X: 1920, Width: 1920, Height: 1080, Workspace: "11"},
		},
		Workspaces: []Workspace{
			{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"},
			{Name: "11", Output: "DP-3", Visible: true, Layout: "splith"},
		},
	}
}

func containsCmd(cmds [][]string, want string) bool {
	for _, c := range cmds {
		if strings.Join(c, " ") == want {
			return true
		}
	}
	return false
}

func TestPlanRestoreWorkspacesOutputsFocusAndLaunches(t *testing.T) {
	session := planTestSession()
	current := planTestCurrent()
	plan := PlanRestore(session, current, RestoreEnv{Deny: DefaultDeny})

	// Visibility for both existing outputs, layout/params for all saved
	// workspaces including hidden workspace 4.
	if !containsCmd(plan.WorkspaceCmds, "restore-workspace HDMI-A-1 2 fibonacci main-ratio=0.6 main-count=1 main-location=left") {
		t.Errorf("missing HDMI workspace command: %v", plan.WorkspaceCmds)
	}
	if !containsCmd(plan.WorkspaceCmds, "restore-workspace DP-3 11 columns") {
		t.Errorf("missing DP workspace command: %v", plan.WorkspaceCmds)
	}
	if !containsCmd(plan.WorkspaceCmds, "restore-workspace - 4 stacking") {
		t.Errorf("missing hidden workspace command: %v", plan.WorkspaceCmds)
	}
	if !containsCmd(plan.WorkspaceCmds, "focus-output HDMI-A-1") {
		t.Errorf("missing focus-output command: %v", plan.WorkspaceCmds)
	}
	// Launch grouping/order: zen once with 2 expectations, then kitty once.
	if len(plan.Launches) != 2 {
		t.Fatalf("launches = %+v, want 2", plan.Launches)
	}
	if plan.Launches[0].Launch.ID != 0 || len(plan.Launches[0].Expects) != 2 {
		t.Errorf("launch[0] = %+v", plan.Launches[0])
	}
	if plan.Launches[1].Launch.ID != 1 || len(plan.Launches[1].Expects) != 1 {
		t.Errorf("launch[1] = %+v", plan.Launches[1])
	}
	if len(plan.Expectations) != 3 {
		t.Errorf("expectations = %d, want 3", len(plan.Expectations))
	}
	if !plan.Expectations[2].Floating || plan.Expectations[2].Rect == nil || !plan.Expectations[2].Fullscreen {
		t.Errorf("kitty expectation lost attributes: %+v", plan.Expectations[2])
	}
}

func TestPlanRestoreScratchpadWindow(t *testing.T) {
	session := planTestSession()
	session.Windows = append(session.Windows, SessionWindow{
		Order: 3, AppID: "mpv", Title: "music", Workspace: "scratchpad:music",
		Output: "HDMI-A-1", Floating: true, Scratchpad: "music", LaunchID: -1,
	})
	current := planTestCurrent()
	current.Windows = []Window{
		{ID: 10, AppID: "zen", Title: "Inbox", Workspace: "2"},
		{ID: 11, AppID: "zen", Title: "Docs", Workspace: "2"},
		{ID: 20, AppID: "mpv", Title: "music", Workspace: "scratchpad:music",
			Floating: true, Scratchpad: "music"},
	}
	plan := PlanRestore(session, current, RestoreEnv{Deny: DefaultDeny})
	if !containsCmd(plan.ExistingCmds, "restore-window 20 scratchpad music fullscreen off") {
		t.Errorf("missing scratchpad restore command: %v", plan.ExistingCmds)
	}
	for _, c := range plan.ExistingCmds {
		if len(c) > 2 && c[2] == "workspace" && strings.HasPrefix(c[3], "scratchpad:") {
			t.Errorf("scratchpad window restored with hidden workspace arg: %v", c)
		}
	}
}

func TestRestoreWindowArgsScratchpad(t *testing.T) {
	args := restoreWindowArgs(7, SessionWindow{
		AppID: "mpv", Workspace: "scratchpad:music", Floating: true,
		Scratchpad: "music", Fullscreen: true,
	})
	if got := strings.Join(args, " "); got != "restore-window 7 scratchpad music fullscreen off" {
		t.Errorf("args = %q", got)
	}
	// SanitizeSession keeps valid scratchpad names and drops invalid ones.
	s, issues := SanitizeSession(Session{
		Version: SessionVersion,
		Windows: []SessionWindow{
			{AppID: "mpv", Scratchpad: "music", LaunchID: -1},
			{AppID: "mpv", Scratchpad: "bad name", LaunchID: -1},
		},
	})
	if len(issues) != 0 {
		t.Errorf("issues = %v", issues)
	}
	if s.Windows[0].Scratchpad != "music" || s.Windows[1].Scratchpad != "" {
		t.Errorf("sanitized scratchpads = %q / %q", s.Windows[0].Scratchpad, s.Windows[1].Scratchpad)
	}
}

func TestPlanRestoreExistingWindowNoDuplicate(t *testing.T) {
	session := planTestSession()
	current := planTestCurrent()
	// Current state already has the two zen windows (e.g. manual restore).
	current.Windows = []Window{
		{ID: 10, AppID: "zen", Title: "Inbox", Workspace: "2", PID: 500},
		{ID: 11, AppID: "zen", Title: "Docs", Workspace: "2", PID: 500},
	}
	plan := PlanRestore(session, current, RestoreEnv{Deny: DefaultDeny})
	if len(plan.ExistingCmds) != 2 {
		t.Fatalf("existing cmds = %v", plan.ExistingCmds)
	}
	if !containsCmd(plan.ExistingCmds, "restore-window 10 workspace 2 tiled fullscreen off") {
		t.Errorf("missing restore-window for window 10: %v", plan.ExistingCmds)
	}
	if len(plan.ExistingFocus) != 1 || plan.ExistingFocus[0] != 10 {
		t.Errorf("existing focus = %v, want [10]", plan.ExistingFocus)
	}
	// Zen launch is fully satisfied -> not launched. Kitty launch remains.
	if len(plan.Launches) != 1 || plan.Launches[0].Launch.AppID != "kitty" {
		t.Errorf("launches = %+v, want only kitty", plan.Launches)
	}
	if len(plan.Expectations) != 1 || plan.Expectations[0].AppID != "kitty" {
		t.Errorf("expectations = %+v", plan.Expectations)
	}
	// Never reuse one live window for two saved entries.
	current.Windows = append(current.Windows, Window{ID: 12, AppID: "zen", Title: "Inbox", Workspace: "2"})
	plan = PlanRestore(session, current, RestoreEnv{Deny: DefaultDeny})
	if len(plan.ExistingCmds) != 2 {
		t.Errorf("duplicate current window reused: existing=%v", plan.ExistingCmds)
	}
}

func TestPlanRestoreMissingOutputReassignedHidden(t *testing.T) {
	session := planTestSession()
	session.Outputs = []SessionOutput{{Name: "DP-9", Workspace: "11", Width: 1920, Height: 1080}}
	session.FocusedOutput = "DP-9"
	session.Workspaces = []SessionWorkspace{{Name: "11", Output: "DP-9", Visible: true, Layout: "columns"}}
	current := planTestCurrent()
	plan := PlanRestore(session, current, RestoreEnv{Deny: DefaultDeny})
	for _, c := range plan.WorkspaceCmds {
		if len(c) >= 3 && c[0] == "restore-workspace" && c[1] == "DP-9" {
			t.Errorf("planned workspace on missing output: %v", c)
		}
		if c[0] == "focus-output" && c[1] == "DP-9" {
			t.Errorf("planned focus-output of missing output: %v", c)
		}
	}
	if !containsCmd(plan.WorkspaceCmds, "restore-workspace - 11 columns") {
		t.Errorf("missing hidden fallback for workspace 11: %v", plan.WorkspaceCmds)
	}
	foundLog := false
	for _, l := range plan.Log {
		if strings.Contains(l, "DP-9") {
			foundLog = true
		}
	}
	if !foundLog {
		t.Errorf("missing log about disconnected output: %v", plan.Log)
	}
	// Windows of workspace 11 are still attached to their original
	// workspace (accessible, hidden) and launch planned.
	if len(plan.Expectations) != 3 {
		t.Errorf("expectations = %d, want 3", len(plan.Expectations))
	}
}

func TestPlanRestoreDenyAndUnlaunchable(t *testing.T) {
	session := planTestSession()
	session.Launches = append(session.Launches,
		Launch{ID: 2, Argv: []string{"swaylock"}, AppID: "swaylock", WindowCount: 1})
	session.Windows = append(session.Windows,
		SessionWindow{Order: 3, AppID: "swaylock", Workspace: "2", LaunchID: 2},
		SessionWindow{Order: 4, AppID: "orphan", Title: "no launch", Workspace: "2", LaunchID: -1},
	)
	plan := PlanRestore(session, planTestCurrent(), RestoreEnv{Deny: DefaultDeny})
	if len(plan.Expectations) != 3 {
		t.Errorf("expectations = %d, want 3 (deny/orphan skipped): %+v", len(plan.Expectations), plan.Expectations)
	}
	for _, e := range plan.Expectations {
		if e.AppID == "swaylock" || e.AppID == "orphan" {
			t.Errorf("unexpected expectation %+v", e)
		}
	}
}

func TestPlanRestoreEmptyAndInvalidVersion(t *testing.T) {
	plan := PlanRestore(Session{Version: 1}, planTestCurrent(), RestoreEnv{})
	// No saved outputs/windows: only maybe nothing (focus empty).
	if len(plan.Launches) != 0 || len(plan.Expectations) != 0 {
		t.Errorf("empty session plan = %+v", plan)
	}
	bad := PlanRestore(Session{Version: 99}, planTestCurrent(), RestoreEnv{})
	if len(bad.WorkspaceCmds) != 0 || len(bad.Launches) != 0 || len(bad.Log) == 0 {
		t.Errorf("invalid version plan = %+v", bad)
	}
}

func TestFormatPlanAndMatchWindow(t *testing.T) {
	plan := PlanRestore(planTestSession(), planTestCurrent(), RestoreEnv{Deny: DefaultDeny})
	out := FormatPlan(plan)
	for _, want := range []string{"restore-workspace", "launch 0", "expect 0", "kitty"} {
		if !strings.Contains(out, want) {
			t.Errorf("FormatPlan missing %q:\n%s", want, out)
		}
	}
	entry := SessionWindow{AppID: "kitty", Title: "~/x"}
	if !MatchWindow(entry, Window{AppID: "kitty", Title: "~/x — kitty"}) {
		t.Error("prefix title did not match")
	}
	if MatchWindow(entry, Window{AppID: "foot", Title: "~/x"}) {
		t.Error("different app_id matched")
	}
	if !MatchWindow(SessionWindow{AppID: "kitty"}, Window{AppID: "kitty", Title: "anything"}) {
		t.Error("empty saved title should match by app_id")
	}
}

func TestPlanRestoreFloatingNilRectAndFullscreenOff(t *testing.T) {
	session := Session{
		Version:    1,
		Outputs:    []SessionOutput{{Name: "HDMI-A-1", Workspace: "1"}},
		Workspaces: []SessionWorkspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []SessionWindow{
			{Order: 0, AppID: "kitty", Title: "float-no-rect", Workspace: "1",
				Floating: true, Rect: nil, LaunchID: -1},
			{Order: 1, AppID: "mpv", Title: "full", Workspace: "1",
				Floating: false, Fullscreen: true, LaunchID: -1},
		},
	}
	current := State{
		Outputs:    []Output{{Name: "HDMI-A-1", Workspace: "1", Focused: true}},
		Workspaces: []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []Window{
			{ID: 10, AppID: "kitty", Title: "float-no-rect", Workspace: "1"},
			{ID: 11, AppID: "mpv", Title: "full", Workspace: "1", Fullscreen: true},
		},
	}
	plan := PlanRestore(session, current, RestoreEnv{Deny: DefaultDeny})
	if len(plan.ExistingCmds) != 2 {
		t.Fatalf("existing cmds = %v", plan.ExistingCmds)
	}
	// Floating without a rect emits "floating" without coordinates.
	if !containsCmd(plan.ExistingCmds, "restore-window 10 workspace 1 floating fullscreen off") {
		t.Errorf("floating nil rect cmd = %v", plan.ExistingCmds)
	}
	// Fullscreen true emits on; fullscreen false emits off explicitly.
	if !containsCmd(plan.ExistingCmds, "restore-window 11 workspace 1 tiled fullscreen on") {
		t.Errorf("fullscreen on cmd = %v", plan.ExistingCmds)
	}
}
