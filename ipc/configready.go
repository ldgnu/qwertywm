package ipc

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ConfigReadyFilename is the marker written after a config source finishes.
const ConfigReadyFilename = "qwertywm-config.ready"

// ConfigReadyPath returns the path of the config-applied marker:
//
//  1. $QWERTYWM_CONFIG_READY if set (tests/overrides).
//  2. $XDG_RUNTIME_DIR/qwertywm-config.ready.
//  3. The directory of $WEIRSOCK if set.
//  4. A per-uid file in the system temp directory.
//
// qwertywm (bridge) writes it and qwertywm-helper restart waits for it so
// session restore never races the asynchronous config source.
func ConfigReadyPath() string {
	if p := os.Getenv("QWERTYWM_CONFIG_READY"); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, ConfigReadyFilename)
	}
	if sock := os.Getenv("WEIRSOCK"); sock != "" {
		return filepath.Join(filepath.Dir(sock), ConfigReadyFilename)
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("qwertywm-config-%d.ready", os.Getuid()))
}

// WriteConfigReadyMarker atomically writes a marker containing the writer
// pid and timestamp (temp file in the same directory + rename, 0600).
func WriteConfigReadyMarker(path string) error {
	if path == "" {
		path = ConfigReadyPath()
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp := fmt.Sprintf("%s.tmp.%d.%d", path, os.Getpid(), time.Now().UnixNano())
	content := fmt.Sprintf("pid=%d\ntime=%s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
