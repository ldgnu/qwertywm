package helper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"qwertywm/ipc"
)

const (
	defaultRestartTimeout    = 5 * time.Second
	maxRestartTimeout        = 30 * time.Second
	defaultRestartKillGrace  = 2 * time.Second
	defaultRestartHardGrace  = 1 * time.Second
	restartSocketWaitTimeout = 3 * time.Second
	restartConfigWaitTimeout = 3 * time.Second

	restartPollInterval       = 100 * time.Millisecond
	restartSocketPollInterval = 50 * time.Millisecond
	restartKillPollInterval   = 50 * time.Millisecond
	restartConfigPollInterval = 50 * time.Millisecond
)

const restartUsage = `usage: qwertywm-helper restart [--timeout 5s]

Reinicia el proceso qwertywm cargando el binario instalado y reaplica el
estado (ventanas, workspaces, layouts, floating/fullscreen y foco) sobre el
nuevo proceso. Las ventanas siguen vivas en river; no reinicia waybar ni el
helper daemon.

  --timeout <dur>   espera máxima para que reaparezcan las ventanas (default 5s)
  -h, --help        muestra esta ayuda
`

var errRestartHelp = errors.New("restart help")

// RestartOptions configure a restart run. The fields after Timeout are
// internal overrides for tests (empty values pick production defaults).
type RestartOptions struct {
	Timeout         time.Duration
	LockPath        string
	RestoreLockPath string
	LogPath         string
	SnapshotPath    string
	QwertywmLogPath string
	ConfigPath      string
	ConfigReadyPath string
}

// RestartDeps are the injectable side effects of the restart runner.
type RestartDeps struct {
	State             func(timeout time.Duration) (State, error)
	Command           func(timeout time.Duration, args ...string) error
	FindPIDs          func() ([]int, error)
	Alive             func(pid int) bool
	Signal            func(pid int, sig syscall.Signal) error
	Exe               func(pid int) (string, error)
	Binaries          func(oldExe string) []string
	Launch            func(binary, configPath, logPath string) (int, error)
	ConfigReadyExists func(path string) bool
	Notify            func(title, msg string)
	Now               func() time.Time
	Sleep             func(time.Duration)
	KillGrace         time.Duration
	Log               func(string)
	Out               io.Writer
	Err               io.Writer
}

// RestartReport summarizes a restart attempt.
type RestartReport struct {
	OK        bool
	OldPID    int
	NewPID    int
	Total     int
	Restored  int
	Unmatched int
	Errors    []string
	Duration  time.Duration
	Message   string
}

// DefaultRestartLogPath returns ~/.cache/qwertywm/restart.log
// (overridable with QWERTYWM_RESTART_LOG).
func DefaultRestartLogPath() string {
	if p := os.Getenv("QWERTYWM_RESTART_LOG"); p != "" {
		return p
	}
	return homePath(".cache/qwertywm/restart.log")
}

// DefaultQwertywmLogPath returns ~/.cache/qwertywm/qwertywm.log
// (overridable with QWERTYWM_LOG).
func DefaultQwertywmLogPath() string {
	if p := os.Getenv("QWERTYWM_LOG"); p != "" {
		return p
	}
	return homePath(".cache/qwertywm/qwertywm.log")
}

func restartLockPath() string {
	if p := os.Getenv("QWERTYWM_RESTART_LOCK"); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "qwertywm-restart.lock")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("qwertywm-restart-%d.lock", os.Getuid()))
}

func restartConfigPath() string {
	if p := os.Getenv("QWERTYWM_CONFIG"); p != "" {
		return p
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "qwertywm", "config")
	}
	return homePath(".config/qwertywm/config")
}

func parseRestartArgs(args []string) (RestartOptions, error) {
	opts := RestartOptions{Timeout: defaultRestartTimeout}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--timeout":
			if i+1 >= len(args) {
				return opts, errors.New("--timeout requiere un valor")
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
		case a == "-h" || a == "--help":
			return opts, errRestartHelp
		default:
			return opts, fmt.Errorf("argumento desconocido %q\n%s", a, restartUsage)
		}
	}
	if opts.Timeout <= 0 {
		return opts, fmt.Errorf("timeout debe ser positivo")
	}
	if opts.Timeout > maxRestartTimeout {
		opts.Timeout = maxRestartTimeout
	}
	return opts, nil
}

// RunRestart is the CLI entry point for "qwertywm-helper restart". It returns
// 0 on success, 1 when the restart failed or some windows could not be
// restored, and 2 for usage errors.
func RunRestart(args []string) int {
	opts, err := parseRestartArgs(args)
	if errors.Is(err, errRestartHelp) {
		fmt.Fprint(os.Stdout, restartUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "qwertywm-helper restart:", err)
		return 2
	}
	return runRestart(opts, RestartDeps{})
}

func defaultRestartDeps() RestartDeps {
	deps := RestartDeps{
		FindPIDs: func() ([]int, error) {
			return ScanQwertywmPIDs("/proc", os.Getuid(), restartSessionEnvFilter())
		},
		Alive:  procAlive,
		Signal: syscall.Kill,
		Exe:    ProcFSReader{}.Exe,
		Binaries: func(oldExe string) []string {
			return resolveQwertywmBinaries(oldExe, os.Getenv, exec.LookPath, isExecutable)
		},
		Launch: launchQwertywmDetached,
		ConfigReadyExists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		Notify:    notifySend,
		Now:       time.Now,
		Sleep:     time.Sleep,
		KillGrace: defaultRestartKillGrace,
		Out:       os.Stdout,
		Err:       os.Stderr,
	}
	ipcPath, ipcErr := DefaultIPCPath()
	var client *IPCClient
	if ipcErr == nil {
		client = NewIPCClient(ipcPath)
	}
	deps.State = func(timeout time.Duration) (State, error) {
		if client == nil {
			return State{}, ipcErr
		}
		out, err := client.CommandTimeout(timeout, "get", "state")
		if err != nil {
			return State{}, err
		}
		if strings.TrimSpace(out) == "" {
			return State{}, errors.New("respuesta vacía de get state")
		}
		return ParseState([]byte(out)), nil
	}
	deps.Command = func(timeout time.Duration, args ...string) error {
		if client == nil {
			return ipcErr
		}
		_, err := client.CommandTimeout(timeout, args...)
		return err
	}
	return deps
}

func mergeRestartDeps(o RestartDeps) RestartDeps {
	b := defaultRestartDeps()
	if o.State != nil {
		b.State = o.State
	}
	if o.Command != nil {
		b.Command = o.Command
	}
	if o.FindPIDs != nil {
		b.FindPIDs = o.FindPIDs
	}
	if o.Alive != nil {
		b.Alive = o.Alive
	}
	if o.Signal != nil {
		b.Signal = o.Signal
	}
	if o.Exe != nil {
		b.Exe = o.Exe
	}
	if o.Binaries != nil {
		b.Binaries = o.Binaries
	}
	if o.Launch != nil {
		b.Launch = o.Launch
	}
	if o.ConfigReadyExists != nil {
		b.ConfigReadyExists = o.ConfigReadyExists
	}
	if o.Notify != nil {
		b.Notify = o.Notify
	}
	if o.Now != nil {
		b.Now = o.Now
	}
	if o.Sleep != nil {
		b.Sleep = o.Sleep
	}
	if o.KillGrace > 0 {
		b.KillGrace = o.KillGrace
	}
	if o.Log != nil {
		b.Log = o.Log
	}
	if o.Out != nil {
		b.Out = o.Out
	}
	if o.Err != nil {
		b.Err = o.Err
	}
	return b
}

func FormatRestartSummary(r RestartReport) string {
	status := "restart ok"
	if !r.OK {
		status = "restart failed"
	}
	msg := fmt.Sprintf("%s: ventanas restauradas %d/%d en %dms",
		status, r.Restored, r.Total, r.Duration.Milliseconds())
	if r.Message != "" {
		msg += ": " + r.Message
	}
	return msg
}

func openRestartLog(p string) *os.File {
	if p == "" || p == "-" {
		return nil
	}
	dir := filepath.Dir(p)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil
		}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil
	}
	return f
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func runRestart(opts RestartOptions, deps RestartDeps) int {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultRestartTimeout
	}
	if opts.Timeout > maxRestartTimeout {
		opts.Timeout = maxRestartTimeout
	}
	if opts.LockPath == "" {
		opts.LockPath = restartLockPath()
	}
	if opts.RestoreLockPath == "" {
		opts.RestoreLockPath = restoreLockPath()
	}
	if opts.LogPath == "" {
		opts.LogPath = DefaultRestartLogPath()
	}
	if opts.SnapshotPath == "" {
		opts.SnapshotPath = DefaultRestartSnapshotPath()
	}
	if opts.QwertywmLogPath == "" {
		opts.QwertywmLogPath = DefaultQwertywmLogPath()
	}
	if opts.ConfigPath == "" {
		opts.ConfigPath = restartConfigPath()
	}
	if opts.ConfigReadyPath == "" {
		opts.ConfigReadyPath = ipc.ConfigReadyPath()
	}
	deps = mergeRestartDeps(deps)
	now := deps.Now
	sleep := deps.Sleep
	start := now()

	logFile := openRestartLog(opts.LogPath)
	if logFile != nil {
		defer logFile.Close()
	}
	logf := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if logFile != nil {
			fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("2006-01-02 15:04:05.000"), msg)
		}
		if deps.Log != nil {
			deps.Log(msg)
		}
	}

	report := RestartReport{}
	finish := func(ok bool, msg string) int {
		report.OK = ok
		report.Message = msg
		report.Duration = now().Sub(start)
		summary := FormatRestartSummary(report)
		if deps.Out != nil {
			fmt.Fprintln(deps.Out, summary)
		}
		logf("%s", summary)
		if !ok {
			if deps.Err != nil {
				fmt.Fprintln(deps.Err, "qwertywm-helper restart:", summary)
			}
			if deps.Notify != nil {
				deps.Notify("qwertywm restart", summary)
			}
		}
		if ok {
			return 0
		}
		return 1
	}

	// Serialize restarts and pause the daemon's session persistence (the
	// daemon defers saves while the restore lockfile is held).
	unlockRestart, ok := acquireRestoreLock(opts.LockPath)
	if !ok {
		logf("otro restart está en curso (lock %s); omitiendo", opts.LockPath)
		if deps.Out != nil {
			fmt.Fprintln(deps.Out, "restart skipped: otro restart en curso")
		}
		if deps.Err != nil {
			fmt.Fprintln(deps.Err, "qwertywm-helper restart: otro restart está en curso")
		}
		if deps.Notify != nil {
			deps.Notify("qwertywm restart", "otro restart está en curso")
		}
		return 0
	}
	defer unlockRestart()
	unlockRestore, ok := acquireRestoreLock(opts.RestoreLockPath)
	if !ok {
		return finish(false, "session restore en curso; reintentá cuando termine")
	}
	defer unlockRestore()

	stateTimeout := minDuration(2*time.Second, opts.Timeout)
	oldState, err := deps.State(stateTimeout)
	if err != nil {
		logf("no se pudo obtener el estado actual: %v", err)
		return finish(false, fmt.Sprintf("no se pudo obtener el estado de qwertywm: %v", err))
	}
	report.Total = len(oldState.Windows)

	snap := RestartSnapshot{
		Version: RestartSnapshotVersion,
		SavedAt: now().UTC().Format(time.RFC3339),
		State:   oldState,
	}
	if sock, serr := DefaultIPCPath(); serr == nil {
		snap.Socket = sock
	}
	if opts.SnapshotPath != "" && opts.SnapshotPath != "-" {
		if werr := WriteRestartSnapshot(opts.SnapshotPath, snap); werr != nil {
			logf("aviso: no se pudo guardar snapshot temporal %s: %v", opts.SnapshotPath, werr)
		} else {
			logf("snapshot temporal guardado en %s", opts.SnapshotPath)
		}
		defer os.Remove(opts.SnapshotPath)
	}

	pids, err := deps.FindPIDs()
	if err != nil {
		logf("error escaneando procesos qwertywm: %v", err)
		return finish(false, fmt.Sprintf("no se pudo buscar el proceso qwertywm: %v", err))
	}
	if len(pids) == 0 {
		logf("no se encontró proceso qwertywm de esta sesión")
		return finish(false, "no se encontró el proceso qwertywm de esta sesión")
	}
	report.OldPID = pids[0]
	oldExe := ""
	if deps.Exe != nil {
		if e, eerr := deps.Exe(pids[0]); eerr == nil {
			oldExe = cleanProcExe(e)
		}
	}

	// Resolve and validate executable candidates BEFORE killing the old WM.
	// If nothing is runnable, abort and leave the current WM alive.
	binaries := deps.Binaries(oldExe)
	if envBin := os.Getenv("QWERTYWM_BIN"); envBin != "" && !containsString(binaries, filepath.Clean(envBin)) {
		logf("aviso: QWERTYWM_BIN=%q no es ejecutable; se descarta", envBin)
	}
	if len(binaries) == 0 {
		logf("no hay binario qwertywm válido y ejecutable")
		return finish(false, "no hay binario qwertywm válido y ejecutable (revisá QWERTYWM_BIN, PATH u origen del WM actual)")
	}
	logf("candidatos qwertywm: %v", binaries)

	// Terminate the old WM (SIGTERM, then SIGKILL after the grace period).
	if err := terminatePIDs(pids, deps, now, sleep); err != nil {
		logf("no se pudo terminar qwertywm viejo: %v", err)
		return finish(false, fmt.Sprintf("no se pudo terminar qwertywm: %v", err))
	}
	logf("qwertywm viejo terminado (pid(s) %v)", pids)

	// Launch the new binary, waiting for its control socket. If a candidate
	// fails to start, exits, or never opens the socket, terminate that
	// attempt and try the next candidate (e.g. the old binary path) so the
	// session is not left without a WM or with a hung process.
	socketWait := minDuration(restartSocketWaitTimeout, opts.Timeout)
	var (
		newPID   int
		cur      State
		launched bool
		lastErr  error
	)
	removeConfigMarker := func() {
		if opts.ConfigReadyPath == "" || opts.ConfigReadyPath == "-" {
			return
		}
		if err := os.Remove(opts.ConfigReadyPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			logf("aviso: no se pudo borrar marker de config %s: %v", opts.ConfigReadyPath, err)
		}
	}
	for _, bin := range binaries {
		removeConfigMarker()
		pid, lerr := deps.Launch(bin, opts.ConfigPath, opts.QwertywmLogPath)
		if lerr != nil {
			lastErr = lerr
			logf("falló lanzar %s: %v", bin, lerr)
			continue
		}
		report.NewPID = pid
		logf("qwertywm lanzado: %s (pid %d)", bin, pid)
		waitDeadline := now().Add(socketWait)
		got := false
		var stateErr error
		for now().Before(waitDeadline) {
			rem := waitDeadline.Sub(now())
			callTimeout := minDuration(rem, 500*time.Millisecond)
			if callTimeout <= 0 {
				callTimeout = rem
			}
			st2, serr := deps.State(callTimeout)
			if serr == nil {
				cur = st2
				got = true
				break
			}
			stateErr = serr
			if !deps.Alive(pid) {
				logf("qwertywm nuevo (pid %d) terminó antes de abrir el socket: %v", pid, serr)
				break
			}
			remSleep := waitDeadline.Sub(now())
			if remSleep <= 0 {
				break
			}
			sleep(minDuration(restartSocketPollInterval, remSleep))
		}
		if got {
			newPID = pid
			launched = true
			break
		}
		if deps.Alive(pid) {
			logf("qwertywm nuevo (pid %d) no abrió el socket en %v; terminándolo y probando el siguiente candidato", pid, socketWait)
			if kerr := terminatePIDs([]int{pid}, deps, now, sleep); kerr != nil {
				logf("no se pudo terminar intento qwertywm (pid %d): %v", pid, kerr)
				return finish(false, fmt.Sprintf("un intento de qwertywm (pid %d) no terminó: %v", pid, kerr))
			}
			lastErr = fmt.Errorf("el socket no respondió en %v: %v", socketWait, stateErr)
		} else {
			lastErr = fmt.Errorf("terminó antes de abrir el socket: %v", stateErr)
		}
	}
	if !launched {
		msg := "no se pudo iniciar qwertywm"
		if lastErr != nil {
			msg = fmt.Sprintf("no se pudo iniciar qwertywm: %v", lastErr)
		}
		return finish(false, msg)
	}
	report.NewPID = newPID

	// Wait for the new qwertywm to finish sourcing its config before
	// touching workspaces/layouts. The config runs asynchronously and can
	// otherwise overwrite restored layouts (e.g. set default-layout).
	if opts.ConfigReadyPath != "" && opts.ConfigReadyPath != "-" {
		configWait := minDuration(restartConfigWaitTimeout, opts.Timeout)
		configDeadline := now().Add(configWait)
		ready := deps.ConfigReadyExists(opts.ConfigReadyPath)
		for !ready {
			if !now().Before(configDeadline) {
				logf("aviso: marker de config %s no apareció en %v; se continúa con el restore", opts.ConfigReadyPath, configWait)
				break
			}
			rem := configDeadline.Sub(now())
			if rem <= 0 {
				break
			}
			sleep(minDuration(restartConfigPollInterval, rem))
			ready = deps.ConfigReadyExists(opts.ConfigReadyPath)
		}
		if ready {
			logf("config aplicada (marker %s)", opts.ConfigReadyPath)
		}
	}

	// Wait (bounded) for the fresh WM to report all old windows. River
	// re-sends these existing windows, with new ids but the same identifier.
	windowDeadline := now().Add(opts.Timeout)
	for !RestartReady(oldState, cur) {
		if !now().Before(windowDeadline) {
			break
		}
		rem := windowDeadline.Sub(now())
		if rem <= 0 {
			break
		}
		sleep(minDuration(restartPollInterval, rem))
		if !now().Before(windowDeadline) {
			break
		}
		rem = windowDeadline.Sub(now())
		callTimeout := minDuration(rem, 500*time.Millisecond)
		if callTimeout <= 0 {
			callTimeout = rem
		}
		st2, serr := deps.State(callTimeout)
		if serr != nil {
			logf("poll get state durante espera de ventanas: %v", serr)
			continue
		}
		cur = st2
	}

	plan := PlanRestart(oldState, cur)
	for _, line := range plan.Log {
		logf("plan: %s", line)
	}
	report.Unmatched = len(plan.Unmatched)

	const cmdTimeout = 2 * time.Second
	for _, args := range plan.WorkspaceCmds {
		if err := deps.Command(cmdTimeout, args...); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("comando %v: %v", args, err))
			logf("error: comando %v: %v", args, err)
		}
	}
	for _, wc := range plan.WindowCmds {
		if err := deps.Command(cmdTimeout, wc.Args...); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("comando %v: %v", wc.Args, err))
			logf("error: comando %v: %v", wc.Args, err)
			continue
		}
		report.Restored++
	}
	if len(plan.FocusArgs) > 0 {
		if err := deps.Command(cmdTimeout, plan.FocusArgs...); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("comando %v: %v", plan.FocusArgs, err))
			logf("error: comando %v: %v", plan.FocusArgs, err)
		}
	}

	okRestart := len(plan.Unmatched) == 0 && len(report.Errors) == 0 && report.Restored == report.Total
	msg := ""
	if !okRestart {
		var parts []string
		if len(plan.Unmatched) > 0 {
			parts = append(parts, fmt.Sprintf("no reaparecieron %d ventana(s)", len(plan.Unmatched)))
		}
		if len(report.Errors) > 0 {
			parts = append(parts, fmt.Sprintf("%d error(es) al reaplicar", len(report.Errors)))
		}
		if len(parts) == 0 {
			parts = append(parts, fmt.Sprintf("restauradas %d de %d ventanas", report.Restored, report.Total))
		}
		msg = strings.Join(parts, "; ")
	}
	return finish(okRestart, msg)
}

func waitPIDsDead(pids []int, alive func(int) bool, now func() time.Time, sleep func(time.Duration), grace time.Duration) bool {
	if len(pids) == 0 {
		return true
	}
	deadline := now().Add(grace)
	for {
		if len(alivePIDs(pids, alive)) == 0 {
			return true
		}
		if !now().Before(deadline) {
			return false
		}
		sleep(restartKillPollInterval)
	}
}

// terminatePIDs sends SIGTERM, waits the configured grace period, then
// SIGKILLs survivors and waits a short hard grace. It returns an error if any
// pid is still alive afterwards, so callers never proceed while a failed old
// WM or candidate process is hanging around.
func terminatePIDs(pids []int, deps RestartDeps, now func() time.Time, sleep func(time.Duration)) error {
	live := alivePIDs(pids, deps.Alive)
	if len(live) == 0 {
		return nil
	}
	for _, pid := range live {
		if err := deps.Signal(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("SIGTERM a pid %d: %v", pid, err)
		}
	}
	if waitPIDsDead(live, deps.Alive, now, sleep, deps.KillGrace) {
		return nil
	}
	for _, pid := range alivePIDs(live, deps.Alive) {
		if err := deps.Signal(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("SIGKILL a pid %d: %v", pid, err)
		}
	}
	if waitPIDsDead(live, deps.Alive, now, sleep, defaultRestartHardGrace) {
		return nil
	}
	return fmt.Errorf("pid(s) %v siguen vivos tras SIGKILL", alivePIDs(live, deps.Alive))
}

func alivePIDs(pids []int, alive func(int) bool) []int {
	var out []int
	for _, p := range pids {
		if alive(p) {
			out = append(out, p)
		}
	}
	return out
}

func resolveQwertywmBinaries(oldExe string, getenv func(string) string, lookPath func(string) (string, error), isExec func(string) bool) []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if !isExec(p) {
			return
		}
		for _, x := range out {
			if x == p {
				return
			}
		}
		out = append(out, p)
	}
	// Explicit override first, validated as executable.
	if p := getenv("QWERTYWM_BIN"); p != "" {
		add(p)
	}
	// Prefer the binary resolved from PATH (where the user installed the new
	// qwertywm), then the current WM's executable path, and only then the
	// conventional /usr/local/bin fallback.
	if p, err := lookPath("qwertywm"); err == nil {
		add(p)
	}
	if oldExe != "" {
		add(cleanProcExe(oldExe))
	}
	add("/usr/local/bin/qwertywm")
	return out
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	return fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

func restartQwertywmArgv(binary, configPath string) []string {
	argv := []string{binary}
	if configPath != "" {
		argv = append(argv, "-config", configPath)
	}
	return argv
}

func launchQwertywmDetached(binary, configPath, logPath string) (int, error) {
	if binary == "" {
		return 0, errors.New("binario vacío")
	}
	argv := restartQwertywmArgv(binary, configPath)
	var logFile *os.File
	if logPath != "" && logPath != "-" {
		if dir := filepath.Dir(logPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return 0, err
			}
		}
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, err
		}
		logFile = f
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = os.Environ()
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	cmd.SysProcAttr = detachedSysProcAttr()
	err := cmd.Start()
	if logFile != nil {
		_ = logFile.Close()
	}
	if err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	go func() {
		_ = cmd.Wait()
	}()
	return pid, nil
}

func notifySend(title, msg string) {
	path, err := exec.LookPath("notify-send")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, path, "-a", "qwertywm", title, msg).Run()
}
