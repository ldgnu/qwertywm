package bridge

import (
	"fmt"
	"os/exec"
	"strings"
)

// reloadConfig performs a full config reload:
//
//  1. validate the file with `sh -n`; if it has a syntax error the reload is
//     aborted before touching anything, so the current bindings, rules and
//     settings stay in place (logged clearly by the caller);
//  2. snapshot the config-derived state, then reset it to defaults so that
//     bindings, pointer bindings, rules, input settings and visual/behavior
//     options removed from the config actually disappear (windows,
//     workspaces, their layouts and DefaultLayout are preserved);
//  3. source the config file. If the shell cannot even be started, restore
//     the snapshot so the session is not left without bindings/rules.
//
// The sourcing itself runs asynchronously (a shell that calls qwertywmctl
// over the control socket); individual command errors are reported by
// qwertywmctl, not here.
func (b *Bridge) reloadConfig() error {
	if err := validateConfigSyntax(b.ConfigPath); err != nil {
		b.log.Warn("config reload skipped: config has errors; keeping previous config", "path", b.ConfigPath, "err", err)
		return err
	}
	prev := b.model.SnapshotConfigState()
	b.model.ResetConfigState()
	if err := b.spawnReloadConfig(". " + shellQuote(b.ConfigPath)); err != nil {
		b.model.RestoreConfigState(prev)
		b.log.Warn("config reload failed; restored previous config state", "path", b.ConfigPath, "err", err)
		return err
	}
	b.log.Info("config reloaded", "path", b.ConfigPath)
	return nil
}

// validateConfigSyntax parses path with the shell without executing it, so a
// broken config is rejected before the current config-derived state is reset.
func validateConfigSyntax(path string) error {
	out, err := exec.Command("/bin/sh", "-n", path).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("sh -n %s: %w: %s", path, err, msg)
		}
		return fmt.Errorf("sh -n %s: %w", path, err)
	}
	return nil
}

// shellQuote quotes s for /bin/sh with single quotes.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
