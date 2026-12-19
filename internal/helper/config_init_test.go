package helper

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// repoFile resolves a path relative to the repository root using the
// location of this test source file, so tests do not depend on the working
// directory.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	p := filepath.Join(root, rel)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("repo file %s: %v", p, err)
	}
	return p
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(repoFile(t, rel))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return string(b)
}

func mustIndex(t *testing.T, s, needle string) int {
	t.Helper()
	idx := strings.Index(s, needle)
	if idx < 0 {
		t.Fatalf("init script does not contain %q", needle)
	}
	return idx
}

func TestInitRestoreOrderAndGuards(t *testing.T) {
	init := readRepoFile(t, "config/river/init")

	restore := mustIndex(t, init, "qwertywm-helper session restore --timeout 3")
	daemon := mustIndex(t, init, "qwertywm-helper daemon")
	bar := mustIndex(t, init, `"$HOME/.local/bin/bar-start"`)
	borders := mustIndex(t, init, `"$HOME/.local/bin/theme-borders"`)
	wallpaper := mustIndex(t, init, `"$HOME/.local/bin/wallpaper-rotate" restore`)
	pointerFocus := mustIndex(t, init, `"$HOME/.local/bin/qwertywm-pointer-focus"`)
	swayidle := mustIndex(t, init, "swayidle -w")
	waitSocket := mustIndex(t, init, "qwertywmctl wait-for-socket")
	sourceConfig := mustIndex(t, init, `. "$HOME/.config/qwertywm/config"`)
	noRestoreEnv := mustIndex(t, init, "QWERTYWM_NO_RESTORE")
	noRestoreFile := mustIndex(t, init, "NO_RESTORE")

	// Restore runs after config and before bar/wallpaper.
	if !(sourceConfig < restore) {
		t.Errorf("session restore (%d) must come after config source (%d)", restore, sourceConfig)
	}
	if !(waitSocket < restore) {
		t.Errorf("session restore (%d) must come after wait-for-socket (%d)", restore, waitSocket)
	}
	if !(restore < bar) {
		t.Errorf("session restore (%d) must come before bar-start (%d)", restore, bar)
	}
	if !(restore < borders) {
		t.Errorf("session restore (%d) must come before theme-borders (%d)", restore, borders)
	}
	if !(restore < wallpaper) {
		t.Errorf("session restore (%d) must come before wallpaper-rotate restore (%d)", restore, wallpaper)
	}
	if !(bar < wallpaper) {
		t.Errorf("bar-start (%d) must come before wallpaper-rotate (%d)", bar, wallpaper)
	}

	// The daemon starts after restore and before bar-start.
	if !(daemon > restore) {
		t.Errorf("qwertywm-helper daemon (%d) must come after session restore (%d)", daemon, restore)
	}
	if !(daemon < bar) {
		t.Errorf("qwertywm-helper daemon (%d) must come before bar-start (%d)", daemon, bar)
	}

	// Guards for NO_RESTORE env/file wrap the restore command and appear
	// before it.
	if !(noRestoreEnv < restore) {
		t.Errorf("QWERTYWM_NO_RESTORE guard (%d) must come before restore (%d)", noRestoreEnv, restore)
	}
	if !(noRestoreFile < restore) {
		t.Errorf("NO_RESTORE file guard (%d) must come before restore (%d)", noRestoreFile, restore)
	}
	if !strings.Contains(init, `[ -z "$QWERTYWM_NO_RESTORE" ]`) {
		t.Error("init missing QWERTYWM_NO_RESTORE guard")
	}
	if !strings.Contains(init, `[ ! -e "$HOME/.config/qwertywm/NO_RESTORE" ]`) {
		t.Error("init missing NO_RESTORE file guard")
	}

	// Initial views are placed before restore so restore wins if a saved
	// session exists.
	firstView := strings.Index(init, `"$HOME/.local/bin/qwertywm-ws" view 1`)
	secondView := strings.Index(init, `"$HOME/.local/bin/qwertywm-ws" view 11`)
	thirdView := strings.LastIndex(init, `"$HOME/.local/bin/qwertywm-ws" view 1`)
	if firstView < 0 || secondView < 0 || thirdView < 0 {
		t.Fatal("init missing initial workspace views")
	}
	if !(firstView < secondView && secondView < thirdView) {
		t.Errorf("initial views out of order: %d %d %d", firstView, secondView, thirdView)
	}
	if !(thirdView < restore) {
		t.Errorf("initial views (%d) must come before session restore (%d)", thirdView, restore)
	}

	// Other session helpers stay present after restore.
	for name, idx := range map[string]int{
		"pointer-focus": pointerFocus,
		"swayidle":      swayidle,
	} {
		if !(idx > restore) {
			t.Errorf("%s (%d) must come after restore (%d)", name, idx, restore)
		}
	}
	if !strings.Contains(init, "sleep 0.6") {
		t.Error("init lost the post-bar sleep 0.6 before wallpaper restore")
	}
	// Hotplug support remains via the daemon (monitors apply + daemon).
	if !strings.Contains(init, "qwertywm-helper monitors apply") {
		t.Error("init missing monitors apply")
	}
}

func TestConfigEnablesSessionRestoreAndAppsExample(t *testing.T) {
	cfg := readRepoFile(t, "config/qwertywm/config")
	if !strings.Contains(cfg, "qwertywmctl set session-restore on") {
		t.Error("config/qwertywm/config does not enable session-restore")
	}
	if !strings.Contains(cfg, "qwertywmctl set default-layout fibonacci") {
		t.Error("config/qwertywm/config lost default-layout fibonacci")
	}
	apps := readRepoFile(t, "config/qwertywm/session-apps.json")
	for _, want := range []string{`"apps"`, `"deny"`, "kitty"} {
		if !strings.Contains(apps, want) {
			t.Errorf("session-apps.json missing %q", want)
		}
	}
	readme := readRepoFile(t, "config/README.md")
	for _, want := range []string{
		"session-restore", "NO_RESTORE", "QWERTYWM_NO_RESTORE",
		"session.json", "session-apps.json", "qwertywm-helper session restore",
		"wallpaper-rotate", "bar-start",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("config/README.md missing %q", want)
		}
	}
}
