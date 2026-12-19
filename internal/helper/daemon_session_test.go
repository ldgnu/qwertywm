package helper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sessionTestState(enabled bool, title string) State {
	return State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		Settings:      Settings{SessionRestore: enabled},
		Outputs:       []Output{{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "1", Focused: true}},
		Workspaces:    []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []Window{
			{ID: 1, AppID: "kitty", Title: title, Workspace: "1", Focused: true, PID: 100},
		},
	}
}

func sessionTestProc() *fakeProc {
	p := newFakeProc()
	p.set(100, fakeProcEntry{argv: []string{"kitty"}, cwd: "/home/u", exe: "/usr/bin/kitty", start: 555})
	return p
}

func stateJSON(t *testing.T, st State) []byte {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func waitForFile(t *testing.T, path string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestDaemonSessionDebouncedSave(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "state", "session.json")
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: 20 * time.Millisecond,
		SessionMaxWait:  80 * time.Millisecond,
		LaunchMapPath:   filepath.Join(dir, "missing-apps.json"),
	})
	d.applyState(stateJSON(t, sessionTestState(true, "hello")))
	if !waitForFile(t, sessionFile, time.Second) {
		t.Fatal("session file was not written after debounce")
	}
	s, err := LoadSession(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Windows) != 1 || s.Windows[0].Title != "hello" {
		t.Errorf("saved session windows = %+v", s.Windows)
	}
	if len(s.Launches) != 1 || s.Launches[0].Argv[0] != "kitty" {
		t.Errorf("saved launches = %+v", s.Launches)
	}
	fi, _ := os.Stat(sessionFile)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("session file mode = %o, want 600", fi.Mode().Perm())
	}
}

func TestDaemonSessionDebounceResets(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "session.json")
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: 80 * time.Millisecond,
		SessionMaxWait:  time.Second,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
	})
	d.applyState(stateJSON(t, sessionTestState(true, "first")))
	time.Sleep(20 * time.Millisecond)
	d.applyState(stateJSON(t, sessionTestState(true, "second")))
	if _, err := os.Stat(sessionFile); err == nil {
		// The updated state resets the debounce; it must not have been
		// written on the first timer.
		t.Logf("file existed earlier than strict debounce window")
	}
	time.Sleep(20 * time.Millisecond)
	if _, err := os.Stat(sessionFile); err == nil {
		t.Fatal("session file written before reset debounce elapsed")
	}
	if !waitForFile(t, sessionFile, time.Second) {
		t.Fatal("session file not written after debounce")
	}
	s, err := LoadSession(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Windows) != 1 || s.Windows[0].Title != "second" {
		t.Errorf("saved title = %+v, want second", s.Windows)
	}
}

func TestDaemonSessionMaxWait(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "session.json")
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: time.Hour,
		SessionMaxWait:  50 * time.Millisecond,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
	})
	start := time.Now()
	d.applyState(stateJSON(t, sessionTestState(true, "first")))
	if !waitForFile(t, sessionFile, time.Second) {
		t.Fatal("session file not written at max-wait")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("max-wait write took %v, want bounded near 50ms", elapsed)
	}
}

func TestDaemonSessionDisabledDoesNotSave(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "session.json")
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: 10 * time.Millisecond,
		SessionMaxWait:  30 * time.Millisecond,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
	})
	d.applyState(stateJSON(t, sessionTestState(false, "off")))
	time.Sleep(120 * time.Millisecond)
	if _, err := os.Stat(sessionFile); err == nil {
		t.Fatal("session file written while session-restore off")
	}
	d.Close()
	if _, err := os.Stat(sessionFile); err == nil {
		t.Fatal("session file flushed while session-restore off")
	}
}

func TestDaemonSessionFlushOnClose(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "session.json")
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: time.Hour,
		SessionMaxWait:  time.Hour,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
	})
	d.applyState(stateJSON(t, sessionTestState(true, "flush-me")))
	if _, err := os.Stat(sessionFile); err == nil {
		t.Fatal("session file written immediately (debounce should be pending)")
	}
	d.Close()
	s, err := LoadSession(sessionFile)
	if err != nil {
		t.Fatalf("LoadSession after Close: %v", err)
	}
	if len(s.Windows) != 1 || s.Windows[0].Title != "flush-me" {
		t.Errorf("flushed session = %+v", s.Windows)
	}
}

func TestDaemonSessionFingerprintSkipForceAndSocket(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "session.json")
	sock := filepath.Join(dir, "helper.sock")
	d, _ := startTestDaemon(t, DaemonConfig{
		HelperSock:      sock,
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: time.Hour,
		SessionMaxWait:  time.Hour,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
	})
	st := sessionTestState(true, "same")
	d.applyState(stateJSON(t, st))
	if wrote, err := d.persistSession(st, false); err != nil || !wrote {
		t.Fatalf("first persist = %v, %v; want wrote", wrote, err)
	}
	if wrote, err := d.persistSession(st, false); err != nil || wrote {
		t.Fatalf("second persist = %v, %v; want skipped by fingerprint", wrote, err)
	}
	if wrote, err := d.persistSession(st, true); err != nil || !wrote {
		t.Fatalf("force persist = %v, %v; want wrote", wrote, err)
	}
	// Force save via socket request handler.
	resp, ok := d.handleHelperRequest(HelperRequest{Op: "session", Action: "save"}).(helperSessionResp)
	if !ok || !resp.OK || !resp.Saved || resp.Path != sessionFile {
		t.Errorf("session save response = %+v", resp)
	}
	if sess, ok := d.handleHelperRequest(HelperRequest{Op: "session", Action: "status"}).(map[string]any); !ok || sess["enabled"] != true {
		t.Errorf("session status response = %#v", sess)
	}
	if errResp, ok := d.handleHelperRequest(HelperRequest{Op: "session", Action: "bogus"}).(helperErrorResp); !ok || errResp.OK {
		t.Errorf("bogus session action = %#v", errResp)
	}

	// Real socket path used by the CLI (SendSessionControl).
	t.Setenv("QWERTYWM_HELPER_SOCK", sock)
	ctrl, err := SendSessionControl("save")
	if err != nil {
		t.Fatalf("SendSessionControl(save): %v", err)
	}
	if !ctrl.OK || !ctrl.Saved || ctrl.Path != sessionFile {
		t.Errorf("control response = %+v", ctrl)
	}
	// Setting off -> socket save returns an error and does not write.
	d.applyState(stateJSON(t, sessionTestState(false, "off")))
	os.Remove(sessionFile)
	if _, err := SendSessionControl("save"); err == nil {
		t.Error("session save succeeded with session-restore off")
	}
	if _, err := os.Stat(sessionFile); err == nil {
		t.Error("session file written with session-restore off")
	}
}

func TestRemoveSessionFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "session.json")
	if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RemoveSessionFile(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("file still exists after RemoveSessionFile: %v", err)
	}
	if err := RemoveSessionFile(p); err != nil {
		t.Errorf("RemoveSessionFile missing file = %v, want nil", err)
	}
}

func TestDaemonSessionRespectsRestoreLock(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "restore.lock")
	t.Setenv("QWERTYWM_RESTORE_LOCK", lockPath)
	sessionFile := filepath.Join(dir, "session.json")
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: 15 * time.Millisecond,
		SessionMaxWait:  40 * time.Millisecond,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
		HotplugLogPath:  filepath.Join(dir, "hotplug.log"),
	})
	unlock, ok := acquireRestoreLock(lockPath)
	if !ok {
		t.Fatal("could not acquire restore lock")
	}
	released := false
	release := func() {
		if !released {
			released = true
			unlock()
		}
	}
	t.Cleanup(release)

	d.applyState(stateJSON(t, sessionTestState(true, "during-restore")))
	time.Sleep(120 * time.Millisecond)
	if _, err := os.Stat(sessionFile); err == nil {
		t.Fatal("daemon persisted session while restore lock was held")
	}
	if _, err := d.SaveSessionNow(); err == nil || !strings.Contains(err.Error(), "restore in progress") {
		t.Errorf("SaveSessionNow during restore = %v, want restore in progress", err)
	}
	// New state arrives while the restore is still active; after the lock is
	// released the deferred save must retry and persist the latest state.
	d.applyState(stateJSON(t, sessionTestState(true, "after-restore")))
	release()
	if !waitForFile(t, sessionFile, 2*time.Second) {
		t.Fatal("deferred session save did not run after restore lock released")
	}
	s, err := LoadSession(sessionFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Windows) != 1 || s.Windows[0].Title != "after-restore" {
		t.Errorf("saved title = %+v, want after-restore", s.Windows)
	}
}

func TestDaemonSessionCloseDuringInFlightSave(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "session.json")
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	d, _ := startTestDaemon(t, DaemonConfig{
		SessionFile:     sessionFile,
		Proc:            sessionTestProc(),
		SessionDebounce: 10 * time.Millisecond,
		SessionMaxWait:  30 * time.Millisecond,
		LaunchMapPath:   filepath.Join(dir, "missing.json"),
		SessionWriteFile: func(p string, s Session) error {
			once.Do(func() { close(started) })
			<-release
			return WriteSession(p, s)
		},
	})
	d.applyState(stateJSON(t, sessionTestState(true, "in-flight")))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("save never started")
	}
	closed := make(chan struct{})
	go func() {
		d.Close()
		close(closed)
	}()
	// Close must wait for the in-flight write and must not lose the save.
	select {
	case <-closed:
		t.Fatal("Close returned while session write was still in flight")
	case <-time.After(40 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close deadlocked after releasing write")
	}
	s, err := LoadSession(sessionFile)
	if err != nil {
		t.Fatalf("LoadSession after Close: %v", err)
	}
	if len(s.Windows) != 1 || s.Windows[0].Title != "in-flight" {
		t.Errorf("saved session = %+v, want in-flight", s.Windows)
	}
}
