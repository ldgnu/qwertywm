package helper

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeProcEntry struct {
	argv  []string
	cwd   string
	exe   string
	start uint64
	ppid  int
}

type fakeProc struct {
	entries map[int]fakeProcEntry
	calls   map[string]int
}

func newFakeProc() *fakeProc {
	return &fakeProc{entries: map[int]fakeProcEntry{}, calls: map[string]int{}}
}

func (p *fakeProc) set(pid int, e fakeProcEntry) { p.entries[pid] = e }

func (p *fakeProc) Cmdline(pid int) ([]string, error) {
	p.calls["cmdline"]++
	e, ok := p.entries[pid]
	if !ok || len(e.argv) == 0 {
		return nil, errors.New("no process")
	}
	return append([]string(nil), e.argv...), nil
}

func (p *fakeProc) Cwd(pid int) (string, error) {
	p.calls["cwd"]++
	e, ok := p.entries[pid]
	if !ok || e.cwd == "" {
		return "", errors.New("no cwd")
	}
	return e.cwd, nil
}

func (p *fakeProc) Exe(pid int) (string, error) {
	p.calls["exe"]++
	e, ok := p.entries[pid]
	if !ok || e.exe == "" {
		return "", errors.New("no exe")
	}
	return e.exe, nil
}

func (p *fakeProc) StartTime(pid int) (uint64, error) {
	e, ok := p.entries[pid]
	if !ok {
		return 0, errors.New("no process")
	}
	return e.start, nil
}

func (p *fakeProc) PPid(pid int) (int, error) {
	e, ok := p.entries[pid]
	if !ok {
		return 0, errors.New("no process")
	}
	return e.ppid, nil
}

func sampleState() State {
	return State{
		Mode:          "independent",
		FocusedOutput: "HDMI-A-1",
		Settings:      Settings{SessionRestore: true},
		Outputs: []Output{
			{Name: "HDMI-A-1", Width: 1920, Height: 1080, Workspace: "2", Focused: true},
			{Name: "DP-3", X: 1920, Width: 1920, Height: 1080, Workspace: "11"},
		},
		Workspaces: []Workspace{
			{Name: "1", Output: "HDMI-A-1", Layout: "splith"},
			{Name: "2", Output: "HDMI-A-1", Visible: true, Layout: "fibonacci",
				Params: LayoutParams{MainRatio: 0.6, MainCount: 1, MainLocation: "left"}},
			{Name: "11", Output: "DP-3", Visible: true, Layout: "columns"},
			{Name: "99", Layout: "splith"}, // hidden empty: must be dropped
		},
		Windows: []Window{
			{ID: 1, AppID: "kitty", Title: "term1", Workspace: "2", Focused: true, PID: 100},
			{ID: 2, AppID: "kitty", Title: "term2", Workspace: "2", Floating: true,
				X: 100, Y: 120, Width: 800, Height: 600, PID: 100},
			{ID: 3, AppID: "zen", Title: "Inbox", Workspace: "11", PID: 200},
			{ID: 4, AppID: "zen", Title: "Docs", Workspace: "11", PID: 200},
			{ID: 5, AppID: "dialog", Title: "child", Workspace: "2", Parent: 1, PID: 100},
			{ID: 6, AppID: "", Title: "no app", Workspace: "2", PID: 100},
			{ID: 7, AppID: "XWayland", Title: "x", Workspace: "2", PID: 300},
			{ID: 8, AppID: "swaylock", Title: "lock", Workspace: "2", PID: 400},
			{ID: 9, AppID: "qwertywm-helper", Title: "helper", Workspace: "2", PID: 500},
			{ID: 10, AppID: "helper2", Title: "helper exe", Workspace: "2", PID: 600},
			{ID: 11, AppID: "mpv", Title: "video", Workspace: "1", PID: 999999},
			{ID: 12, AppID: "mystery", Title: "unknown", Workspace: "1"},
		},
	}
}

func TestBuildSessionFiltersAndLaunches(t *testing.T) {
	proc := newFakeProc()
	proc.set(100, fakeProcEntry{argv: []string{"/usr/bin/kitty", "--single-instance"}, cwd: "/home/u", exe: "/usr/bin/kitty", start: 111})
	proc.set(200, fakeProcEntry{argv: []string{"zen"}, cwd: "/home/u", exe: "/usr/bin/zen", start: 222})
	proc.set(300, fakeProcEntry{argv: []string{"Xwayland"}, cwd: "/", exe: "/usr/bin/Xwayland", start: 1})
	proc.set(400, fakeProcEntry{argv: []string{"swaylock"}, cwd: "/", exe: "/usr/bin/swaylock", start: 1})
	proc.set(500, fakeProcEntry{argv: []string{"qwertywm-helper"}, cwd: "/", exe: "/usr/bin/qwertywm-helper", start: 1})
	proc.set(600, fakeProcEntry{argv: []string{"weird"}, cwd: "/", exe: "/usr/bin/qwertywm-helper", start: 1})

	lm := DefaultLaunchMap()
	lm.Apps["mpv"] = []string{"mpv", "--player-operation-mode=pseudo-gui"}
	opts := SessionOptions{
		Now:       time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
		UID:       1000,
		Hostname:  "gentoobox",
		Home:      "/home/u",
		SelfPID:   777,
		LaunchMap: lm,
	}
	s := BuildSession(sampleState(), proc, opts)

	if s.Version != SessionVersion || s.UID != 1000 || s.Hostname != "gentoobox" ||
		s.FocusedOutput != "HDMI-A-1" || s.SavedAt != "2026-12-19T12:00:00Z" {
		t.Errorf("header = %+v", s)
	}
	// Kept: 1,2 (kitty), 3,4 (zen), 11 (mpv fallback), 12 (unknown).
	if len(s.Windows) != 6 {
		t.Fatalf("windows = %d: %+v", len(s.Windows), s.Windows)
	}
	for _, w := range s.Windows {
		switch w.AppID {
		case "dialog", "", "XWayland", "swaylock", "qwertywm-helper", "helper2":
			t.Errorf("filtered window leaked: %+v", w)
		}
	}
	// Launch dedupe: kitty (pid 100) has 2 windows -> 1 launch; zen 2 -> 1;
	// mpv fallback 1; mystery none.
	if len(s.Launches) != 3 {
		t.Fatalf("launches = %d: %+v", len(s.Launches), s.Launches)
	}
	var kitty, zen, mpv *Launch
	winByApp := map[string][]SessionWindow{}
	for _, w := range s.Windows {
		winByApp[w.AppID] = append(winByApp[w.AppID], w)
	}
	for i := range s.Launches {
		switch s.Launches[i].AppID {
		case "kitty":
			kitty = &s.Launches[i]
		case "zen":
			zen = &s.Launches[i]
		case "mpv":
			mpv = &s.Launches[i]
		}
	}
	if kitty == nil || kitty.WindowCount != 2 || kitty.PID != 100 || kitty.StartTime != 111 ||
		len(kitty.Argv) != 2 || kitty.Cwd != "/home/u" || kitty.Exe != "/usr/bin/kitty" {
		t.Errorf("kitty launch = %+v", kitty)
	}
	if zen == nil || zen.WindowCount != 2 || len(zen.Argv) != 1 || zen.Argv[0] != "zen" {
		t.Errorf("zen launch = %+v", zen)
	}
	if mpv == nil || len(mpv.Argv) != 2 || mpv.Argv[0] != "mpv" || mpv.Cwd != "/home/u" {
		t.Errorf("mpv fallback launch = %+v", mpv)
	}
	// Floating rect captured; tiled has nil rect.
	kw := winByApp["kitty"]
	if kw[1].Rect == nil || *kw[1].Rect != (Rect{X: 100, Y: 120, W: 800, H: 600}) {
		t.Errorf("floating rect = %+v", kw[1].Rect)
	}
	if kw[0].Rect != nil {
		t.Errorf("tiled window has rect %+v", kw[0].Rect)
	}
	if kw[0].Output != "HDMI-A-1" || winByApp["zen"][0].Output != "DP-3" {
		t.Errorf("window outputs kitty=%q zen=%q", kw[0].Output, winByApp["zen"][0].Output)
	}
	if winByApp["mystery"][0].LaunchID != -1 {
		t.Errorf("mystery launch_id = %d, want -1", winByApp["mystery"][0].LaunchID)
	}
	// Workspaces: hidden empty 99 dropped; visible empty 2/11 kept; 1 has mpv.
	for _, ws := range s.Workspaces {
		if ws.Name == "99" {
			t.Errorf("hidden empty workspace saved: %+v", ws)
		}
	}
	if len(s.Workspaces) != 3 {
		t.Errorf("workspaces = %+v", s.Workspaces)
	}
	if len(s.Outputs) != 2 {
		t.Errorf("outputs = %+v", s.Outputs)
	}
	// Roundtrip through JSON+validation.
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestBuildSessionSelfPIDAndDeny(t *testing.T) {
	proc := newFakeProc()
	proc.set(10, fakeProcEntry{argv: []string{"river"}, cwd: "/", exe: "/usr/bin/river", start: 1})
	proc.set(20, fakeProcEntry{argv: []string{"app"}, cwd: "/x", exe: "/usr/bin/mako", start: 2})
	proc.set(30, fakeProcEntry{argv: []string{"app"}, cwd: "/x", exe: "/usr/bin/myapp", start: 3})
	st := State{Windows: []Window{
		{ID: 1, AppID: "river", PID: 10},
		{ID: 2, AppID: "notif", PID: 20},
		{ID: 3, AppID: "myapp", PID: 30},
	}}
	s := BuildSession(st, proc, SessionOptions{SelfPID: 30, Home: "/home/u"})
	if len(s.Windows) != 0 {
		t.Errorf("expected all windows filtered, got %+v", s.Windows)
	}
	// Deny globs apply to app_id.
	lm := DefaultLaunchMap()
	lm.Deny = append(lm.Deny, "foo*")
	st = State{Windows: []Window{{ID: 1, AppID: "foobar", PID: 40}, {ID: 2, AppID: "ok", PID: 41}}}
	proc.set(40, fakeProcEntry{argv: []string{"foobar"}, exe: "/usr/bin/foobar", start: 4})
	proc.set(41, fakeProcEntry{argv: []string{"ok"}, exe: "/usr/bin/ok", cwd: "/", start: 5})
	s = BuildSession(st, proc, SessionOptions{SelfPID: 999, LaunchMap: lm, Home: "/home/u"})
	if len(s.Windows) != 1 || s.Windows[0].AppID != "ok" {
		t.Errorf("deny filtering failed: %+v", s.Windows)
	}
}

func TestBuildSessionLimits(t *testing.T) {
	proc := newFakeProc()
	st := State{}
	for i := 0; i < 100; i++ {
		pid := 1000 + i
		proc.set(pid, fakeProcEntry{argv: []string{"app", string(rune('a' + i%26))}, cwd: "/", exe: "/usr/bin/app", start: uint64(pid)})
		st.Windows = append(st.Windows, Window{ID: uint64(i + 1), AppID: "app", PID: pid})
	}
	s := BuildSession(st, proc, SessionOptions{Home: "/home/u"})
	if len(s.Windows) != MaxSessionWindows || len(s.Launches) != MaxSessionLaunches {
		t.Errorf("limits: windows=%d launches=%d, want %d/%d",
			len(s.Windows), len(s.Launches), MaxSessionWindows, MaxSessionLaunches)
	}
}

func TestSessionJSONRoundtripAndValidation(t *testing.T) {
	s := Session{
		Version: SessionVersion,
		SavedAt: "2026-12-19T12:00:00Z",
		UID:     os.Getuid(),
		Mode:    "independent",
		Outputs: []SessionOutput{{Name: "HDMI-A-1", Workspace: "2", Width: 1920, Height: 1080}},
		Workspaces: []SessionWorkspace{{Name: "2", Output: "HDMI-A-1", Visible: true,
			Layout: "fibonacci", Params: LayoutParams{MainRatio: 0.6, MainCount: 1, MainLocation: "left"}}},
		Launches: []Launch{{ID: 0, Argv: []string{"kitty"}, Cwd: "/home/u", AppID: "kitty", WindowCount: 1}},
		Windows: []SessionWindow{{Order: 0, AppID: "kitty", Title: "t", Workspace: "2",
			Output: "HDMI-A-1", LaunchID: 0, PID: 42, Identifier: "id1"}},
	}
	data, err := MarshalSession(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("marshaled JSON missing trailing newline")
	}
	got, err := UnmarshalSession(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Windows[0].Identifier != "id1" || got.Launches[0].Argv[0] != "kitty" ||
		got.Workspaces[0].Params.MainRatio != 0.6 {
		t.Errorf("roundtrip = %+v", got)
	}
	if _, err := UnmarshalSession([]byte(`{"version":2}`)); err == nil {
		t.Error("unsupported version accepted")
	}
	if _, err := UnmarshalSession([]byte(`not json`)); err == nil {
		t.Error("corrupt JSON accepted")
	}
	if _, err := UnmarshalSession(make([]byte, MaxSessionFileBytes+1)); err == nil {
		t.Error("oversized data accepted")
	}
	// Invalid individual entries are dropped, not fatal.
	raw := []byte(`{"version":1,"windows":[
		{"order":0,"app_id":"","workspace":"1","launch_id":-1},
		{"order":1,"app_id":"kitty","workspace":"1","launch_id":99,
		 "rect":{"x":0,"y":0,"w":-5,"h":10}},
		{"order":2,"app_id":"ok","workspace":"1","launch_id":-1}
	]}`)
	clean, err := UnmarshalSession(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(clean.Windows) != 2 || clean.Windows[0].AppID != "kitty" || clean.Windows[0].LaunchID != -1 ||
		clean.Windows[0].Rect != nil || clean.Windows[1].AppID != "ok" {
		t.Errorf("sanitized = %+v", clean.Windows)
	}
	// Strict validation rejects bad argv / cwd.
	bad := Session{Version: 1, Launches: []Launch{{Argv: []string{""}}}}
	if err := bad.Validate(); err == nil {
		t.Error("empty argv accepted by Validate")
	}
	bad = Session{Version: 1, Launches: []Launch{{Argv: []string{"x"}, Cwd: "relative"}}}
	if err := bad.Validate(); err == nil {
		t.Error("relative cwd accepted by Validate")
	}
	bad = Session{Version: 1, Windows: []SessionWindow{{AppID: "x", LaunchID: 0}}}
	if err := bad.Validate(); err == nil {
		t.Error("dangling launch_id accepted by Validate")
	}
	// Sanitize clamps params and drops invalid layout.
	clean, _ = SanitizeSession(Session{Version: 1,
		Workspaces: []SessionWorkspace{{Name: "1", Layout: "bogus", Params: LayoutParams{MainRatio: 5, MainCount: -1, MainLocation: "middle"}}}})
	if clean.Workspaces[0].Layout != "" || clean.Workspaces[0].Params.MainRatio != 0.9 ||
		clean.Workspaces[0].Params.MainCount != 0 || clean.Workspaces[0].Params.MainLocation != "" {
		t.Errorf("workspace sanitize = %+v", clean.Workspaces[0])
	}
}

func TestAtomicWriteAndLoadSession(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "qwertywm", "session.json")
	s := Session{Version: 1, UID: os.Getuid(), Windows: []SessionWindow{{AppID: "kitty", LaunchID: -1}}}
	if err := WriteSession(path, s); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("session mode = %o, want 600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("session dir mode = %o, want 700", di.Mode().Perm())
	}
	// No temp files left behind.
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("unexpected files after atomic write: %v", entries)
	}
	loaded, err := LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Windows) != 1 || loaded.Windows[0].AppID != "kitty" {
		t.Errorf("loaded = %+v", loaded)
	}
	// Corrupt file rejected.
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSession(path); err == nil {
		t.Error("corrupt session accepted")
	}
	// Symlink rejected.
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSession(link); err == nil {
		t.Error("symlink session accepted")
	}
	// Wrong uid in JSON rejected.
	otherUID := os.Getuid() + 1
	if err := WriteSession(path, Session{Version: 1, UID: otherUID}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSession(path); err == nil {
		t.Error("session with different uid accepted")
	}
}

func TestSessionPathsAndLaunchMap(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("QWERTYWM_SESSION_FILE", filepath.Join(dir, "custom.json"))
	if got := DefaultSessionPath(); got != filepath.Join(dir, "custom.json") {
		t.Errorf("DefaultSessionPath = %q", got)
	}
	t.Setenv("QWERTYWM_SESSION_FILE", "")
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	if got := DefaultSessionPath(); got != filepath.Join(dir, "state", "qwertywm", "session.json") {
		t.Errorf("DefaultSessionPath(xdg) = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "cfg"))
	if got := NoRestorePath(); got != filepath.Join(dir, "cfg", "qwertywm", "NO_RESTORE") {
		t.Errorf("NoRestorePath = %q", got)
	}
	if NoRestoreRequested() {
		t.Error("NoRestoreRequested true with nothing present")
	}
	if err := os.MkdirAll(filepath.Dir(NoRestorePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(NoRestorePath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !NoRestoreRequested() {
		t.Error("NoRestoreRequested false with sentinel file")
	}
	os.Remove(NoRestorePath())
	t.Setenv("QWERTYWM_NO_RESTORE", "1")
	if !NoRestoreRequested() {
		t.Error("NoRestoreRequested false with env")
	}
	t.Setenv("QWERTYWM_NO_RESTORE", "")

	// Launch map: missing file -> default deny.
	lm, err := LoadLaunchMap(filepath.Join(dir, "nope.json"))
	if err != nil || lm == nil || len(lm.Deny) == 0 {
		t.Fatalf("missing launch map: %+v, %v", lm, err)
	}
	// Invalid JSON -> error, default returned.
	p := filepath.Join(dir, "apps.json")
	os.WriteFile(p, []byte("{"), 0o600)
	if _, err := LoadLaunchMap(p); err == nil {
		t.Error("invalid launch map accepted")
	}
	good := `{"apps":{"kitty":["kitty","-1"],"org.mozilla.*":["zen"]},"deny":["custom"]}`
	os.WriteFile(p, []byte(good), 0o600)
	lm, err = LoadLaunchMap(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := lookupAppArgv(lm.Apps, "kitty"); len(got) != 2 || got[1] != "-1" {
		t.Errorf("lookup kitty = %v", got)
	}
	if got := lookupAppArgv(lm.Apps, "org.mozilla.zen"); len(got) != 1 || got[0] != "zen" {
		t.Errorf("lookup glob = %v", got)
	}
	if !isDenied("", "custom", lm.Deny) || !isDenied("/usr/bin/Xwayland", "foo", lm.Deny) {
		t.Error("deny matching failed")
	}
	if isDenied("/usr/bin/kitty", "kitty", lm.Deny) {
		t.Error("kitty wrongly denied")
	}
	// JSON shape remains an object with apps and deny.
	if b, _ := json.Marshal(lm); !strings.Contains(string(b), `"apps"`) {
		t.Errorf("launch map JSON = %s", b)
	}
}

func TestProcCacheAndProcessDescends(t *testing.T) {
	fp := newFakeProc()
	fp.set(10, fakeProcEntry{argv: []string{"kitty"}, cwd: "/home/u", exe: "/usr/bin/kitty", start: 100, ppid: 1})
	fp.set(11, fakeProcEntry{argv: []string{"child"}, cwd: "/home/u", exe: "/usr/bin/child", start: 101, ppid: 10})
	fp.set(12, fakeProcEntry{argv: []string{"grandchild"}, cwd: "/home/u", exe: "/usr/bin/gc", start: 102, ppid: 11})
	fp.set(13, fakeProcEntry{argv: []string{"unrelated"}, cwd: "/", exe: "/usr/bin/x", start: 103, ppid: 1})

	cache := NewProcCache(fp)
	for i := 0; i < 3; i++ {
		if argv, err := cache.Cmdline(10); err != nil || argv[0] != "kitty" {
			t.Fatalf("cached Cmdline = %v, %v", argv, err)
		}
	}
	if fp.calls["cmdline"] != 1 {
		t.Errorf("cmdline reads = %d, want 1 (cached)", fp.calls["cmdline"])
	}
	// PID reuse (different starttime) refreshes the cache.
	e := fp.entries[10]
	e.start = 200
	e.argv = []string{"other"}
	fp.entries[10] = e
	if argv, _ := cache.Cmdline(10); argv[0] != "other" {
		t.Errorf("after starttime change argv = %v", argv)
	}
	if fp.calls["cmdline"] != 2 {
		t.Errorf("cmdline reads = %d, want 2", fp.calls["cmdline"])
	}
	if !ProcessDescends(fp, 12, 10, 4) || !ProcessDescends(fp, 10, 10, 4) {
		t.Error("descendant not detected")
	}
	if ProcessDescends(fp, 13, 10, 4) || ProcessDescends(fp, 12, 13, 4) {
		t.Error("unrelated process detected as descendant")
	}
	if ProcessDescends(fp, 12, 10, 1) {
		t.Error("grandchild matched with maxDepth 1")
	}
}

func TestProcFSReaderStartTimeAndCmdline(t *testing.T) {
	// The current test process is guaranteed to exist.
	pid := os.Getpid()
	if _, err := (ProcFSReader{}).StartTime(pid); err != nil {
		t.Errorf("StartTime(self): %v", err)
	}
	if _, err := (ProcFSReader{}).Exe(pid); err != nil {
		t.Logf("Exe(self) unavailable: %v", err)
	}
	if _, err := (ProcFSReader{}).StartTime(-1); err == nil {
		t.Error("StartTime(-1) succeeded")
	}
}

func TestSessionFingerprintIgnoresSavedAt(t *testing.T) {
	a := Session{Version: 1, SavedAt: "2026-12-19T12:00:00Z",
		Launches: []Launch{{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"}},
		Windows:  []SessionWindow{{Order: 0, AppID: "kitty", Workspace: "1", LaunchID: 0}}}
	b := a
	b.SavedAt = "2026-12-19T12:00:05Z"
	if SessionFingerprint(a) != SessionFingerprint(b) {
		t.Error("fingerprint changed only because SavedAt changed")
	}
	c := a
	c.Windows = append([]SessionWindow(nil), a.Windows...)
	c.Windows[0].Title = "different"
	if SessionFingerprint(a) == SessionFingerprint(c) {
		t.Error("fingerprint unchanged after content change")
	}
}

func TestSanitizeSessionRemapsLaunchIDs(t *testing.T) {
	raw := []byte(`{
		"version": 1,
		"launches": [
			{"id": 5, "argv": ["good1"], "app_id": "a"},
			{"id": 6, "argv": [], "app_id": "bad"},
			{"id": 9, "argv": ["good2"], "app_id": "b"}
		],
		"windows": [
			{"order": 0, "app_id": "a", "workspace": "1", "launch_id": 5},
			{"order": 1, "app_id": "bad", "workspace": "1", "launch_id": 6},
			{"order": 2, "app_id": "b", "workspace": "1", "launch_id": 9},
			{"order": 3, "app_id": "c", "workspace": "1", "launch_id": 7}
		]
	}`)
	s, err := UnmarshalSession(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Launches) != 2 || s.Launches[0].ID != 0 || s.Launches[0].Argv[0] != "good1" ||
		s.Launches[1].ID != 1 || s.Launches[1].Argv[0] != "good2" {
		t.Fatalf("launches = %+v", s.Launches)
	}
	want := []int{0, -1, 1, -1}
	if len(s.Windows) != len(want) {
		t.Fatalf("windows = %+v", s.Windows)
	}
	for i, w := range s.Windows {
		if w.LaunchID != want[i] {
			t.Errorf("window[%d] launch_id = %d, want %d (app=%s)", i, w.LaunchID, want[i], w.AppID)
		}
	}
	if err := s.Validate(); err != nil {
		t.Errorf("sanitized session fails Validate: %v", err)
	}
	// Edited user file with duplicate launch ids drops the duplicate and
	// remaps windows to the surviving launch (or -1).
	dup := []byte(`{"version":1,"launches":[
		{"id": 0, "argv": ["first"], "app_id": "a"},
		{"id": 0, "argv": ["second"], "app_id": "b"}
	],"windows":[
		{"order":0,"app_id":"a","workspace":"1","launch_id":0}
	]}`)
	s2, err := UnmarshalSession(dup)
	if err != nil {
		t.Fatal(err)
	}
	if len(s2.Launches) != 1 || s2.Launches[0].Argv[0] != "first" {
		t.Errorf("duplicate launch handling = %+v", s2.Launches)
	}
	if len(s2.Windows) != 1 || s2.Windows[0].LaunchID != 0 {
		t.Errorf("window launch remap = %+v", s2.Windows)
	}
}
