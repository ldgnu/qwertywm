package ipc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigReadyPathResolutionAndWrite(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("QWERTYWM_CONFIG_READY", "")
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if got, want := ConfigReadyPath(), filepath.Join(dir, ConfigReadyFilename); got != want {
		t.Errorf("ConfigReadyPath = %q, want %q", got, want)
	}

	override := filepath.Join(dir, "custom.ready")
	t.Setenv("QWERTYWM_CONFIG_READY", override)
	if got := ConfigReadyPath(); got != override {
		t.Errorf("override path = %q, want %q", got, override)
	}
	t.Setenv("QWERTYWM_CONFIG_READY", "")

	// Without XDG_RUNTIME_DIR, fall back to the WEIRSOCK directory.
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("WEIRSOCK", filepath.Join(dir, "weir.sock"))
	if got, want := ConfigReadyPath(), filepath.Join(dir, ConfigReadyFilename); got != want {
		t.Errorf("WEIRSOCK fallback = %q, want %q", got, want)
	}

	path := filepath.Join(dir, "marker.ready")
	if err := WriteConfigReadyMarker(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "pid=") || !strings.Contains(string(data), "time=") {
		t.Errorf("marker content = %q", data)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("marker mode = %o, want 600", fi.Mode().Perm())
	}
}
