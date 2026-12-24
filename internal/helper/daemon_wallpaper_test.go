package helper

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func waitForFileContains(t *testing.T, path, substr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var data string
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(path)
		data = string(b)
		if strings.Contains(data, substr) {
			return data
		}
		time.Sleep(10 * time.Millisecond)
	}
	return data
}

func TestDaemonHotplugWallpaperRestoreOnlyOnRealAdded(t *testing.T) {
	tests := []struct {
		name     string
		initial  string
		next     string
		wantCall bool
	}{
		{
			name: "baseline only",
			initial: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],` +
				`"workspaces":[{"name":"1"}]}`,
			next:     `{"focused_output":"HDMI-A-1","outputs":[{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],"workspaces":[{"name":"1"}]}`,
			wantCall: false,
		},
		{
			name: "same outputs",
			initial: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],` +
				`"workspaces":[{"name":"1"}]}`,
			next: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"3","focused":true}],` +
				`"workspaces":[{"name":"3"}]}`,
			wantCall: false,
		},
		{
			name: "removal only",
			initial: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true},` +
				`{"name":"DP-3","x":1920,"workspace":"11"}],"workspaces":[{"name":"1"}]}`,
			next: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],"workspaces":[{"name":"1"}]}`,
			wantCall: false,
		},
		{
			name: "synthetic added",
			initial: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],"workspaces":[{"name":"1"}]}`,
			next: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true},` +
				`{"name":"output-2","x":1920,"workspace":"11"}],"workspaces":[{"name":"1"}]}`,
			wantCall: false,
		},
		{
			name: "real added",
			initial: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],"workspaces":[{"name":"1"}]}`,
			next: `{"focused_output":"HDMI-A-1","outputs":[` +
				`{"name":"HDMI-A-1","x":0,"workspace":"4","focused":true},` +
				`{"name":"DP-3","x":1920,"workspace":"12"}],"workspaces":[{"name":"1"}]}`,
			wantCall: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeCommand()
			var mu sync.Mutex
			calls := 0
			called := make(chan struct{}, 4)
			d, dir := startTestDaemon(t, DaemonConfig{
				Command: fake.Command,
				WallpaperRestore: func() error {
					mu.Lock()
					calls++
					mu.Unlock()
					select {
					case called <- struct{}{}:
					default:
					}
					return nil
				},
			})
			d.applyState([]byte(tc.initial))
			d.applyState([]byte(tc.next))
			if tc.wantCall {
				select {
				case <-called:
				case <-time.After(3 * time.Second):
					t.Fatal("wallpaper restore was not called for real hotplug")
				}
				// Wait long enough for any duplicate call to show up.
				time.Sleep(50 * time.Millisecond)
				mu.Lock()
				got := calls
				mu.Unlock()
				if got != 1 {
					t.Errorf("wallpaper restore calls = %d, want 1", got)
				}
				logPath := d.cfg.HotplugLogPath
				logData := waitForFileContains(t, logPath, "wallpaper restore", 2*time.Second)
				if !strings.Contains(logData, "wallpaper restore") {
					t.Errorf("hotplug log missing wallpaper restore: %q", logData)
				}
				_ = dir
			} else {
				time.Sleep(80 * time.Millisecond)
				mu.Lock()
				got := calls
				mu.Unlock()
				if got != 0 {
					t.Errorf("wallpaper restore calls = %d, want 0", got)
				}
			}
		})
	}
}

func TestDaemonHotplugWallpaperRestoreAfterMonitorsDelayViewsFocus(t *testing.T) {
	fake := newFakeCommand(
		Output{Name: "HDMI-A-1", Workspace: "4", Focused: true},
		Output{Name: "DP-3", Workspace: "12"},
	)
	const delay = 80 * time.Millisecond
	var mu sync.Mutex
	var applyAt, restoreAt time.Time
	restoreCalls := make(chan struct{}, 1)
	var callsAtRestore []string
	d, _ := startTestDaemon(t, DaemonConfig{
		Command: fake.Command,
		MonitorsApply: func() error {
			mu.Lock()
			applyAt = time.Now()
			mu.Unlock()
			return nil
		},
		HotplugDelay: delay,
		WallpaperRestore: func() error {
			mu.Lock()
			restoreAt = time.Now()
			callsAtRestore = fake.snapshotCalls()
			mu.Unlock()
			restoreCalls <- struct{}{}
			return nil
		},
	})

	initial := `{"focused_output":"HDMI-A-1","outputs":[` +
		`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],"workspaces":[{"name":"1"}]}`
	realAdded := `{"focused_output":"HDMI-A-1","outputs":[` +
		`{"name":"HDMI-A-1","x":0,"workspace":"4","focused":true},` +
		`{"name":"DP-3","x":1920,"workspace":"12"}],"workspaces":[{"name":"1"}]}`
	d.applyState([]byte(initial))
	d.applyState([]byte(realAdded))

	select {
	case <-restoreCalls:
	case <-time.After(3 * time.Second):
		t.Fatal("wallpaper restore was not called")
	}

	mu.Lock()
	elapsed := restoreAt.Sub(applyAt)
	calls := append([]string(nil), callsAtRestore...)
	mu.Unlock()
	if elapsed < delay-5*time.Millisecond {
		t.Errorf("wallpaper restore ran after %s, want >= %s", elapsed, delay)
	}
	if !hasCallWithPrefix(calls, "view 11") {
		t.Errorf("views not applied before wallpaper restore: %v", calls)
	}
	if !hasCallWithPrefix(calls, "focus-output HDMI-A-1") {
		t.Errorf("focus not restored before wallpaper restore: %v", calls)
	}
}

func TestDaemonHotplugWallpaperRestoreErrorDoesNotAbort(t *testing.T) {
	fake := newFakeCommand(
		Output{Name: "HDMI-A-1", Workspace: "4", Focused: true},
		Output{Name: "DP-3", Workspace: "12"},
	)
	restoreDone := make(chan struct{}, 1)
	d, _ := startTestDaemon(t, DaemonConfig{
		Command: fake.Command,
		WallpaperRestore: func() error {
			restoreDone <- struct{}{}
			return errors.New("swaybg explotó")
		},
	})
	initial := `{"focused_output":"HDMI-A-1","outputs":[` +
		`{"name":"HDMI-A-1","x":0,"workspace":"1","focused":true}],"workspaces":[{"name":"1"}]}`
	realAdded := `{"focused_output":"HDMI-A-1","outputs":[` +
		`{"name":"HDMI-A-1","x":0,"workspace":"4","focused":true},` +
		`{"name":"DP-3","x":1920,"workspace":"12"}],"workspaces":[{"name":"1"}]}`
	d.applyState([]byte(initial))
	d.applyState([]byte(realAdded))

	select {
	case <-restoreDone:
	case <-time.After(3 * time.Second):
		t.Fatal("wallpaper restore was not called")
	}
	logData := waitForFileContains(t, d.cfg.HotplugLogPath, "wallpaper restore falló", 2*time.Second)
	if !strings.Contains(logData, "wallpaper restore falló: swaybg explotó") {
		t.Errorf("hotplug log missing failure: %q", logData)
	}
	if !strings.Contains(logData, "restore focus=HDMI-A-1") {
		t.Errorf("focus restore missing after wallpaper failure: %q", logData)
	}
	calls := fake.snapshotCalls()
	if !hasCallWithPrefix(calls, "view 11") {
		t.Errorf("view missing after wallpaper failure: %v", calls)
	}
	if !hasCallWithPrefix(calls, "focus-output HDMI-A-1") {
		t.Errorf("restore focus call missing after wallpaper failure: %v", calls)
	}
}

func TestWallpaperRestoreCommand(t *testing.T) {
	t.Run("missing binary", func(t *testing.T) {
		called := false
		err := WallpaperRestoreCommand(context.Background(),
			func(string) (string, error) { return "", errors.New("not found") },
			func(context.Context, string, ...string) error { called = true; return nil },
			time.Second)
		if err == nil || called {
			t.Fatalf("err=%v called=%v", err, called)
		}
	})

	t.Run("runs restore", func(t *testing.T) {
		var got []string
		err := WallpaperRestoreCommand(context.Background(),
			func(name string) (string, error) {
				if name != "wallpaper-rotate" {
					t.Errorf("lookpath = %q", name)
				}
				return "/usr/bin/wallpaper-rotate", nil
			},
			func(_ context.Context, name string, args ...string) error {
				got = append([]string{name}, args...)
				return nil
			},
			time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, " ") != "/usr/bin/wallpaper-rotate restore" {
			t.Errorf("argv = %v", got)
		}
	})

	t.Run("propagates failure", func(t *testing.T) {
		wantErr := errors.New("exit 1")
		err := WallpaperRestoreCommand(context.Background(),
			func(string) (string, error) { return "/bin/wallpaper-rotate", nil },
			func(context.Context, string, ...string) error { return wantErr },
			time.Second)
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		err := WallpaperRestoreCommand(context.Background(),
			func(string) (string, error) { return "/bin/wallpaper-rotate", nil },
			func(ctx context.Context, _ string, _ ...string) error {
				<-ctx.Done()
				return ctx.Err()
			},
			20*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "timeout") {
			t.Fatalf("err = %v, want timeout", err)
		}
	})
}
