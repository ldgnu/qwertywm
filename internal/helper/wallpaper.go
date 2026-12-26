package helper

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// DefaultWallpaperRestoreTimeout bounds how long `wallpaper-rotate restore`
// may run before being killed.
const DefaultWallpaperRestoreTimeout = 4 * time.Second

// WallpaperRestoreCommand runs `wallpaper-rotate restore` using the given
// lookup/runner functions with a bounded timeout. It returns an error when the
// binary is missing, the command fails, or the timeout expires.
func WallpaperRestoreCommand(ctx context.Context, lookPath func(string) (string, error), run func(context.Context, string, ...string) error, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = DefaultWallpaperRestoreTimeout
	}
	path, err := lookPath("wallpaper-rotate")
	if err != nil {
		return fmt.Errorf("wallpaper-rotate no encontrado: %w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := run(cctx, path, "restore"); err != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("wallpaper-rotate restore timeout tras %s: %w", timeout, err)
		}
		return err
	}
	return nil
}

func execDiscard(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	// Leaving Stdout/Stderr nil connects them to the null device.
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.WaitDelay = 500 * time.Millisecond
	return cmd.Run()
}

// DefaultWallpaperRestore restores wallpapers via `wallpaper-rotate restore`
// with a bounded timeout. It is intended as the production hotplug hook.
func DefaultWallpaperRestore() error {
	return WallpaperRestoreCommand(context.Background(), exec.LookPath, execDiscard, DefaultWallpaperRestoreTimeout)
}
