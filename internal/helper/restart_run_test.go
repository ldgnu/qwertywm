package helper

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func restartTestOpts(t *testing.T) RestartOptions {
	t.Helper()
	dir := t.TempDir()
	return RestartOptions{
		Timeout:         300 * time.Millisecond,
		LockPath:        filepath.Join(dir, "restart.lock"),
		RestoreLockPath: filepath.Join(dir, "restore.lock"),
		LogPath:         filepath.Join(dir, "logs", "restart.log"),
		SnapshotPath:    filepath.Join(dir, "snapshot.json"),
		QwertywmLogPath: filepath.Join(dir, "logs", "qwertywm.log"),
		ConfigPath:      filepath.Join(dir, "config"),
	}
}

type restartSignal struct {
	pid int
	sig syscall.Signal
}

type restartLaunchCall struct {
	bin    string
	config string
	log    string
}

type fakeRestart struct {
	clock *fakeClock

	oldState      State
	newState      State
	snapshotErr   error
	findErr       error
	pids          []int
	alive         map[int]bool
	deadOnAlive   map[int]bool
	binaries      []string
	launchPID     int
	launchedPID   int
	launchHook    func(bin, configPath, logPath string) (int, error)
	signalHook    func(pid int, sig syscall.Signal) error
	postStateHook func(call int) (State, error)
	cmdHook       func(args []string) error
	killGrace     time.Duration

	snapshotCalls int
	postCalls     int
	findCalled    bool
	launched      bool
	signals       []restartSignal
	launchCalls   []restartLaunchCall
	commands      [][]string
	logs          []string
	notifies      []string
	out           bytes.Buffer
	errOut        bytes.Buffer
}

func newFakeRestart(old State) *fakeRestart {
	f := &fakeRestart{
		clock:       newFakeClock(),
		oldState:    old,
		pids:        []int{123},
		alive:       map[int]bool{123: true},
		deadOnAlive: map[int]bool{},
		launchPID:   456,
		killGrace:   100 * time.Millisecond,
	}
	return f
}

func (f *fakeRestart) deps() RestartDeps {
	return RestartDeps{
		State: func(timeout time.Duration) (State, error) {
			if !f.launched {
				f.snapshotCalls++
				if f.snapshotErr != nil {
					return State{}, f.snapshotErr
				}
				return f.oldState, nil
			}
			f.postCalls++
			if f.postStateHook != nil {
				return f.postStateHook(f.postCalls)
			}
			return f.newState, nil
		},
		Command: func(timeout time.Duration, args ...string) error {
			f.commands = append(f.commands, append([]string(nil), args...))
			if f.cmdHook != nil {
				return f.cmdHook(args)
			}
			return nil
		},
		FindPIDs: func() ([]int, error) {
			f.findCalled = true
			if f.findErr != nil {
				return nil, f.findErr
			}
			return append([]int(nil), f.pids...), nil
		},
		Alive: func(pid int) bool {
			if f.deadOnAlive[pid] {
				return false
			}
			return f.alive[pid]
		},
		Signal: func(pid int, sig syscall.Signal) error {
			f.signals = append(f.signals, restartSignal{pid: pid, sig: sig})
			if f.signalHook != nil {
				return f.signalHook(pid, sig)
			}
			delete(f.alive, pid)
			return nil
		},
		Exe: func(pid int) (string, error) { return "/old/qwertywm", nil },
		Binaries: func(oldExe string) []string {
			if len(f.binaries) > 0 {
				return append([]string(nil), f.binaries...)
			}
			return []string{"/new/qwertywm"}
		},
		Launch: func(bin, configPath, logPath string) (int, error) {
			f.launchCalls = append(f.launchCalls, restartLaunchCall{bin: bin, config: configPath, log: logPath})
			var pid int
			var err error
			if f.launchHook != nil {
				pid, err = f.launchHook(bin, configPath, logPath)
			} else {
				pid, err = f.launchPID, nil
			}
			if err != nil {
				return 0, err
			}
			if pid <= 0 {
				pid = f.launchPID
			}
			f.launched = true
			f.launchedPID = pid
			f.alive[pid] = true
			return pid, nil
		},
		Notify:    func(title, msg string) { f.notifies = append(f.notifies, title+": "+msg) },
		Now:       f.clock.Now,
		Sleep:     f.clock.Sleep,
		KillGrace: f.killGrace,
		Log:       func(s string) { f.logs = append(f.logs, s) },
		Out:       &f.out,
		Err:       &f.errOut,
	}
}

func TestParseRestartArgsAndHelp(t *testing.T) {
	opts, err := parseRestartArgs(nil)
	if err != nil || opts.Timeout != 5*time.Second {
		t.Errorf("default opts = %+v, %v", opts, err)
	}
	opts, err = parseRestartArgs([]string{"--timeout", "3"})
	if err != nil || opts.Timeout != 3*time.Second {
		t.Errorf("bare timeout opts = %+v, %v", opts, err)
	}
	opts, err = parseRestartArgs([]string{"--timeout=1500ms"})
	if err != nil || opts.Timeout != 1500*time.Millisecond {
		t.Errorf("duration opts = %+v, %v", opts, err)
	}
	opts, err = parseRestartArgs([]string{"--timeout", "2.5"})
	if err != nil || opts.Timeout != 2500*time.Millisecond {
		t.Errorf("float seconds opts = %+v, %v", opts, err)
	}
	opts, err = parseRestartArgs([]string{"--timeout", "60s"})
	if err != nil || opts.Timeout != maxRestartTimeout {
		t.Errorf("clamped opts = %+v, %v", opts, err)
	}
	if _, err := parseRestartArgs([]string{"--help"}); !errors.Is(err, errRestartHelp) {
		t.Errorf("--help err = %v, want errRestartHelp", err)
	}
	if _, err := parseRestartArgs([]string{"-h"}); !errors.Is(err, errRestartHelp) {
		t.Errorf("-h err = %v, want errRestartHelp", err)
	}
	for _, bad := range [][]string{
		{"--timeout"},
		{"--timeout", "abc"},
		{"--timeout", "0"},
		{"--timeout", "-1s"},
		{"--bogus"},
		{"extra"},
	} {
		if _, err := parseRestartArgs(bad); err == nil {
			t.Errorf("parseRestartArgs(%v) succeeded, want error", bad)
		}
	}
}

func TestRunRestartSuccessFlow(t *testing.T) {
	opts := restartTestOpts(t)
	f := newFakeRestart(restartTestOldState())
	f.newState = restartTestNewState()
	rc := runRestart(opts, f.deps())
	if rc != 0 {
		t.Fatalf("rc = %d, out=%q err=%q logs=%v", rc, f.out.String(), f.errOut.String(), f.logs)
	}
	if f.snapshotCalls != 1 {
		t.Errorf("snapshot state calls = %d, want 1", f.snapshotCalls)
	}
	if len(f.signals) != 1 || f.signals[0].pid != 123 || f.signals[0].sig != syscall.SIGTERM {
		t.Errorf("signals = %+v", f.signals)
	}
	if len(f.launchCalls) != 1 {
		t.Fatalf("launch calls = %+v", f.launchCalls)
	}
	lc := f.launchCalls[0]
	if lc.bin != "/new/qwertywm" || lc.config != opts.ConfigPath || lc.log != opts.QwertywmLogPath {
		t.Errorf("launch call = %+v", lc)
	}
	// Workspaces first, then windows, focus last.
	if len(f.commands) != 10 {
		t.Fatalf("commands = %v", cmdStrings(f.commands))
	}
	if got := strings.Join(f.commands[0], " "); got != "restore-workspace HDMI-A-1 2 fibonacci main-ratio=0.6 main-count=1 main-location=left" {
		t.Errorf("first command = %q", got)
	}
	if got := strings.Join(f.commands[len(f.commands)-1], " "); got != "restore-window 10 focus" {
		t.Errorf("last command = %q, want focus last", got)
	}
	if !hasCmdPrefix(cmdStrings(f.commands), "restore-window 12 workspace 4 floating 50 60 500 400 fullscreen on") {
		t.Errorf("missing floating window command: %v", cmdStrings(f.commands))
	}
	out := f.out.String()
	if !strings.Contains(out, "restart ok") || !strings.Contains(out, "4/4") || !strings.Contains(out, "ms") {
		t.Errorf("summary = %q", out)
	}
	if f.errOut.Len() != 0 {
		t.Errorf("stderr on success = %q", f.errOut.String())
	}
	if len(f.notifies) != 0 {
		t.Errorf("notifications on success = %v", f.notifies)
	}
	if _, err := os.Stat(opts.SnapshotPath); !os.IsNotExist(err) {
		t.Errorf("snapshot temp file not removed: %v", err)
	}
	logData, err := os.ReadFile(opts.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "snapshot temporal") || !strings.Contains(string(logData), "restart ok") {
		t.Errorf("restart log = %s", logData)
	}
	// Locks released.
	unlock, ok := acquireRestoreLock(opts.LockPath)
	if !ok {
		t.Error("restart lock still held after run")
	} else {
		unlock()
	}
	unlock, ok = acquireRestoreLock(opts.RestoreLockPath)
	if !ok {
		t.Error("restore lock still held after run")
	} else {
		unlock()
	}
}

func simpleOldNewState() (State, State) {
	old := State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		FocusedWindow: 1,
		Outputs:       []Output{{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "1", Focused: true}},
		Workspaces:    []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "fibonacci"}},
		Windows: []Window{
			{ID: 1, AppID: "kitty", Title: "term", Workspace: "1", Focused: true, PID: 100, Identifier: "id1"},
		},
	}
	fresh := State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		Outputs:       []Output{{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "1", Focused: true}},
		Workspaces:    []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []Window{
			{ID: 77, AppID: "kitty", Title: "term", Workspace: "1", Focused: true, PID: 100, Identifier: "id1"},
		},
	}
	return old, fresh
}

func TestRunRestartPollsSocketAndWaitsForWindows(t *testing.T) {
	opts := restartTestOpts(t)
	opts.Timeout = time.Second
	old, fresh := simpleOldNewState()
	f := newFakeRestart(old)
	f.postStateHook = func(call int) (State, error) {
		switch call {
		case 1, 2:
			return State{}, errors.New("socket no disponible")
		case 3, 4:
			return State{Outputs: fresh.Outputs, Workspaces: fresh.Workspaces}, nil
		default:
			return fresh, nil
		}
	}
	rc := runRestart(opts, f.deps())
	if rc != 0 {
		t.Fatalf("rc = %d out=%q logs=%v", rc, f.out.String(), f.logs)
	}
	if f.postCalls != 5 {
		t.Errorf("post state calls = %d, want 5", f.postCalls)
	}
	wantSleeps := []time.Duration{50 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond}
	if len(f.clock.sleeps) != len(wantSleeps) {
		t.Fatalf("sleeps = %v, want %v", f.clock.sleeps, wantSleeps)
	}
	for i, w := range wantSleeps {
		if f.clock.sleeps[i] != w {
			t.Errorf("sleep[%d] = %v, want %v", i, f.clock.sleeps[i], w)
		}
	}
	cmds := cmdStrings(f.commands)
	if !hasCmdPrefix(cmds, "restore-window 77 workspace 1 tiled fullscreen off") {
		t.Errorf("restore-window 77 missing: %v", cmds)
	}
	if !hasCmdPrefix(cmds, "restore-window 77 focus") {
		t.Errorf("focus missing: %v", cmds)
	}
	if !strings.Contains(f.out.String(), "1/1") || !strings.Contains(f.out.String(), "restart ok") {
		t.Errorf("summary = %q", f.out.String())
	}
}

func TestRunRestartTimeoutMissingWindowReportsPartial(t *testing.T) {
	opts := restartTestOpts(t)
	old, fresh := simpleOldNewState()
	old.Windows = append(old.Windows, Window{ID: 2, AppID: "zen", Title: "second", Workspace: "1", PID: 200, Identifier: "id2"})
	f := newFakeRestart(old)
	f.newState = fresh // only id1 reappears
	rc := runRestart(opts, f.deps())
	if rc != 1 {
		t.Fatalf("rc = %d, want 1 (out=%q)", rc, f.out.String())
	}
	out := f.out.String()
	if !strings.Contains(out, "restart failed") || !strings.Contains(out, "1/2") || !strings.Contains(out, "no reaparecieron 1") {
		t.Errorf("summary = %q", out)
	}
	if f.errOut.Len() == 0 {
		t.Error("expected legible error on stderr")
	}
	if len(f.notifies) != 1 {
		t.Errorf("notifications = %v, want 1", f.notifies)
	}
	// New WM stays alive; only the old process got SIGTERM.
	if !f.alive[456] {
		t.Error("new qwertywm should remain alive")
	}
	if len(f.signals) != 1 || f.signals[0].pid != 123 {
		t.Errorf("signals = %+v", f.signals)
	}
	if len(f.clock.sleeps) != 3 {
		t.Errorf("window wait sleeps = %v, want 3x100ms", f.clock.sleeps)
	}
	if _, err := os.Stat(opts.SnapshotPath); !os.IsNotExist(err) {
		t.Errorf("snapshot temp file not removed: %v", err)
	}
}

func TestRunRestartSocketTimeoutKeepsNewAlive(t *testing.T) {
	opts := restartTestOpts(t)
	opts.Timeout = 200 * time.Millisecond
	old, _ := simpleOldNewState()
	f := newFakeRestart(old)
	f.postStateHook = func(int) (State, error) { return State{}, errors.New("connection refused") }
	rc := runRestart(opts, f.deps())
	if rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
	out := f.out.String()
	if !strings.Contains(out, "restart failed") || !strings.Contains(out, "socket no respondió") {
		t.Errorf("summary = %q", out)
	}
	if !f.alive[456] {
		t.Error("new qwertywm should not be killed on socket timeout")
	}
	for _, s := range f.signals {
		if s.pid == 456 {
			t.Errorf("new process was signaled: %+v", f.signals)
		}
	}
	if len(f.commands) != 0 {
		t.Errorf("commands executed despite socket timeout: %v", f.commands)
	}
	if len(f.notifies) != 1 {
		t.Errorf("notifications = %v", f.notifies)
	}
}

func TestRunRestartLaunchFailureFallsBackToOldBinary(t *testing.T) {
	t.Run("launch error", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, fresh := simpleOldNewState()
		f := newFakeRestart(old)
		f.newState = fresh
		f.binaries = []string{"/bad/new", "/old/qwertywm"}
		f.launchHook = func(bin, cfg, log string) (int, error) {
			if bin == "/bad/new" {
				return 0, errors.New("archivo no encontrado")
			}
			return 456, nil
		}
		rc := runRestart(opts, f.deps())
		if rc != 0 {
			t.Fatalf("rc = %d out=%q", rc, f.out.String())
		}
		if len(f.launchCalls) != 2 || f.launchCalls[0].bin != "/bad/new" || f.launchCalls[1].bin != "/old/qwertywm" {
			t.Errorf("launch calls = %+v", f.launchCalls)
		}
		if len(f.notifies) != 0 {
			t.Errorf("notifications = %v", f.notifies)
		}
	})

	t.Run("process exits before socket", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, fresh := simpleOldNewState()
		f := newFakeRestart(old)
		f.binaries = []string{"/crashy/new", "/old/qwertywm"}
		f.launchHook = func(bin, cfg, log string) (int, error) {
			if bin == "/crashy/new" {
				f.deadOnAlive[999] = true
				return 999, nil
			}
			return 456, nil
		}
		f.postStateHook = func(int) (State, error) {
			if f.launchedPID == 999 {
				return State{}, errors.New("crashy no conectó")
			}
			return fresh, nil
		}
		rc := runRestart(opts, f.deps())
		if rc != 0 {
			t.Fatalf("rc = %d out=%q logs=%v", rc, f.out.String(), f.logs)
		}
		if len(f.launchCalls) != 2 {
			t.Errorf("launch calls = %+v", f.launchCalls)
		}
		if !hasCmdPrefix(cmdStrings(f.commands), "restore-window 77 workspace 1 tiled fullscreen off") {
			t.Errorf("commands after fallback = %v", cmdStrings(f.commands))
		}
	})

	t.Run("all launches fail", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, _ := simpleOldNewState()
		f := newFakeRestart(old)
		f.binaries = []string{"/bad1", "/bad2"}
		f.launchHook = func(bin, cfg, log string) (int, error) {
			return 0, errors.New("no ejecutable")
		}
		rc := runRestart(opts, f.deps())
		if rc != 1 {
			t.Fatalf("rc = %d, want 1", rc)
		}
		out := f.out.String()
		if !strings.Contains(out, "restart failed") || !strings.Contains(out, "no se pudo iniciar qwertywm") {
			t.Errorf("summary = %q", out)
		}
		if len(f.launchCalls) != 2 {
			t.Errorf("launch calls = %+v", f.launchCalls)
		}
		if len(f.commands) != 0 {
			t.Errorf("commands = %v, want none", f.commands)
		}
		if len(f.notifies) != 1 {
			t.Errorf("notifications = %v", f.notifies)
		}
	})
}

func TestRunRestartKillGraceAndSigkill(t *testing.T) {
	t.Run("kill after grace", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, fresh := simpleOldNewState()
		f := newFakeRestart(old)
		f.newState = fresh
		f.signalHook = func(pid int, sig syscall.Signal) error {
			if sig == syscall.SIGKILL {
				delete(f.alive, pid)
			}
			return nil
		}
		rc := runRestart(opts, f.deps())
		if rc != 0 {
			t.Fatalf("rc = %d out=%q", rc, f.out.String())
		}
		if len(f.signals) != 2 || f.signals[0].sig != syscall.SIGTERM || f.signals[1].sig != syscall.SIGKILL {
			t.Errorf("signals = %+v, want TERM then KILL", f.signals)
		}
	})

	t.Run("still alive after sigkill aborts before launch", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, _ := simpleOldNewState()
		f := newFakeRestart(old)
		f.signalHook = func(pid int, sig syscall.Signal) error { return nil }
		rc := runRestart(opts, f.deps())
		if rc != 1 {
			t.Fatalf("rc = %d, want 1", rc)
		}
		if len(f.launchCalls) != 0 {
			t.Errorf("launched despite old WM alive: %+v", f.launchCalls)
		}
		out := f.out.String()
		if !strings.Contains(out, "restart failed") || !strings.Contains(out, "SIGKILL") {
			t.Errorf("summary = %q", out)
		}
	})
}

func TestRunRestartGuardsAndLocks(t *testing.T) {
	t.Run("restart lock busy", func(t *testing.T) {
		opts := restartTestOpts(t)
		unlock, ok := acquireRestoreLock(opts.LockPath)
		if !ok {
			t.Fatal("setup lock failed")
		}
		defer unlock()
		old, fresh := simpleOldNewState()
		f := newFakeRestart(old)
		f.newState = fresh
		rc := runRestart(opts, f.deps())
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
		if f.snapshotCalls != 0 || len(f.signals) != 0 || len(f.launchCalls) != 0 {
			t.Errorf("effects on busy lock: snapshot=%d signals=%v launch=%v", f.snapshotCalls, f.signals, f.launchCalls)
		}
		if !strings.Contains(f.out.String(), "restart skipped") {
			t.Errorf("out = %q", f.out.String())
		}
	})

	t.Run("restore lock busy", func(t *testing.T) {
		opts := restartTestOpts(t)
		unlock, ok := acquireRestoreLock(opts.RestoreLockPath)
		if !ok {
			t.Fatal("setup lock failed")
		}
		defer unlock()
		old, fresh := simpleOldNewState()
		f := newFakeRestart(old)
		f.newState = fresh
		rc := runRestart(opts, f.deps())
		if rc != 1 {
			t.Fatalf("rc = %d, want 1", rc)
		}
		if f.snapshotCalls != 0 || len(f.signals) != 0 || len(f.launchCalls) != 0 {
			t.Errorf("effects with restore lock held: %v %v %v", f.snapshotCalls, f.signals, f.launchCalls)
		}
		if !strings.Contains(f.out.String(), "session restore en curso") {
			t.Errorf("out = %q", f.out.String())
		}
	})

	t.Run("state error does not kill", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, _ := simpleOldNewState()
		f := newFakeRestart(old)
		f.snapshotErr = errors.New("ipc caído")
		rc := runRestart(opts, f.deps())
		if rc != 1 {
			t.Fatalf("rc = %d, want 1", rc)
		}
		if f.findCalled || len(f.signals) != 0 || len(f.launchCalls) != 0 {
			t.Errorf("effects after state error: find=%v signals=%v launch=%v", f.findCalled, f.signals, f.launchCalls)
		}
		if !strings.Contains(f.out.String(), "no se pudo obtener el estado") {
			t.Errorf("out = %q", f.out.String())
		}
		if _, err := os.Stat(opts.SnapshotPath); !os.IsNotExist(err) {
			t.Errorf("snapshot should not exist: %v", err)
		}
	})

	t.Run("no pid found", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, _ := simpleOldNewState()
		f := newFakeRestart(old)
		f.pids = nil
		rc := runRestart(opts, f.deps())
		if rc != 1 {
			t.Fatalf("rc = %d, want 1", rc)
		}
		if !f.findCalled || len(f.signals) != 0 || len(f.launchCalls) != 0 {
			t.Errorf("effects with no pid: find=%v signals=%v launch=%v", f.findCalled, f.signals, f.launchCalls)
		}
		if !strings.Contains(f.out.String(), "no se encontró el proceso") {
			t.Errorf("out = %q", f.out.String())
		}
		if _, err := os.Stat(opts.SnapshotPath); !os.IsNotExist(err) {
			t.Errorf("snapshot temp file not removed: %v", err)
		}
	})

	t.Run("find pids error", func(t *testing.T) {
		opts := restartTestOpts(t)
		old, _ := simpleOldNewState()
		f := newFakeRestart(old)
		f.findErr = errors.New("proc ilegible")
		rc := runRestart(opts, f.deps())
		if rc != 1 {
			t.Fatalf("rc = %d, want 1", rc)
		}
		if len(f.signals) != 0 || len(f.launchCalls) != 0 {
			t.Errorf("effects after find error: %v %v", f.signals, f.launchCalls)
		}
	})
}

func TestRunRestartCommandFailureReportsPartial(t *testing.T) {
	opts := restartTestOpts(t)
	old, fresh := simpleOldNewState()
	old.Windows = append(old.Windows, Window{ID: 2, AppID: "zen", Title: "second", Workspace: "1", PID: 200, Identifier: "id2"})
	fresh.Windows = append(fresh.Windows, Window{ID: 78, AppID: "zen", Title: "second", Workspace: "1", PID: 200, Identifier: "id2"})
	f := newFakeRestart(old)
	f.newState = fresh
	f.cmdHook = func(args []string) error {
		if len(args) >= 2 && args[0] == "restore-window" && args[1] == "78" && len(args) > 2 && args[2] == "workspace" {
			return errors.New("ventana desapareció")
		}
		return nil
	}
	rc := runRestart(opts, f.deps())
	if rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
	out := f.out.String()
	if !strings.Contains(out, "restart failed") || !strings.Contains(out, "1/2") || !strings.Contains(out, "1 error") {
		t.Errorf("summary = %q", out)
	}
	cmds := cmdStrings(f.commands)
	// Both window commands and the final focus are attempted despite the error.
	if !hasCmdPrefix(cmds, "restore-window 77 workspace 1 tiled fullscreen off") ||
		!hasCmdPrefix(cmds, "restore-window 78 workspace 1 tiled fullscreen off") ||
		!hasCmdPrefix(cmds, "restore-window 77 focus") {
		t.Errorf("commands = %v", cmds)
	}
	if len(f.notifies) != 1 {
		t.Errorf("notifications = %v", f.notifies)
	}
}

func TestResolveQwertywmBinariesAndArgv(t *testing.T) {
	oldExe := "/old/qwertywm"
	env := map[string]string{"QWERTYWM_BIN": "/custom/qwertywm"}
	got := resolveQwertywmBinaries(oldExe,
		func(k string) string { return env[k] },
		func(name string) (string, error) { return "/usr/bin/qwertywm", nil },
		func(p string) bool { return p == oldExe },
	)
	want := []string{"/custom/qwertywm", "/usr/bin/qwertywm", oldExe}
	if len(got) != len(want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("candidates = %v, want %v", got, want)
		}
	}

	// Dedup and include /usr/local/bin/qwertywm when executable.
	got = resolveQwertywmBinaries(oldExe,
		func(k string) string { return "/usr/bin/qwertywm" },
		func(name string) (string, error) { return "/usr/bin/qwertywm", nil },
		func(p string) bool { return true },
	)
	want = []string{"/usr/bin/qwertywm", "/usr/local/bin/qwertywm", oldExe}
	if len(got) != len(want) {
		t.Fatalf("dedup candidates = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("dedup candidates = %v, want %v", got, want)
		}
	}

	argv := restartQwertywmArgv("/usr/local/bin/qwertywm", "/home/u/.config/qwertywm/config")
	if strings.Join(argv, " ") != "/usr/local/bin/qwertywm -config /home/u/.config/qwertywm/config" {
		t.Errorf("argv = %v", argv)
	}
	if argv := restartQwertywmArgv("/usr/local/bin/qwertywm", ""); len(argv) != 1 || argv[0] != "/usr/local/bin/qwertywm" {
		t.Errorf("argv without config = %v", argv)
	}
}

func TestConfigBindingRestartAndReloadConfig(t *testing.T) {
	cfg := readRepoFile(t, "config/qwertywm/config")
	if !strings.Contains(cfg, "qwertywmctl bind $mod+Shift+r spawn qwertywm-helper restart") {
		t.Error("config/qwertywm/config: falta bind Super+Shift+r -> qwertywm-helper restart")
	}
	if !strings.Contains(cfg, "qwertywmctl bind $mod+Shift+c spawn qwertywmctl reload-config") {
		t.Error("config/qwertywm/config: Super+Shift+c debe seguir siendo reload-config")
	}
	if strings.Contains(cfg, "qwertywmctl bind $mod+Shift+r spawn qwertywmctl reload-config") {
		t.Error("config/qwertywm/config: Super+Shift+r sigue apuntando a reload-config")
	}
	if !strings.Contains(cfg, "qwertywmctl set session-restore on") ||
		!strings.Contains(cfg, "qwertywmctl set default-layout fibonacci") {
		t.Error("config/qwertywm/config perdió session-restore o default-layout")
	}
}
