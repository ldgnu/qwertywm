package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"qwertywm/ipc"
)

func TestReloadConfigWritesReadyMarkerOnCompletion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("QWERTYWM_CONFIG_READY", "")
	_, b := newFakeRiver(t)

	applied := filepath.Join(dir, "config-applied")
	bad := filepath.Join(dir, "config-marker-too-early")
	config := filepath.Join(dir, "config")
	markerPath := ipc.ConfigReadyPath()
	script := "if [ -e '" + markerPath + "' ]; then echo early > '" + bad + "'; fi\n" +
		"sleep 0.1\n" +
		"touch '" + applied + "'\n"
	if err := os.WriteFile(config, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	b.ConfigPath = config

	out, err := b.runCommand([]string{"reload-config"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "reloaded" {
		t.Fatalf("reload-config output = %q, want reloaded", out)
	}
	waitForFile(t, applied)
	waitForFile(t, markerPath)
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("config ready marker existed before the config shell finished")
	}
	data, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "pid=") || !strings.Contains(string(data), "time=") {
		t.Errorf("marker content = %q, want pid/time", data)
	}
	fi, err := os.Stat(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("marker mode = %o, want 600", fi.Mode().Perm())
	}
}

func TestReloadConfigNonZeroStillWritesMarker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("QWERTYWM_CONFIG_READY", "")
	_, b := newFakeRiver(t)
	config := filepath.Join(dir, "config")
	if err := os.WriteFile(config, []byte("exit 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.ConfigPath = config
	markerPath := ipc.ConfigReadyPath()
	_ = os.Remove(markerPath)

	if _, err := b.runCommand([]string{"reload-config"}); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, markerPath)
}
