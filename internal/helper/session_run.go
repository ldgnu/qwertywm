package helper

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RestoreOptions configure a CLI restore run.
type RestoreOptions struct {
	Timeout       time.Duration
	DryRun        bool
	Force         bool
	SessionPath   string
	LogPath       string
	LockPath      string
	LaunchMapPath string
}

const (
	defaultRestoreTimeout = 3 * time.Second
	maxRestoreTimeout     = 8 * time.Second
)

// DefaultSessionRestoreLogPath returns ~/.cache/qwertywm/session-restore.log
// (overridable with QWERTYWM_SESSION_RESTORE_LOG).
func DefaultSessionRestoreLogPath() string {
	if p := os.Getenv("QWERTYWM_SESSION_RESTORE_LOG"); p != "" {
		return p
	}
	return homePath(".cache/qwertywm/session-restore.log")
}

func restoreLockPath() string {
	if p := os.Getenv("QWERTYWM_RESTORE_LOCK"); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "qwertywm-restore.lock")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("qwertywm-restore-%d.lock", os.Getuid()))
}

func parseTimeoutFlag(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	// Accept bare seconds like "--timeout 3" (used by config/river/init).
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return time.Duration(f * float64(time.Second)), nil
	}
	return 0, fmt.Errorf("invalid timeout %q", s)
}

func parseRestoreArgs(args []string) (RestoreOptions, error) {
	opts := RestoreOptions{Timeout: defaultRestoreTimeout}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--timeout":
			if i+1 >= len(args) {
				return opts, errors.New("--timeout requires a value")
			}
			i++
			d, err := parseTimeoutFlag(args[i])
			if err != nil {
				return opts, err
			}
			opts.Timeout = d
		case strings.HasPrefix(a, "--timeout="):
			d, err := parseTimeoutFlag(strings.TrimPrefix(a, "--timeout="))
			if err != nil {
				return opts, err
			}
			opts.Timeout = d
		case a == "--dry-run":
			opts.DryRun = true
		case a == "--force":
			opts.Force = true
		case a == "-h" || a == "--help":
			return opts, errors.New("usage: qwertywm-helper session restore [--timeout 3s] [--dry-run] [--force]")
		default:
			return opts, fmt.Errorf("unknown argument %q (usage: qwertywm-helper session restore [--timeout 3s] [--dry-run] [--force])", a)
		}
	}
	if opts.Timeout <= 0 {
		return opts, fmt.Errorf("timeout must be positive")
	}
	if opts.Timeout > maxRestoreTimeout {
		opts.Timeout = maxRestoreTimeout
	}
	return opts, nil
}

// RunSessionRestore is the CLI entry point for "qwertywm-helper session
// restore". It returns 0 for all runtime conditions (including disabled or
// corrupt session) and 2 only for usage errors so it never breaks login.
func RunSessionRestore(args []string) int {
	opts, err := parseRestoreArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "qwertywm-helper session restore:", err)
		return 2
	}
	return runSessionRestore(opts, defaultRestoreDeps())
}

func defaultRestoreDeps() RestoreDeps {
	deps := RestoreDeps{
		Proc:  ProcFSReader{},
		Now:   time.Now,
		Sleep: time.Sleep,
	}
	ipcPath, ipcErr := DefaultIPCPath()
	var client *IPCClient
	if ipcErr == nil {
		client = NewIPCClient(ipcPath)
	}
	deps.State = func() (State, error) {
		if client == nil {
			return State{}, ipcErr
		}
		out, err := client.Command("get", "state")
		if err != nil {
			return State{}, err
		}
		return ParseState([]byte(out)), nil
	}
	deps.StateTimeout = func(timeout time.Duration) (State, error) {
		if client == nil {
			return State{}, ipcErr
		}
		out, err := client.CommandTimeout(timeout, "get", "state")
		if err != nil {
			return State{}, err
		}
		return ParseState([]byte(out)), nil
	}
	deps.Command = func(args ...string) error {
		if client == nil {
			return ipcErr
		}
		_, err := client.Command(args...)
		return err
	}
	deps.CommandTimeout = func(timeout time.Duration, args ...string) error {
		if client == nil {
			return ipcErr
		}
		_, err := client.CommandTimeout(timeout, args...)
		return err
	}
	deps.Spawn = func(argv []string, cwd string) (int, error) {
		home := os.Getenv("HOME")
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		return realSpawn(argv, cwd, home)
	}
	return deps
}

func invokeState(deps RestoreDeps, timeout time.Duration) (State, error) {
	if deps.StateTimeout != nil {
		return deps.StateTimeout(timeout)
	}
	return deps.State()
}

func runSessionRestore(opts RestoreOptions, deps RestoreDeps) int {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultRestoreTimeout
	}
	if opts.Timeout > maxRestoreTimeout {
		opts.Timeout = maxRestoreTimeout
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	// Global deadline measured from the start of the CLI run; settings
	// check, plan execution and IPC all share this budget.
	globalDeadline := nowFn().Add(opts.Timeout)
	budgetLeft := func() (time.Duration, bool) {
		rem := globalDeadline.Sub(nowFn())
		if rem <= 0 {
			return 0, false
		}
		return rem, true
	}
	if opts.SessionPath == "" {
		opts.SessionPath = DefaultSessionPath()
	}
	if opts.LogPath == "" {
		opts.LogPath = DefaultSessionRestoreLogPath()
	}
	if opts.LaunchMapPath == "" {
		opts.LaunchMapPath = DefaultLaunchMapPath()
	}
	if opts.LockPath == "" {
		opts.LockPath = restoreLockPath()
	}

	userLog := deps.Log
	logFile := openRestoreLog(opts.LogPath)
	if logFile != nil {
		defer logFile.Close()
	}
	logf := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if logFile != nil {
			fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("2006-01-02 15:04:05.000"), msg)
		}
		if userLog != nil {
			userLog(msg)
		}
	}

	logf("session restore start timeout=%v dry_run=%v force=%v", opts.Timeout, opts.DryRun, opts.Force)

	if NoRestoreRequested() {
		logf("NO_RESTORE present or QWERTYWM_NO_RESTORE set; skipping restore")
		return 0
	}

	unlock, locked := acquireRestoreLock(opts.LockPath)
	if !locked {
		logf("another restore is running (lock %s busy); skipping", opts.LockPath)
		return 0
	}
	defer unlock()

	rem, ok := budgetLeft()
	if !ok {
		logf("restore deadline exceeded before querying state; skipping")
		return 0
	}
	st, err := invokeState(deps, rem)
	if err != nil {
		logf("get state failed: %v; skipping restore", err)
		return 0
	}
	if !st.Settings.SessionRestore {
		logf("session-restore setting is off; skipping restore")
		return 0
	}

	session, err := LoadSession(opts.SessionPath)
	if err != nil {
		logf("cannot load session %s: %v; skipping restore", opts.SessionPath, err)
		return 0
	}
	lm, err := LoadLaunchMap(opts.LaunchMapPath)
	if err != nil {
		logf("invalid launch map %s: %v (using defaults)", opts.LaunchMapPath, err)
		lm = DefaultLaunchMap()
	}
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	plan := PlanRestore(session, st, RestoreEnv{Deny: lm.Deny, Home: home})
	for _, line := range plan.Log {
		logf("plan: %s", line)
	}
	if opts.DryRun {
		fmt.Print(FormatPlan(plan))
		logf("dry-run: plan printed, no commands executed")
		return 0
	}

	rem, ok = budgetLeft()
	if !ok {
		logf("restore deadline exceeded before executing plan; skipping")
		return 0
	}
	deps.Now = nowFn
	deps.Initial = st
	deps.Timeout = rem
	deps.Deny = lm.Deny
	deps.Log = func(msg string) { logf("%s", msg) }
	report := Execute(plan, deps)
	logf("session restore done: launches=%d matched=%d existing=%d unmatched=%d errors=%d",
		len(report.Launched), report.Matched, report.Existing, len(report.Unmatched), len(report.Errors))
	return 0
}

func openRestoreLog(p string) *os.File {
	if p == "" || p == "-" {
		return nil
	}
	dir := filepath.Dir(p)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil
	}
	return f
}

// restoreLockHeld reports whether another process (a session restore) holds
// the restore lockfile.
func restoreLockHeld() bool {
	return restoreLockHeldAt(restoreLockPath())
}

func restoreLockHeldAt(p string) bool {
	dir := filepath.Dir(p)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return false
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return true
		}
		return false
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

func acquireRestoreLock(p string) (func(), bool) {
	dir := filepath.Dir(p)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, false
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return func() {}, false
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true
}
