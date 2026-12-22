package helper

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func writeFakeProc(t *testing.T, root string, pid int, comm string, uid int, env map[string]string) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status := fmt.Sprintf("Name:\t%s\nUid:\t%d\t%d\t%d\t%d\n", comm, uid, uid, uid, uid)
	if err := os.WriteFile(filepath.Join(dir, "status"), []byte(status), 0o644); err != nil {
		t.Fatal(err)
	}
	var envBytes []byte
	for k, v := range env {
		envBytes = append(envBytes, []byte(k+"="+v+"\x00")...)
	}
	if err := os.WriteFile(filepath.Join(dir, "environ"), envBytes, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanQwertywmPIDsFakeProc(t *testing.T) {
	root := t.TempDir()
	envA := map[string]string{"XDG_RUNTIME_DIR": "/run/a", "WAYLAND_DISPLAY": "wayland-1"}
	writeFakeProc(t, root, 100, "qwertywm", 1000, envA)
	writeFakeProc(t, root, 101, "qwertywm", 1000, map[string]string{"XDG_RUNTIME_DIR": "/run/b", "WAYLAND_DISPLAY": "wayland-1"})
	writeFakeProc(t, root, 102, "bash", 1000, envA)
	writeFakeProc(t, root, 103, "qwertywm", 2000, envA)
	writeFakeProc(t, root, 104, "qwertywm", 1000, map[string]string{"XDG_RUNTIME_DIR": "/run/a", "WAYLAND_DISPLAY": "wayland-2"})
	writeFakeProc(t, root, 105, "qwertywm", 1000, map[string]string{"XDG_RUNTIME_DIR": "/run/a"})
	if err := os.MkdirAll(filepath.Join(root, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "123"), []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Process with a missing environ file is skipped when filtering by env.
	writeFakeProc(t, root, 106, "qwertywm", 1000, envA)
	if err := os.Remove(filepath.Join(root, "106", "environ")); err != nil {
		t.Fatal(err)
	}

	pids, err := ScanQwertywmPIDs(root, 1000, envA)
	if err != nil {
		t.Fatal(err)
	}
	if len(pids) != 1 || pids[0] != 100 {
		t.Errorf("filtered pids = %v, want [100]", pids)
	}

	pids, err = ScanQwertywmPIDs(root, 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []int{100, 101, 104, 105, 106}
	if len(pids) != len(want) {
		t.Fatalf("unfiltered pids = %v, want %v", pids, want)
	}
	for i := range want {
		if pids[i] != want[i] {
			t.Errorf("unfiltered pids = %v, want %v", pids, want)
			break
		}
	}
}

func TestProcAliveAndCleanProcExe(t *testing.T) {
	if !procAlive(os.Getpid()) {
		t.Error("current process should be alive")
	}
	if procAlive(0) || procAlive(-1) {
		t.Error("non-positive pid should not be alive")
	}
	if got := cleanProcExe("/usr/local/bin/qwertywm (deleted)"); got != "/usr/local/bin/qwertywm" {
		t.Errorf("cleanProcExe = %q", got)
	}
	if got := cleanProcExe("/usr/local/bin/qwertywm"); got != "/usr/local/bin/qwertywm" {
		t.Errorf("cleanProcExe = %q", got)
	}
}
