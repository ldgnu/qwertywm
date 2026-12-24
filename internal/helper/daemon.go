package helper

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"qwertywm/ipc"
)

// HelperSocketPath returns the local control socket for the helper daemon.
// QWERTYWM_HELPER_SOCK overrides it (used by tests).
func HelperSocketPath() string {
	if p := os.Getenv("QWERTYWM_HELPER_SOCK"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	return filepath.Join(dir, "qwertywm-helper.sock")
}

// SwayIPCSocketPath returns the i3-ipc socket exposed to waybar.
func SwayIPCSocketPath() string {
	if p := os.Getenv("QWERTYWM_SWAYIPC_SOCK"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	return filepath.Join(dir, "qwertywm-swayipc.sock")
}

// DefaultHotplugLogPath returns ~/.cache/qwertywm/hotplug.log.
func DefaultHotplugLogPath() string {
	return homePath(".cache/qwertywm/hotplug.log")
}

// DaemonConfig configures a Daemon. Zero values pick production defaults.
type DaemonConfig struct {
	HelperSock    string
	SwayIPCSock   string
	IPCPath       string
	Command       func(args ...string) (string, error)
	MonitorsApply func() error
	// WallpaperRestore is called after a real hotplug (added output) to
	// reapply wallpapers. nil disables it.
	WallpaperRestore  func() error
	HotplugDelay      time.Duration // <0 disables the post-apply delay
	HotplugLogPath    string        // "-" disables logging
	SubscribeRetryMin time.Duration
	SubscribeRetryMax time.Duration
	// Session persistence (opt-in via the session-restore setting).
	SessionFile     string
	Proc            ProcReader
	SessionDebounce time.Duration
	SessionMaxWait  time.Duration
	LaunchMapPath   string
	// SessionWriteFile overrides WriteSession (tests inject delays/failures).
	SessionWriteFile func(path string, s Session) error
}

// Daemon is the single helper process: one subscribe connection to
// qwertywm, the local JSON control socket, the i3-ipc server, and the
// hotplug watcher.
type Daemon struct {
	cfg     DaemonConfig
	ipcPath string
	command func(args ...string) (string, error)

	stateMu  sync.RWMutex
	rawState []byte
	parsed   State
	hasState bool

	helperListener net.Listener
	helperHub      *helperHub
	helperConnsMu  sync.Mutex
	helperConns    map[net.Conn]struct{}

	i3 *I3Server

	hotplugMu          sync.Mutex
	hotplugKnown       map[string]bool
	hotplugPrevFocused string

	subMu   sync.Mutex
	subConn net.Conn

	sessionMu              sync.Mutex
	sessionTimer           *time.Timer
	sessionDirty           bool
	sessionFirstDirty      time.Time
	sessionLastFingerprint string
	sessionClosed          bool
	sessionSeq             uint64
	sessionProc            ProcReader
	sessionLaunchMap       *LaunchMap
	sessionSaveMu          sync.Mutex

	defaultClient *IPCClient
	logMu         sync.Mutex
	done          chan struct{}
	closeOnce     sync.Once
}

// NewDaemon builds a daemon with defaults filled in.
func NewDaemon(cfg DaemonConfig) *Daemon {
	if cfg.HelperSock == "" {
		cfg.HelperSock = HelperSocketPath()
	}
	if cfg.SwayIPCSock == "" {
		cfg.SwayIPCSock = SwayIPCSocketPath()
	}
	if cfg.HotplugDelay == 0 {
		cfg.HotplugDelay = 500 * time.Millisecond
	}
	if cfg.HotplugLogPath == "" {
		cfg.HotplugLogPath = DefaultHotplugLogPath()
	}
	if cfg.SubscribeRetryMin <= 0 {
		cfg.SubscribeRetryMin = 200 * time.Millisecond
	}
	if cfg.SubscribeRetryMax <= 0 {
		cfg.SubscribeRetryMax = 2 * time.Second
	}
	if cfg.SubscribeRetryMax < cfg.SubscribeRetryMin {
		cfg.SubscribeRetryMax = cfg.SubscribeRetryMin
	}
	if cfg.MonitorsApply == nil {
		cfg.MonitorsApply = func() error {
			DefaultMonitorsEngine().Apply()
			return nil
		}
	}
	if cfg.SessionFile == "" {
		cfg.SessionFile = DefaultSessionPath()
	}
	if cfg.SessionDebounce == 0 {
		cfg.SessionDebounce = 1500 * time.Millisecond
	}
	if cfg.SessionMaxWait <= 0 {
		cfg.SessionMaxWait = 5 * time.Second
	}
	if cfg.Proc == nil {
		cfg.Proc = ProcFSReader{}
	}
	if cfg.LaunchMapPath == "" {
		cfg.LaunchMapPath = DefaultLaunchMapPath()
	}
	proc := cfg.Proc
	if _, ok := proc.(*ProcCache); !ok {
		proc = NewProcCache(proc)
	}
	lm, _ := LoadLaunchMap(cfg.LaunchMapPath)
	if lm == nil {
		lm = DefaultLaunchMap()
	}
	return &Daemon{
		cfg:              cfg,
		done:             make(chan struct{}),
		helperHub:        newHelperHub(),
		helperConns:      make(map[net.Conn]struct{}),
		sessionProc:      proc,
		sessionLaunchMap: lm,
	}
}

// Start binds the helper and i3-ipc sockets and starts the background
// goroutines.
func (d *Daemon) Start() error {
	ipcPath := d.cfg.IPCPath
	if ipcPath == "" {
		if p, err := DefaultIPCPath(); err == nil {
			ipcPath = p
		}
	}
	d.ipcPath = ipcPath

	if d.cfg.Command != nil {
		d.command = d.cfg.Command
	} else {
		client := NewIPCClient(ipcPath)
		d.defaultClient = client
		d.command = func(args ...string) (string, error) {
			if ipcPath == "" {
				return "", errors.New("qwertywm control socket path unavailable")
			}
			return client.Command(args...)
		}
	}

	l, err := listenUnixFresh(d.cfg.HelperSock)
	if err != nil {
		return fmt.Errorf("helper socket %s: %w", d.cfg.HelperSock, err)
	}
	d.helperListener = l

	d.i3 = NewI3Server(d.cfg.SwayIPCSock, func() *State {
		st, ok := d.currentState()
		if !ok {
			return nil
		}
		return &st
	}, d.runI3WS)
	if err := d.i3.Start(); err != nil {
		l.Close()
		os.Remove(d.cfg.HelperSock)
		d.helperListener = nil
		return err
	}

	go d.acceptHelper(l)
	if ipcPath != "" {
		go d.subscribeLoop()
	}
	return nil
}

// Close stops listeners/sockets and active connections, flushing any
// pending session save first.
func (d *Daemon) Close() error {
	d.closeOnce.Do(func() {
		close(d.done)
		d.closeSession()
		if d.helperListener != nil {
			_ = d.helperListener.Close()
			_ = os.Remove(d.cfg.HelperSock)
		}
		if d.i3 != nil {
			_ = d.i3.Close()
		}
		d.helperConnsMu.Lock()
		for conn := range d.helperConns {
			_ = conn.Close()
		}
		d.helperConnsMu.Unlock()
		d.subMu.Lock()
		if d.subConn != nil {
			_ = d.subConn.Close()
		}
		d.subMu.Unlock()
		if d.defaultClient != nil {
			_ = d.defaultClient.Close()
		}
	})
	return nil
}

// ---------------------------------------------------------------------------
// State cache and notifications
// ---------------------------------------------------------------------------

func compactJSONBytes(raw []byte) []byte {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err == nil {
		return buf.Bytes()
	}
	return append([]byte(nil), raw...)
}

func stateReplyLine(raw []byte) []byte {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return []byte("{\"ok\":true,\"state\":null}\n")
	}
	line := make([]byte, 0, len(raw)+32)
	line = append(line, `{"ok":true,"state":`...)
	line = append(line, raw...)
	line = append(line, '}', '\n')
	return line
}

func (d *Daemon) currentState() (State, bool) {
	d.stateMu.RLock()
	defer d.stateMu.RUnlock()
	if !d.hasState {
		return State{}, false
	}
	return d.parsed, true
}

func (d *Daemon) currentStateReply() helperStateResp {
	d.stateMu.RLock()
	defer d.stateMu.RUnlock()
	if !d.hasState || len(d.rawState) == 0 {
		return helperStateResp{OK: true, State: nil}
	}
	raw := append([]byte(nil), d.rawState...)
	return helperStateResp{OK: true, State: json.RawMessage(raw)}
}

// applyState updates the cached state, notifies helper/i3 subscribers, and
// feeds the hotplug watcher. It is called by the subscribe loop and tests.
func (d *Daemon) applyState(raw []byte) {
	raw = compactJSONBytes(raw)
	st := ParseState(raw)
	d.stateMu.Lock()
	d.rawState = raw
	d.parsed = st
	d.hasState = true
	line := stateReplyLine(raw)
	d.helperHub.Publish(line)
	d.stateMu.Unlock()

	if d.i3 != nil {
		d.i3.BroadcastStateChange()
	}
	d.noteSessionState(st)
	d.updateHotplug(st)
}

func (d *Daemon) subscribeLoop() {
	backoff := d.cfg.SubscribeRetryMin
	for {
		select {
		case <-d.done:
			return
		default:
		}
		connected := d.runSubscribeOnce()
		if connected {
			backoff = d.cfg.SubscribeRetryMin
		}
		timer := time.NewTimer(backoff)
		select {
		case <-d.done:
			timer.Stop()
			return
		case <-timer.C:
		}
		if !connected {
			backoff *= 2
			if backoff > d.cfg.SubscribeRetryMax {
				backoff = d.cfg.SubscribeRetryMax
			}
		}
	}
}

func (d *Daemon) runSubscribeOnce() bool {
	if d.ipcPath == "" {
		return false
	}
	conn, err := net.DialTimeout("unix", d.ipcPath, 500*time.Millisecond)
	if err != nil {
		return false
	}
	d.subMu.Lock()
	select {
	case <-d.done:
		d.subMu.Unlock()
		conn.Close()
		return false
	default:
	}
	d.subConn = conn
	d.subMu.Unlock()
	defer func() {
		d.subMu.Lock()
		if d.subConn == conn {
			d.subConn = nil
		}
		d.subMu.Unlock()
		conn.Close()
	}()

	req, err := json.Marshal(ipc.Request{Subscribe: true})
	if err != nil {
		return false
	}
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return false
	}
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var ev struct {
				Event string          `json:"event"`
				State json.RawMessage `json:"state"`
			}
			if json.Unmarshal(line, &ev) == nil && ev.Event == "state" &&
				len(ev.State) > 0 && string(ev.State) != "null" {
				d.applyState(ev.State)
			}
		}
		if err != nil {
			return true
		}
	}
}

// ---------------------------------------------------------------------------
// Hotplug watcher
// ---------------------------------------------------------------------------

func (d *Daemon) logHotplug(msg string) {
	path := d.cfg.HotplugLogPath
	if path == "" || path == "-" {
		return
	}
	d.logMu.Lock()
	defer d.logMu.Unlock()
	if mainDir := filepath.Dir(path); mainDir != "" && mainDir != "." {
		if err := os.MkdirAll(mainDir, 0o700); err != nil {
			return
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
	_ = f.Close()
}

func (d *Daemon) updateHotplug(st State) {
	d.hotplugMu.Lock()
	res := HotplugStep(st, d.hotplugKnown, d.hotplugPrevFocused)
	d.hotplugKnown = res.Known
	d.hotplugPrevFocused = res.PrevFocused
	d.hotplugMu.Unlock()
	if !res.Trigger {
		return
	}
	select {
	case <-d.done:
		return
	default:
	}
	go d.runHotplug(res)
}

func (d *Daemon) runHotplug(res HotplugResult) {
	select {
	case <-d.done:
		return
	default:
	}
	d.logHotplug(FormatHotplugLogLine(res.Added, res.Removed))
	if d.cfg.MonitorsApply != nil {
		if err := d.cfg.MonitorsApply(); err != nil {
			d.logHotplug(fmt.Sprintf("qwerty-monitors apply falló: %v", err))
		}
	}
	if d.cfg.HotplugDelay > 0 {
		timer := time.NewTimer(d.cfg.HotplugDelay)
		select {
		case <-timer.C:
		case <-d.done:
			timer.Stop()
			return
		}
	}
	b := daemonWSBackend{d: d}
	for _, v := range res.Views {
		n, err := strconv.Atoi(v.WS)
		if err != nil {
			continue
		}
		_ = WSView(b, n, nil)
	}
	if res.Restore != "" {
		_, _ = d.command("focus-output", res.Restore)
		d.logHotplug("restore focus=" + res.Restore)
	}
	if d.cfg.WallpaperRestore != nil {
		if err := d.cfg.WallpaperRestore(); err != nil {
			d.logHotplug(fmt.Sprintf("wallpaper restore falló: %v", err))
		} else {
			d.logHotplug("wallpaper restore")
		}
	}
}

// ---------------------------------------------------------------------------
// Workspace routing backend for the daemon
// ---------------------------------------------------------------------------

type daemonWSBackend struct{ d *Daemon }

func (b daemonWSBackend) Outputs() ([]Output, error) {
	out, err := b.d.command("get", "outputs")
	if err == nil {
		if outs, perr := ParseOutputs([]byte(out)); perr == nil {
			return outs, nil
		}
	}
	if st, ok := b.d.currentState(); ok {
		return append([]Output(nil), st.Outputs...), nil
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("invalid outputs response")
}

func (b daemonWSBackend) Run(args ...string) error {
	_, err := b.d.command(args...)
	return err
}

func (d *Daemon) runI3WS(action, target string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(target))
	if err != nil || n < 1 || n > 20 {
		return false
	}
	b := daemonWSBackend{d: d}
	switch action {
	case "view":
		return WSView(b, n, nil) == nil
	case "send":
		return WSSend(b, n) == nil
	default:
		return false
	}
}

// ---------------------------------------------------------------------------
// Local helper control socket
// ---------------------------------------------------------------------------

// HelperRequest is a JSON line accepted on the helper control socket.
type HelperRequest struct {
	Op        string `json:"op"`
	Name      string `json:"name,omitempty"`
	Action    string `json:"action,omitempty"`
	N         int    `json:"n,omitempty"`
	Dir       string `json:"dir,omitempty"`
	Direction string `json:"direction,omitempty"`
	Arg       string `json:"arg,omitempty"`
}

type helperOKResp struct {
	OK bool `json:"ok"`
}

type helperErrorResp struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type helperStateResp struct {
	OK    bool            `json:"ok"`
	State json.RawMessage `json:"state"`
}

type helperPointerResp struct {
	OK      bool `json:"ok"`
	Focused bool `json:"focused"`
}

type helperCycleResp struct {
	OK   bool   `json:"ok"`
	Next string `json:"next,omitempty"`
}

func (d *Daemon) acceptHelper(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		d.helperConnsMu.Lock()
		select {
		case <-d.done:
			d.helperConnsMu.Unlock()
			conn.Close()
			return
		default:
		}
		d.helperConns[conn] = struct{}{}
		d.helperConnsMu.Unlock()
		go func(c net.Conn) {
			defer func() {
				d.helperConnsMu.Lock()
				delete(d.helperConns, c)
				d.helperConnsMu.Unlock()
				_ = c.Close()
			}()
			d.serveHelperConn(c)
		}(conn)
	}
}

func writeJSONLine(conn net.Conn, v any) error {
	b := []byte(MarshalNoEscape(v))
	b = append(b, '\n')
	_, err := conn.Write(b)
	return err
}

func (d *Daemon) serveHelperConn(conn net.Conn) {
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var req HelperRequest
			if uerr := json.Unmarshal(trimmed, &req); uerr != nil {
				_ = writeJSONLine(conn, helperErrorResp{OK: false, Error: "invalid request: " + uerr.Error()})
			} else if req.Op == "subscribe" {
				d.serveHelperSubscribe(conn, r)
				return
			} else {
				if werr := writeJSONLine(conn, d.handleHelperRequest(req)); werr != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (d *Daemon) serveHelperSubscribe(conn net.Conn, r *bufio.Reader) {
	sub, initial := d.subscribeAndSnapshot()
	defer d.helperHub.Unsubscribe(sub)
	if _, err := conn.Write(initial); err != nil {
		return
	}
	gone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, r)
		close(gone)
	}()
	for {
		select {
		case line := <-sub.ch:
			if _, err := conn.Write(line); err != nil {
				return
			}
		case <-gone:
			return
		case <-d.done:
			return
		}
	}
}

func (d *Daemon) subscribeAndSnapshot() (*helperSub, []byte) {
	d.stateMu.RLock()
	defer d.stateMu.RUnlock()
	var initial []byte
	if d.hasState && len(d.rawState) > 0 {
		initial = stateReplyLine(d.rawState)
	} else {
		initial = stateReplyLine(nil)
	}
	sub := d.helperHub.Subscribe()
	return sub, initial
}

func (d *Daemon) handleHelperRequest(req HelperRequest) any {
	switch req.Op {
	case "state":
		return d.currentStateReply()
	case "session":
		return d.handleSession(req)
	case "pointer-focus":
		return d.handlePointerFocus(req.Name)
	case "cycle-layout":
		return d.handleCycleLayout()
	case "ws":
		return d.handleWS(req)
	default:
		return helperErrorResp{OK: false, Error: "unknown op"}
	}
}

func (d *Daemon) handlePointerFocus(name string) any {
	st, ok := d.currentState()
	if !ok || !st.Settings.FocusFollowsCursor || name == "" {
		return helperPointerResp{OK: true, Focused: false}
	}
	if _, err := d.command("focus-output", name); err != nil {
		return helperPointerResp{OK: true, Focused: false}
	}
	return helperPointerResp{OK: true, Focused: true}
}

func (d *Daemon) handleCycleLayout() any {
	current := ""
	if st, ok := d.currentState(); ok {
		current = CurrentLayout(st)
	}
	next := NextLayout(current)
	if _, err := d.command("layout", next); err != nil {
		return helperErrorResp{OK: false, Error: err.Error()}
	}
	return helperCycleResp{OK: true, Next: next}
}

func (d *Daemon) handleWS(req HelperRequest) any {
	b := daemonWSBackend{d: d}
	var err error
	switch req.Action {
	case "view":
		if req.N < 1 || req.N > 20 {
			return helperErrorResp{OK: false, Error: "usage: workspace number out of range (1-20)"}
		}
		err = WSView(b, req.N, nil)
	case "send":
		if req.N < 1 || req.N > 20 {
			return helperErrorResp{OK: false, Error: "usage: workspace number out of range (1-20)"}
		}
		err = WSSend(b, req.N)
	case "move":
		if req.N < 1 || req.N > 20 {
			return helperErrorResp{OK: false, Error: "usage: workspace number out of range (1-20)"}
		}
		if _, oerr := b.Outputs(); oerr != nil {
			err = oerr
		} else {
			err = WSMove(b, req.N)
		}
	case "cycle", "cycle-next", "cycle-prev", "next", "prev":
		dir := req.Dir
		if req.Direction != "" {
			dir = req.Direction
		}
		if req.Arg != "" {
			dir = req.Arg
		}
		if dir == "" {
			switch req.Action {
			case "cycle-prev", "prev":
				dir = "prev"
			case "cycle-next", "next":
				dir = "next"
			default:
				if req.N < 0 {
					dir = "prev"
				} else {
					dir = "next"
				}
			}
		}
		if dir != "next" && dir != "prev" {
			return helperErrorResp{OK: false, Error: "usage: cycle next|prev"}
		}
		outs, oerr := b.Outputs()
		if oerr != nil {
			err = oerr
		} else {
			err = WSCycle(b, dir, outs)
		}
	default:
		return helperErrorResp{OK: false, Error: "usage: ws action view|send|move|cycle"}
	}
	if err != nil {
		if errors.Is(err, ErrUsage) {
			return helperErrorResp{OK: false, Error: "usage"}
		}
		return helperErrorResp{OK: false, Error: err.Error()}
	}
	return helperOKResp{OK: true}
}

// ---------------------------------------------------------------------------
// Helper subscriber hub
// ---------------------------------------------------------------------------

type helperSub struct {
	ch chan []byte
}

func (s *helperSub) set(line []byte) {
	select {
	case <-s.ch:
	default:
	}
	select {
	case s.ch <- line:
	default:
	}
}

type helperHub struct {
	mu   sync.Mutex
	subs map[*helperSub]struct{}
}

func newHelperHub() *helperHub {
	return &helperHub{subs: make(map[*helperSub]struct{})}
}

func (h *helperHub) Subscribe() *helperSub {
	s := &helperSub{ch: make(chan []byte, 1)}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s
}

func (h *helperHub) Unsubscribe(s *helperSub) {
	h.mu.Lock()
	delete(h.subs, s)
	h.mu.Unlock()
}

func (h *helperHub) Publish(line []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		s.set(line)
	}
}
