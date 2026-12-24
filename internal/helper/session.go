package helper

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Session schema version and hard limits (anti-abuse / corruption).
const (
	SessionVersion = 1

	MaxSessionFileBytes = 1 << 20 // 1 MiB
	MaxSessionWindows   = 64
	MaxSessionLaunches  = 64
	MaxSessionArgv      = 64
	MaxSessionArgLen    = 4096
	MaxSessionCwdLen    = 4096
	MaxSessionAppIDLen  = 256
	MaxSessionTitleLen  = 1024
	MaxSessionWsLen     = 128
	MaxSessionOutputLen = 128
	MaxSessionIdentLen  = 64
)

// Session is the persisted session snapshot (version 1).
type Session struct {
	Version       int                `json:"version"`
	SavedAt       string             `json:"saved_at,omitempty"`
	UID           int                `json:"uid,omitempty"`
	Hostname      string             `json:"hostname,omitempty"`
	Mode          string             `json:"mode,omitempty"`
	FocusedOutput string             `json:"focused_output,omitempty"`
	Outputs       []SessionOutput    `json:"outputs,omitempty"`
	Workspaces    []SessionWorkspace `json:"workspaces,omitempty"`
	Launches      []Launch           `json:"launches,omitempty"`
	Windows       []SessionWindow    `json:"windows,omitempty"`
}

type SessionOutput struct {
	Name      string `json:"name"`
	Workspace string `json:"workspace,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
}

type SessionWorkspace struct {
	Name    string       `json:"name"`
	Output  string       `json:"output,omitempty"`
	Visible bool         `json:"visible,omitempty"`
	Layout  string       `json:"layout,omitempty"`
	Params  LayoutParams `json:"params,omitempty"`
}

type Launch struct {
	ID          int      `json:"id"`
	Argv        []string `json:"argv"`
	Cwd         string   `json:"cwd,omitempty"`
	Exe         string   `json:"exe,omitempty"`
	PID         int      `json:"pid,omitempty"`
	StartTime   uint64   `json:"starttime,omitempty"`
	AppID       string   `json:"app_id,omitempty"`
	WindowCount int      `json:"window_count,omitempty"`
}

type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type SessionWindow struct {
	Order      int    `json:"order"`
	AppID      string `json:"app_id"`
	Title      string `json:"title,omitempty"`
	Workspace  string `json:"workspace,omitempty"`
	Output     string `json:"output,omitempty"`
	Floating   bool   `json:"floating,omitempty"`
	Fullscreen bool   `json:"fullscreen,omitempty"`
	Rect       *Rect  `json:"rect,omitempty"`
	Focused    bool   `json:"focused,omitempty"`
	LaunchID   int    `json:"launch_id"`
	PID        int    `json:"pid,omitempty"`
	Identifier string `json:"identifier,omitempty"`
	// Per-window rule properties that must survive a session restore.
	Sticky               bool    `json:"sticky,omitempty"`
	Scratchpad           string  `json:"scratchpad,omitempty"`
	Decoration           string  `json:"decoration,omitempty"`
	BorderWidth          *int32  `json:"border_width,omitempty"`
	BorderColorFocused   *uint32 `json:"border_color_focused,omitempty"`
	BorderColorUnfocused *uint32 `json:"border_color_unfocused,omitempty"`
	BorderColorUrgent    *uint32 `json:"border_color_urgent,omitempty"`
}

// LaunchMap is the user-provided fallback map for apps whose argv cannot be
// recovered from /proc (config/qwertywm/session-apps.json).
type LaunchMap struct {
	Apps map[string][]string `json:"apps"`
	Deny []string            `json:"deny"`
}

// DefaultDeny lists processes/apps that are never captured or restored.
var DefaultDeny = []string{
	"swaylock",
	"XWayland",
	"gcr-prompter",
	"mako",
	"qwertywm",
	"qwertywm-helper",
	"river",
}

// DefaultLaunchMap returns an empty app map with the built-in deny list.
func DefaultLaunchMap() *LaunchMap {
	return &LaunchMap{
		Apps: map[string][]string{},
		Deny: append([]string(nil), DefaultDeny...),
	}
}

// LoadLaunchMap reads session-apps.json. A missing file yields the built-in
// defaults without error. Built-in deny entries are always included.
func LoadLaunchMap(p string) (*LaunchMap, error) {
	lm := DefaultLaunchMap()
	if p == "" {
		return lm, nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return lm, nil
		}
		return lm, err
	}
	if len(data) > MaxSessionFileBytes {
		return lm, fmt.Errorf("launch map too large")
	}
	var raw LaunchMap
	if err := json.Unmarshal(data, &raw); err != nil {
		return lm, fmt.Errorf("invalid launch map: %w", err)
	}
	for app, argv := range raw.Apps {
		if !validPlainString(app, MaxSessionAppIDLen) || !validArgv(argv) {
			continue
		}
		lm.Apps[app] = append([]string(nil), argv...)
	}
	for _, d := range raw.Deny {
		if validPlainString(d, MaxSessionAppIDLen) && !containsString(lm.Deny, d) {
			lm.Deny = append(lm.Deny, d)
		}
	}
	return lm, nil
}

// DefaultSessionPath returns $QWERTYWM_SESSION_FILE or
// $XDG_STATE_HOME/qwertywm/session.json (default ~/.local/state/...).
func DefaultSessionPath() string {
	if p := os.Getenv("QWERTYWM_SESSION_FILE"); p != "" {
		return p
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			home = os.Getenv("HOME")
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "qwertywm", "session.json")
}

// DefaultLaunchMapPath returns $XDG_CONFIG_HOME/qwertywm/session-apps.json.
func DefaultLaunchMapPath() string {
	return filepath.Join(configHome(), "qwertywm", "session-apps.json")
}

// NoRestorePath returns the path of the NO_RESTORE sentinel file.
func NoRestorePath() string {
	return filepath.Join(configHome(), "qwertywm", "NO_RESTORE")
}

func configHome() string {
	if base := os.Getenv("XDG_CONFIG_HOME"); base != "" {
		return base
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".config")
}

// NoRestoreRequested reports whether restore is disabled by file/env.
func NoRestoreRequested() bool {
	if v := strings.TrimSpace(os.Getenv("QWERTYWM_NO_RESTORE")); v != "" && v != "0" && v != "false" {
		return true
	}
	if _, err := os.Lstat(NoRestorePath()); err == nil {
		return true
	}
	return false
}

// SessionOptions configures BuildSession.
type SessionOptions struct {
	Now       time.Time
	UID       int
	Hostname  string
	Home      string
	SelfPID   int
	LaunchMap *LaunchMap
	Log       func(string)
}

// BuildSession captures the persistable session from a qwertywm snapshot.
// Pure except for ProcReader and option defaults; no file writes.
func BuildSession(st State, proc ProcReader, opts SessionOptions) Session {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.UID == 0 {
		opts.UID = os.Getuid()
	}
	if opts.Hostname == "" {
		opts.Hostname, _ = os.Hostname()
	}
	if opts.Home == "" {
		opts.Home, _ = os.UserHomeDir()
	}
	if opts.SelfPID == 0 {
		opts.SelfPID = os.Getpid()
	}
	if opts.LaunchMap == nil {
		opts.LaunchMap = DefaultLaunchMap()
	}
	logf := opts.Log
	if logf == nil {
		logf = func(string) {}
	}
	if proc == nil {
		proc = ProcFSReader{}
	}

	s := Session{
		Version:       SessionVersion,
		SavedAt:       opts.Now.UTC().Format(time.RFC3339),
		UID:           opts.UID,
		Hostname:      opts.Hostname,
		Mode:          st.Mode,
		FocusedOutput: st.FocusedOutput,
	}

	for _, o := range st.Outputs {
		if !validPlainString(o.Name, MaxSessionOutputLen) {
			continue
		}
		s.Outputs = append(s.Outputs, SessionOutput{
			Name:      o.Name,
			Workspace: o.Workspace,
			Width:     o.Width,
			Height:    o.Height,
		})
	}

	// Map workspace -> output for window output assignment.
	wsOutput := make(map[string]string)
	for _, w := range st.Workspaces {
		if validPlainString(w.Name, MaxSessionWsLen) {
			wsOutput[w.Name] = w.Output
		}
	}
	outputForWS := func(ws string) string {
		if o := wsOutput[ws]; o != "" {
			return o
		}
		for _, o := range st.Outputs {
			if o.Workspace == ws {
				return o.Name
			}
		}
		return ""
	}

	// Workspaces: keep all named ones that are visible or have saved windows.
	windowsByWS := make(map[string]int)
	for _, w := range st.Windows {
		windowsByWS[w.Workspace]++
	}
	for _, ws := range st.Workspaces {
		if !validPlainString(ws.Name, MaxSessionWsLen) {
			continue
		}
		if !ws.Visible && windowsByWS[ws.Name] == 0 {
			continue
		}
		s.Workspaces = append(s.Workspaces, SessionWorkspace{
			Name:    ws.Name,
			Output:  outputForWS(ws.Name),
			Visible: ws.Visible,
			Layout:  ws.Layout,
			Params:  ws.Params,
		})
	}

	// Windows in stable ID order.
	wins := append([]Window(nil), st.Windows...)
	sort.SliceStable(wins, func(i, j int) bool { return wins[i].ID < wins[j].ID })

	launchByKey := make(map[string]int)
	for _, w := range wins {
		if len(s.Windows) >= MaxSessionWindows {
			logf(fmt.Sprintf("window limit %d reached; dropping remaining windows", MaxSessionWindows))
			break
		}
		if w.Parent != 0 || w.AppID == "" {
			continue
		}
		if !validPlainString(w.AppID, MaxSessionAppIDLen) {
			continue
		}
		info := captureProcInfo(proc, w.PID)
		if w.PID > 0 && w.PID == opts.SelfPID {
			continue
		}
		if w.PID > 0 && info.exe != "" {
			base := filepath.Base(strings.TrimSuffix(info.exe, " (deleted)"))
			switch base {
			case "qwertywm", "qwertywm-helper", "river":
				continue
			}
		}
		if strings.HasPrefix(w.AppID, "XWayland") || isDenied(info.exe, w.AppID, opts.LaunchMap.Deny) {
			continue
		}

		sw := SessionWindow{
			Order:                len(s.Windows),
			AppID:                w.AppID,
			Title:                truncateStr(w.Title, MaxSessionTitleLen),
			Workspace:            w.Workspace,
			Output:               outputForWS(w.Workspace),
			Floating:             w.Floating,
			Fullscreen:           w.Fullscreen,
			Focused:              w.Focused,
			LaunchID:             -1,
			PID:                  w.PID,
			Identifier:           truncateStr(w.Identifier, MaxSessionIdentLen),
			Sticky:               w.Sticky,
			Scratchpad:           truncateStr(w.Scratchpad, MaxSessionWsLen),
			Decoration:           w.DecorationOverride,
			BorderWidth:          w.BorderWidthOverride,
			BorderColorFocused:   w.BorderColorFocused,
			BorderColorUnfocused: w.BorderColorUnfocused,
			BorderColorUrgent:    w.BorderColorUrgent,
		}
		if w.Floating && w.Width > 0 && w.Height > 0 {
			sw.Rect = &Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
		}

		argv := info.argv
		cwd := info.cwd
		exe := info.exe
		key := ""
		if w.PID > 0 && validArgv(argv) {
			key = fmt.Sprintf("pid:%d", w.PID)
		} else {
			if fb := lookupAppArgv(opts.LaunchMap.Apps, w.AppID); len(fb) > 0 {
				argv = fb
			} else {
				argv = nil
			}
			if cwd == "" || !filepath.IsAbs(cwd) {
				cwd = opts.Home
			}
			key = "app:" + w.AppID
		}
		if !validArgv(argv) {
			logf(fmt.Sprintf("no launch argv for window %d (%s); saved without relaunch", w.ID, w.AppID))
		} else {
			if cwd != "" && !filepath.IsAbs(cwd) {
				cwd = opts.Home
			}
			cwd = truncateStr(cwd, MaxSessionCwdLen)
			exe = truncateStr(exe, MaxSessionCwdLen)
			id, ok := launchByKey[key]
			if !ok {
				if len(s.Launches) >= MaxSessionLaunches {
					logf(fmt.Sprintf("launch limit %d reached; window %d saved without relaunch", MaxSessionLaunches, w.ID))
					argv = nil
				} else {
					id = len(s.Launches)
					launchByKey[key] = id
					s.Launches = append(s.Launches, Launch{
						ID:          id,
						Argv:        append([]string(nil), argv...),
						Cwd:         cwd,
						Exe:         exe,
						PID:         w.PID,
						StartTime:   info.startTime,
						AppID:       w.AppID,
						WindowCount: 1,
					})
					sw.LaunchID = id
				}
			} else {
				sw.LaunchID = id
				s.Launches[id].WindowCount++
			}
		}
		s.Windows = append(s.Windows, sw)
	}
	return s
}

type procInfo struct {
	argv      []string
	cwd       string
	exe       string
	startTime uint64
}

func captureProcInfo(proc ProcReader, pid int) procInfo {
	if pid <= 0 {
		return procInfo{}
	}
	var info procInfo
	info.startTime, _ = proc.StartTime(pid)
	if argv, err := proc.Cmdline(pid); err == nil {
		info.argv = cleanArgv(argv)
	}
	if cwd, err := proc.Cwd(pid); err == nil {
		info.cwd = cwd
	}
	if exe, err := proc.Exe(pid); err == nil {
		info.exe = exe
	}
	return info
}

func cleanArgv(argv []string) []string {
	if len(argv) == 0 {
		return nil
	}
	out := make([]string, 0, len(argv))
	for _, a := range argv {
		if strings.IndexByte(a, 0) >= 0 {
			return nil
		}
		out = append(out, a)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 || out[0] == "" {
		return nil
	}
	if !validArgv(out) {
		return nil
	}
	return out
}

func validArgv(argv []string) bool {
	if len(argv) == 0 || len(argv) > MaxSessionArgv || argv[0] == "" {
		return false
	}
	for _, a := range argv {
		if strings.IndexByte(a, 0) >= 0 || len(a) > MaxSessionArgLen {
			return false
		}
	}
	return true
}

func validPlainString(s string, max int) bool {
	if len(s) > max || strings.IndexByte(s, 0) >= 0 {
		return false
	}
	return true
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isDenied(exe, appID string, deny []string) bool {
	base := ""
	if exe != "" {
		base = filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
	}
	for _, pat := range deny {
		if pat == "" {
			continue
		}
		if globMatch(pat, appID) || (base != "" && globMatch(pat, base)) {
			return true
		}
		if pat == "XWayland" && base == "Xwayland" {
			return true
		}
	}
	if base == "Xwayland" {
		return true
	}
	return false
}

// globMatch matches name against a simple shell glob (*, ?, [...]), falling
// back to exact equality.
func globMatch(pattern, name string) bool {
	if pattern == name {
		return true
	}
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}

func lookupAppArgv(apps map[string][]string, appID string) []string {
	if len(apps) == 0 {
		return nil
	}
	if argv, ok := apps[appID]; ok && validArgv(argv) {
		return append([]string(nil), argv...)
	}
	keys := make([]string, 0, len(apps))
	for k := range apps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if globMatch(k, appID) && validArgv(apps[k]) {
			return append([]string(nil), apps[k]...)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Validation / sanitization / serialization
// ---------------------------------------------------------------------------

// Validate checks the session against schema version and limits.
func (s Session) Validate() error {
	if s.Version != SessionVersion {
		return fmt.Errorf("unsupported session version %d", s.Version)
	}
	if len(s.Outputs) > MaxSessionWindows {
		return fmt.Errorf("too many outputs (%d)", len(s.Outputs))
	}
	if len(s.Workspaces) > 256 {
		return fmt.Errorf("too many workspaces (%d)", len(s.Workspaces))
	}
	if len(s.Launches) > MaxSessionLaunches {
		return fmt.Errorf("too many launches (%d)", len(s.Launches))
	}
	if len(s.Windows) > MaxSessionWindows {
		return fmt.Errorf("too many windows (%d)", len(s.Windows))
	}
	if !validPlainString(s.Mode, 32) || !validPlainString(s.FocusedOutput, MaxSessionOutputLen) {
		return fmt.Errorf("invalid mode/focused_output")
	}
	for i, o := range s.Outputs {
		if o.Name == "" || !validPlainString(o.Name, MaxSessionOutputLen) ||
			!validPlainString(o.Workspace, MaxSessionWsLen) {
			return fmt.Errorf("invalid output[%d]", i)
		}
	}
	for i, w := range s.Workspaces {
		if w.Name == "" || !validPlainString(w.Name, MaxSessionWsLen) ||
			!validPlainString(w.Output, MaxSessionOutputLen) ||
			!validPlainString(w.Layout, MaxSessionWsLen) {
			return fmt.Errorf("invalid workspace[%d]", i)
		}
	}
	for i, l := range s.Launches {
		if l.ID < 0 || !validArgv(l.Argv) {
			return fmt.Errorf("invalid launch[%d]", i)
		}
		if l.Cwd != "" && (!filepath.IsAbs(l.Cwd) || !validPlainString(l.Cwd, MaxSessionCwdLen)) {
			return fmt.Errorf("invalid launch[%d] cwd", i)
		}
		if !validPlainString(l.Exe, MaxSessionCwdLen) || !validPlainString(l.AppID, MaxSessionAppIDLen) {
			return fmt.Errorf("invalid launch[%d] exe/app_id", i)
		}
	}
	for i, w := range s.Windows {
		if w.AppID == "" || !validPlainString(w.AppID, MaxSessionAppIDLen) ||
			!validPlainString(w.Title, MaxSessionTitleLen) ||
			!validPlainString(w.Workspace, MaxSessionWsLen) ||
			!validPlainString(w.Output, MaxSessionOutputLen) ||
			!validPlainString(w.Identifier, MaxSessionIdentLen) {
			return fmt.Errorf("invalid window[%d]", i)
		}
		if w.LaunchID != -1 && (w.LaunchID < 0 || w.LaunchID >= len(s.Launches)) {
			return fmt.Errorf("invalid window[%d] launch_id %d", i, w.LaunchID)
		}
		if w.Rect != nil {
			if w.Rect.W <= 0 || w.Rect.H <= 0 || w.Rect.W > 16384 || w.Rect.H > 16384 ||
				w.Rect.X < -32768 || w.Rect.X > 32768 || w.Rect.Y < -32768 || w.Rect.Y > 32768 {
				return fmt.Errorf("invalid window[%d] rect", i)
			}
		}
	}
	return nil
}

// SanitizeSession drops invalid individual entries and enforces limits,
// returning the cleaned session plus human-readable issue messages.
func SanitizeSession(s Session) (Session, []string) {
	var issues []string
	out := Session{
		Version:       s.Version,
		SavedAt:       s.SavedAt,
		UID:           s.UID,
		Hostname:      s.Hostname,
		Mode:          s.Mode,
		FocusedOutput: truncateStr(s.FocusedOutput, MaxSessionOutputLen),
	}
	if !validPlainString(out.Mode, 32) {
		out.Mode = ""
	}
	for _, o := range s.Outputs {
		if len(out.Outputs) >= MaxSessionWindows {
			issues = append(issues, "output limit reached")
			break
		}
		if o.Name == "" || !validPlainString(o.Name, MaxSessionOutputLen) || !validPlainString(o.Workspace, MaxSessionWsLen) {
			issues = append(issues, "dropped invalid output entry")
			continue
		}
		out.Outputs = append(out.Outputs, o)
	}
	for _, w := range s.Workspaces {
		if len(out.Workspaces) >= 256 {
			break
		}
		if w.Name == "" || !validPlainString(w.Name, MaxSessionWsLen) ||
			!validPlainString(w.Output, MaxSessionOutputLen) ||
			!validPlainString(w.Layout, MaxSessionWsLen) {
			issues = append(issues, "dropped invalid workspace entry")
			continue
		}
		if w.Layout != "" && !validSessionLayout(w.Layout) {
			w.Layout = ""
		}
		w.Params = clampSessionParams(w.Params)
		out.Workspaces = append(out.Workspaces, w)
	}
	launchRemap := make(map[int]int, len(s.Launches))
	for _, l := range s.Launches {
		if len(out.Launches) >= MaxSessionLaunches {
			issues = append(issues, "launch limit reached")
			break
		}
		if !validArgv(l.Argv) {
			issues = append(issues, "dropped launch with invalid argv")
			continue
		}
		if l.ID < 0 {
			issues = append(issues, "dropped launch with negative id")
			continue
		}
		if _, dup := launchRemap[l.ID]; dup {
			issues = append(issues, "dropped launch with duplicate id")
			continue
		}
		if l.Cwd != "" && (!filepath.IsAbs(l.Cwd) || !validPlainString(l.Cwd, MaxSessionCwdLen)) {
			l.Cwd = ""
		}
		if !validPlainString(l.Exe, MaxSessionCwdLen) {
			l.Exe = ""
		}
		if !validPlainString(l.AppID, MaxSessionAppIDLen) {
			l.AppID = ""
		}
		newID := len(out.Launches)
		launchRemap[l.ID] = newID
		l.ID = newID
		out.Launches = append(out.Launches, l)
	}
	for _, w := range s.Windows {
		if len(out.Windows) >= MaxSessionWindows {
			issues = append(issues, "window limit reached")
			break
		}
		if w.ParentLikeInvalid() {
			issues = append(issues, "dropped invalid window entry")
			continue
		}
		if w.LaunchID < 0 {
			w.LaunchID = -1
		} else if newID, ok := launchRemap[w.LaunchID]; ok {
			w.LaunchID = newID
		} else {
			issues = append(issues, "dropped dangling launch reference on window")
			w.LaunchID = -1
		}
		if w.Rect != nil {
			if w.Rect.W <= 0 || w.Rect.H <= 0 || w.Rect.W > 16384 || w.Rect.H > 16384 ||
				w.Rect.X < -32768 || w.Rect.X > 32768 || w.Rect.Y < -32768 || w.Rect.Y > 32768 {
				w.Rect = nil
				issues = append(issues, "dropped invalid window rect")
			}
		}
		w.Title = truncateStr(w.Title, MaxSessionTitleLen)
		w.Workspace = truncateStr(w.Workspace, MaxSessionWsLen)
		w.Output = truncateStr(w.Output, MaxSessionOutputLen)
		w.Identifier = truncateStr(w.Identifier, MaxSessionIdentLen)
		w.Scratchpad = truncateStr(w.Scratchpad, MaxSessionWsLen)
		if w.Decoration != "ssd" && w.Decoration != "csd" {
			w.Decoration = ""
		}
		if w.BorderWidth != nil && (*w.BorderWidth < 0 || *w.BorderWidth > 64) {
			w.BorderWidth = nil
		}
		out.Windows = append(out.Windows, w)
	}
	return out, issues
}

// ParentLikeInvalid reports whether a window entry is unusable.
func (w SessionWindow) ParentLikeInvalid() bool {
	return w.AppID == "" || !validPlainString(w.AppID, MaxSessionAppIDLen) ||
		!validPlainString(w.Title, MaxSessionTitleLen) ||
		!validPlainString(w.Workspace, MaxSessionWsLen) ||
		!validPlainString(w.Output, MaxSessionOutputLen) ||
		!validPlainString(w.Identifier, MaxSessionIdentLen)
}

func validSessionLayout(name string) bool {
	switch name {
	case "splith", "splitv", "stacking", "tile", "monocle", "tabbed",
		"fibonacci", "columns", "floating":
		return true
	}
	return false
}

func clampSessionParams(p LayoutParams) LayoutParams {
	if p.MainRatio != 0 {
		if p.MainRatio < 0.1 {
			p.MainRatio = 0.1
		}
		if p.MainRatio > 0.9 {
			p.MainRatio = 0.9
		}
	}
	if p.MainCount < 0 {
		p.MainCount = 0
	}
	switch p.MainLocation {
	case "", "left", "right", "top", "bottom":
	default:
		p.MainLocation = ""
	}
	if p.InnerGap < 0 {
		p.InnerGap = 0
	}
	if p.OuterGap < 0 {
		p.OuterGap = 0
	}
	return p
}

// MarshalSession encodes a session as indented JSON with a trailing newline.
func MarshalSession(s Session) ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

// UnmarshalSession parses and sanitizes session JSON. Malformed JSON,
// unknown versions and oversized files are rejected.
func UnmarshalSession(data []byte) (Session, error) {
	if len(data) > MaxSessionFileBytes {
		return Session{}, fmt.Errorf("session file too large (%d bytes)", len(data))
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return Session{}, fmt.Errorf("invalid session JSON: %w", err)
	}
	if s.Version != SessionVersion {
		return Session{}, fmt.Errorf("unsupported session version %d", s.Version)
	}
	s, issues := SanitizeSession(s)
	_ = issues
	return s, nil
}

// LoadSession reads, validates ownership/permissions and parses a session
// file. Symlinks, files owned by another uid and oversized files are
// rejected.
func LoadSession(p string) (Session, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return Session{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return Session{}, fmt.Errorf("session file is a symlink")
	}
	if !fi.Mode().IsRegular() {
		return Session{}, fmt.Errorf("session file is not regular")
	}
	if fi.Size() > MaxSessionFileBytes {
		return Session{}, fmt.Errorf("session file too large")
	}
	if err := checkOwner(fi); err != nil {
		return Session{}, err
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return Session{}, err
	}
	defer f.Close()
	fi2, err := f.Stat()
	if err != nil {
		return Session{}, err
	}
	if err := checkOwner(fi2); err != nil {
		return Session{}, err
	}
	data, err := readLimited(f, MaxSessionFileBytes)
	if err != nil {
		return Session{}, err
	}
	s, err := UnmarshalSession(data)
	if err != nil {
		return Session{}, err
	}
	if s.UID != 0 && s.UID != os.Getuid() {
		return Session{}, fmt.Errorf("session uid %d does not match current uid %d", s.UID, os.Getuid())
	}
	return s, nil
}

func checkOwner(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if st.Uid != uint32(os.Getuid()) {
		return fmt.Errorf("session file owned by uid %d, not %d", st.Uid, os.Getuid())
	}
	return nil
}

func readLimited(f *os.File, max int) ([]byte, error) {
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := f.Read(tmp)
		if n > 0 {
			if len(buf)+n > max {
				return nil, fmt.Errorf("session file too large")
			}
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			if err == io.EOF {
				return buf, nil
			}
			return nil, err
		}
	}
}

// AtomicWrite writes data to path via a temp file in the same directory
// (0600, O_EXCL) followed by rename. The directory is created 0700.
func AtomicWrite(p string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d.%d", p, os.Getpid(), time.Now().UnixNano())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// WriteSession validates, serializes and atomically writes the session.
func WriteSession(p string, s Session) error {
	data, err := MarshalSession(s)
	if err != nil {
		return err
	}
	return AtomicWrite(p, data, 0o600)
}

// SessionFingerprint returns a stable hash of the session content used to
// skip redundant writes. SavedAt is excluded so an unchanged session captured
// at a different second hashes identically.
func SessionFingerprint(s Session) string {
	norm := s
	norm.SavedAt = ""
	b, err := json.Marshal(norm)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// BuildSessionFromState is a convenience wrapper for tests/callers.
func BuildSessionFromState(st State) Session {
	return BuildSession(st, nil, SessionOptions{})
}
