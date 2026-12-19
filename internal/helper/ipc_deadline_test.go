package helper

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// stalledUnixSocket starts a unix listener that accepts connections and
// never replies, simulating a wedged qwertywm IPC server.
func stalledUnixSocket(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "w.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	return path
}

func TestIPCClientCommandTimeoutOnBlockedServer(t *testing.T) {
	path := stalledUnixSocket(t)
	c := NewIPCClient(path)
	start := time.Now()
	_, err := c.CommandTimeout(80*time.Millisecond, "get", "state")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("CommandTimeout succeeded against stalled server")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("CommandTimeout took %v, want bounded near 80ms", elapsed)
	}
	// A second command must not hang either (stale connection dropped).
	start = time.Now()
	if _, err := c.CommandTimeout(60*time.Millisecond, "get", "state"); err == nil {
		t.Fatal("second CommandTimeout succeeded against stalled server")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("second CommandTimeout took %v", elapsed)
	}
}

func TestRunSessionRestoreBlockedIPCBounded(t *testing.T) {
	dir := t.TempDir()
	sock := stalledUnixSocket(t)
	t.Setenv("WEIRSOCK", sock)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("QWERTYWM_NO_RESTORE", "")
	t.Setenv("QWERTYWM_RESTORE_LOCK", filepath.Join(dir, "restore.lock"))
	opts := runTestOptions(dir)
	opts.Timeout = 120 * time.Millisecond
	sess := Session{Version: 1,
		Launches: []Launch{{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"}},
		Windows:  []SessionWindow{{AppID: "kitty", Workspace: "1", LaunchID: 0}},
	}
	if err := WriteSession(opts.SessionPath, sess); err != nil {
		t.Fatal(err)
	}
	deps := defaultRestoreDeps()
	start := time.Now()
	rc := runSessionRestore(opts, deps)
	elapsed := time.Since(start)
	if rc != 0 {
		t.Fatalf("runSessionRestore rc = %d, want 0", rc)
	}
	if elapsed > opts.Timeout+250*time.Millisecond {
		t.Errorf("blocked IPC restore took %v, want <= timeout+~200ms", elapsed)
	}
	logData, err := os.ReadFile(opts.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "get state failed") {
		t.Errorf("log does not record IPC failure:\n%s", logData)
	}
}

func TestRunSessionRestoreGlobalDeadlineCountsSettingsCheck(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	t.Setenv("QWERTYWM_NO_RESTORE", "")
	t.Setenv("QWERTYWM_RESTORE_LOCK", filepath.Join(dir, "restore.lock"))
	opts := runTestOptions(dir)
	opts.Timeout = 100 * time.Millisecond
	sess := Session{Version: 1,
		Launches: []Launch{{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"}},
		Windows:  []SessionWindow{{AppID: "kitty", Workspace: "1", LaunchID: 0}},
	}
	if err := WriteSession(opts.SessionPath, sess); err != nil {
		t.Fatal(err)
	}
	initial := State{
		Settings:   Settings{SessionRestore: true},
		Outputs:    []Output{{Name: "HDMI-A-1", Workspace: "1"}},
		Workspaces: []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
	}
	// State call consumes the entire global budget blocking on IPC; Execute
	// must not get another full timeout on top.
	clockStart := time.Now()
	deps := RestoreDeps{
		Now: time.Now,
		StateTimeout: func(timeout time.Duration) (State, error) {
			// Simulate a slow IPC call bounded by the passed timeout.
			time.Sleep(timeout)
			return State{}, errRestoreDeadline
		},
		State:   func() (State, error) { return initial, nil },
		Spawn:   func([]string, string) (int, error) { t.Error("spawn called after deadline"); return 1, nil },
		Command: func(...string) error { return nil },
	}
	start := time.Now()
	rc := runSessionRestore(opts, deps)
	elapsed := time.Since(start)
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if elapsed > opts.Timeout+250*time.Millisecond {
		t.Errorf("restore exceeded global budget: elapsed=%v timeout=%v start=%v", elapsed, opts.Timeout, clockStart)
	}
}
