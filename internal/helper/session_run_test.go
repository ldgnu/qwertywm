package helper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runTestOptions(dir string) RestoreOptions {
	return RestoreOptions{
		Timeout:       200 * time.Millisecond,
		SessionPath:   filepath.Join(dir, "session.json"),
		LogPath:       filepath.Join(dir, "logs", "restore.log"),
		LockPath:      filepath.Join(dir, "restore.lock"),
		LaunchMapPath: filepath.Join(dir, "apps.json"),
	}
}

func runTestState(initial State) []byte {
	b, _ := json.Marshal(initial)
	return b
}

func TestParseRestoreArgs(t *testing.T) {
	opts, err := parseRestoreArgs(nil)
	if err != nil || opts.Timeout != 3*time.Second || opts.DryRun || opts.Force {
		t.Errorf("default opts = %+v, %v", opts, err)
	}
	opts, err = parseRestoreArgs([]string{"--timeout", "3", "--dry-run", "--force"})
	if err != nil || opts.Timeout != 3*time.Second || !opts.DryRun || !opts.Force {
		t.Errorf("opts = %+v, %v", opts, err)
	}
	opts, err = parseRestoreArgs([]string{"--timeout=1500ms"})
	if err != nil || opts.Timeout != 1500*time.Millisecond {
		t.Errorf("opts = %+v, %v", opts, err)
	}
	opts, err = parseRestoreArgs([]string{"--timeout", "20s"})
	if err != nil || opts.Timeout != 8*time.Second {
		t.Errorf("clamp opts = %+v, %v", opts, err)
	}
	opts, err = parseRestoreArgs([]string{"--timeout", "2.5"})
	if err != nil || opts.Timeout != 2500*time.Millisecond {
		t.Errorf("bare seconds opts = %+v, %v", opts, err)
	}
	for _, bad := range [][]string{
		{"--timeout"},
		{"--timeout", "abc"},
		{"--timeout", "0"},
		{"--timeout", "-1s"},
		{"--bogus"},
		{"extra"},
		{"--help"},
	} {
		if _, err := parseRestoreArgs(bad); err == nil {
			t.Errorf("parseRestoreArgs(%v) succeeded, want error", bad)
		}
	}
}

func TestRunSessionRestoreGuards(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("QWERTYWM_NO_RESTORE", "")
	opts := runTestOptions(dir)

	// Build a valid session file for the setting/guard tests.
	sess := Session{Version: 1, Windows: []SessionWindow{{AppID: "kitty", Workspace: "1", LaunchID: 0}},
		Launches: []Launch{{ID: 0, Argv: []string{"kitty"}, AppID: "kitty", WindowCount: 1}}}
	if err := WriteSession(opts.SessionPath, sess); err != nil {
		t.Fatal(err)
	}
	state := State{
		Settings:   Settings{SessionRestore: true},
		Outputs:    []Output{{Name: "HDMI-A-1", Workspace: "1"}},
		Workspaces: []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
	}

	newDeps := func(stateCalls *int, effects *int) RestoreDeps {
		return RestoreDeps{
			State: func() (State, error) {
				*stateCalls++
				return state, nil
			},
			Spawn:   func([]string, string) (int, error) { *effects++; return 1, nil },
			Command: func(...string) error { *effects++; return nil },
			Now:     time.Now,
			Sleep:   func(time.Duration) {},
		}
	}

	// 1. NO_RESTORE env exits 0 without even querying state.
	t.Setenv("QWERTYWM_NO_RESTORE", "1")
	calls, effects := 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || calls != 0 || effects != 0 {
		t.Errorf("NO_RESTORE env: rc=%d calls=%d effects=%d", rc, calls, effects)
	}
	t.Setenv("QWERTYWM_NO_RESTORE", "")

	// 2. NO_RESTORE file exits 0.
	noRestore := filepath.Join(dir, "cfg", "qwertywm", "NO_RESTORE")
	os.MkdirAll(filepath.Dir(noRestore), 0o700)
	os.WriteFile(noRestore, nil, 0o600)
	calls, effects = 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || calls != 0 || effects != 0 {
		t.Errorf("NO_RESTORE file: rc=%d calls=%d effects=%d", rc, calls, effects)
	}
	os.Remove(noRestore)

	// 3. Setting off exits 0 after checking settings, no commands/spawns.
	state.Settings.SessionRestore = false
	calls, effects = 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || calls != 1 || effects != 0 {
		t.Errorf("setting off: rc=%d calls=%d effects=%d", rc, calls, effects)
	}
	state.Settings.SessionRestore = true

	// 4. Corrupt session file exits 0.
	os.WriteFile(opts.SessionPath, []byte("{bad"), 0o600)
	calls, effects = 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || effects != 0 {
		t.Errorf("corrupt session: rc=%d effects=%d", rc, effects)
	}

	// 5. Missing session file exits 0.
	os.Remove(opts.SessionPath)
	calls, effects = 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || effects != 0 {
		t.Errorf("missing session: rc=%d effects=%d", rc, effects)
	}

	// 6. State error (IPC unavailable) exits 0.
	WriteSession(opts.SessionPath, sess)
	deps := newDeps(&calls, &effects)
	deps.State = func() (State, error) { return State{}, os.ErrNotExist }
	if rc := runSessionRestore(opts, deps); rc != 0 {
		t.Errorf("state error rc = %d, want 0", rc)
	}

	// 7. Lock held by another restore exits 0 without spawning.
	unlock, ok := acquireRestoreLock(opts.LockPath)
	if !ok {
		t.Fatal("setup lock failed")
	}
	calls, effects = 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || calls != 0 || effects != 0 {
		t.Errorf("busy lock: rc=%d calls=%d effects=%d", rc, calls, effects)
	}
	unlock()

	// 8. Dry-run returns 0 with no effects.
	opts.DryRun = true
	calls, effects = 0, 0
	if rc := runSessionRestore(opts, newDeps(&calls, &effects)); rc != 0 || effects != 0 {
		t.Errorf("dry-run: rc=%d effects=%d", rc, effects)
	}
	opts.DryRun = false
}

func TestRunSessionRestoreEndToEndFake(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("QWERTYWM_NO_RESTORE", "")
	opts := runTestOptions(dir)
	opts.Timeout = 300 * time.Millisecond

	sess := Session{
		Version: SessionVersion,
		Outputs: []SessionOutput{{Name: "HDMI-A-1", Workspace: "2", Width: 1920, Height: 1080}},
		Workspaces: []SessionWorkspace{{Name: "2", Output: "HDMI-A-1", Visible: true, Layout: "fibonacci",
			Params: LayoutParams{MainRatio: 0.6, MainCount: 1, MainLocation: "left"}}},
		Launches: []Launch{{ID: 0, Argv: []string{"kitty", "-1"}, Cwd: "/home/u", AppID: "kitty", WindowCount: 1}},
		Windows: []SessionWindow{{Order: 0, AppID: "kitty", Title: "term", Workspace: "2",
			Output: "HDMI-A-1", Floating: true, Rect: &Rect{X: 20, Y: 30, W: 400, H: 300},
			Focused: true, LaunchID: 0, PID: 55}},
	}
	if err := WriteSession(opts.SessionPath, sess); err != nil {
		t.Fatal(err)
	}
	initial := State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		Settings:      Settings{SessionRestore: true},
		Outputs:       []Output{{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "1", Focused: true}},
		Workspaces:    []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
	}
	var commands [][]string
	var spawns [][]string
	stateCalls := 0
	clock := newFakeClock()
	deps := RestoreDeps{
		State: func() (State, error) {
			stateCalls++
			if stateCalls <= 2 {
				return initial, nil
			}
			return State{
				FocusedOutput: "HDMI-A-1",
				Outputs:       initial.Outputs,
				Workspaces:    initial.Workspaces,
				Windows:       []Window{{ID: 7, AppID: "kitty", Title: "term", Workspace: "2", PID: 55}},
			}, nil
		},
		Spawn: func(argv []string, cwd string) (int, error) {
			spawns = append(spawns, append([]string(nil), argv...))
			return 55, nil
		},
		Command: func(args ...string) error {
			commands = append(commands, append([]string(nil), args...))
			return nil
		},
		Proc:  newFakeProc(),
		Now:   clock.Now,
		Sleep: clock.Sleep,
	}
	if rc := runSessionRestore(opts, deps); rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if len(spawns) != 1 || strings.Join(spawns[0], " ") != "kitty -1" {
		t.Errorf("spawns = %v, want kitty -1", spawns)
	}
	cmds := cmdStrings(commands)
	want := []string{
		"restore-workspace HDMI-A-1 2 fibonacci main-ratio=0.6 main-count=1 main-location=left",
		"restore-window 7 workspace 2 floating 20 30 400 300",
		"restore-window 7 focus",
	}
	for _, w := range want {
		if !hasCmdPrefix(cmds, w) {
			t.Errorf("missing command %q in %v", w, cmds)
		}
	}
	// Log was written and truncated fresh.
	logData, err := os.ReadFile(opts.LogPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	for _, wantLine := range []string{"session restore start", "launched 0", "matched window 7", "session restore done"} {
		if !strings.Contains(string(logData), wantLine) {
			t.Errorf("log missing %q:\n%s", wantLine, logData)
		}
	}
}

func TestRunSessionRestoreDryRunNoEffects(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("QWERTYWM_NO_RESTORE", "")
	opts := runTestOptions(dir)
	opts.DryRun = true
	sess := Session{Version: SessionVersion,
		Workspaces: []SessionWorkspace{{Name: "2", Visible: true, Output: "HDMI-A-1", Layout: "splith"}},
		Outputs:    []SessionOutput{{Name: "HDMI-A-1", Workspace: "2"}},
		Launches:   []Launch{{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"}},
		Windows:    []SessionWindow{{AppID: "kitty", Title: "t", Workspace: "2", LaunchID: 0}},
	}
	if err := WriteSession(opts.SessionPath, sess); err != nil {
		t.Fatal(err)
	}
	initial := State{
		Settings:   Settings{SessionRestore: true},
		Outputs:    []Output{{Name: "HDMI-A-1", Workspace: "1"}},
		Workspaces: []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
	}
	effects := 0
	deps := RestoreDeps{
		State:   func() (State, error) { return initial, nil },
		Spawn:   func([]string, string) (int, error) { effects++; return 1, nil },
		Command: func(...string) error { effects++; return nil },
		Now:     time.Now,
		Sleep:   func(time.Duration) {},
	}
	if rc := runSessionRestore(opts, deps); rc != 0 {
		t.Errorf("dry-run rc = %d", rc)
	}
	if effects != 0 {
		t.Errorf("dry-run had %d effects", effects)
	}
	logData, _ := os.ReadFile(opts.LogPath)
	if !strings.Contains(string(logData), "dry-run") {
		t.Errorf("dry-run not logged:\n%s", logData)
	}
}
