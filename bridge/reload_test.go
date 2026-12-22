package bridge

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"qwertywm/core"
)

func reloadTestBridge(t *testing.T, config string) (*Bridge, *core.Model) {
	t.Helper()
	dir := t.TempDir()
	// Keep the async config-ready marker out of the user's runtime dir.
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("QWERTYWM_CONFIG_READY", "")
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	model := core.NewModel()
	b := &Bridge{
		model:      model,
		log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		ConfigPath: path,
	}
	return b, model
}

func TestReloadConfigResetsBeforeSourcing(t *testing.T) {
	b, m := reloadTestBridge(t, "echo ok\n")
	if _, err := m.Dispatch([]string{"bind", "Super+Return", "spawn", "kitty"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Dispatch([]string{"rule", "add", "-app-id", "x", "float"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Dispatch([]string{"set", "gaps", "5", "5"}); err != nil {
		t.Fatal(err)
	}

	if _, err := b.runCommand([]string{"reload-config"}); err != nil {
		t.Fatalf("reload-config: %v", err)
	}
	if len(m.Bindings) != 0 || len(m.Rules) != 0 {
		t.Errorf("reload-config did not reset bindings/rules: %d/%d", len(m.Bindings), len(m.Rules))
	}
	if m.Workspaces["1"] != nil {
		t.Error("no workspaces should exist without outputs")
	}
}

func TestReloadConfigSyntaxErrorKeepsPreviousState(t *testing.T) {
	b, m := reloadTestBridge(t, "if then fi (\n")
	if _, err := m.Dispatch([]string{"bind", "Super+Return", "spawn", "kitty"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Dispatch([]string{"set", "gaps", "5", "5"}); err != nil {
		t.Fatal(err)
	}
	before := m.SnapshotConfigState()

	if _, err := b.runCommand([]string{"reload-config"}); err == nil {
		t.Fatal("reload-config succeeded on a config with a syntax error")
	}
	if len(m.Bindings) != len(before.Bindings) {
		t.Errorf("bindings after failed reload = %d, want %d (unchanged)", len(m.Bindings), len(before.Bindings))
	}
	if m.Workspaces["1"] != nil {
		t.Error("unexpected workspace")
	}
	if m.DefaultParams.InnerGap != 5 {
		t.Errorf("gaps after failed reload = %d, want 5 (unchanged)", m.DefaultParams.InnerGap)
	}
}

func TestValidateConfigSyntaxMissingFile(t *testing.T) {
	if err := validateConfigSyntax(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("validateConfigSyntax accepted a missing file")
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/home/u/.config/qwertywm/config": "'/home/u/.config/qwertywm/config'",
		"/tmp/it's config":                `'/tmp/it'\''s config'`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}
