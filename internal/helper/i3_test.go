package helper

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestI3FramingRoundTrip(t *testing.T) {
	msg := EncodeI3Message(I3TypeGetTree, []byte(`{"a":1}`))
	if len(msg) != 14+7 {
		t.Fatalf("len = %d", len(msg))
	}
	if string(msg[:6]) != "i3-ipc" {
		t.Errorf("magic = %q", msg[:6])
	}
	if binary.LittleEndian.Uint32(msg[6:10]) != 7 {
		t.Errorf("payload len = %d", binary.LittleEndian.Uint32(msg[6:10]))
	}
	if binary.LittleEndian.Uint32(msg[10:14]) != I3TypeGetTree {
		t.Errorf("type = %d", binary.LittleEndian.Uint32(msg[10:14]))
	}
	typ, payload, err := ReadI3Message(bytes.NewReader(msg))
	if err != nil {
		t.Fatal(err)
	}
	if typ != I3TypeGetTree || string(payload) != `{"a":1}` {
		t.Errorf("read = %d %q", typ, payload)
	}
	if _, _, err := ReadI3Message(bytes.NewReader([]byte("badmagic000000000000"))); err == nil {
		t.Error("expected bad magic error")
	}
}

func TestParseI3Command(t *testing.T) {
	cases := []struct {
		payload []byte
		action  string
		target  string
		ok      bool
	}{
		{[]byte(`"workspace number 3"`), "view", "3", true},
		{[]byte(`workspace 4`), "view", "4", true},
		{[]byte(`workspace --no-auto-back-and-forth number "5"`), "view", "5", true},
		{[]byte(`"workspace '6'"`), "view", "6", true},
		{[]byte(`move container to workspace number 7`), "send", "7", true},
		{[]byte(`"move container to workspace 8"`), "send", "8", true},
		{[]byte(`workspace -bad`), "", "", false},
		{[]byte(`nop`), "", "", false},
		{[]byte(`focus next`), "", "", false},
	}
	for _, tc := range cases {
		action, target, ok := ParseI3Command(tc.payload)
		if action != tc.action || target != tc.target || ok != tc.ok {
			t.Errorf("ParseI3Command(%q) = (%q,%q,%v), want (%q,%q,%v)",
				tc.payload, action, target, ok, tc.action, tc.target, tc.ok)
		}
	}
}

func sampleTreeState() *State {
	return &State{
		FocusedOutput: "HDMI-A-1",
		Outputs: []Output{
			{Name: "HDMI-A-1", X: 0, Y: 0, Width: 1920, Height: 1080, Workspace: "2", Focused: true},
			{Name: "DP-3", X: 1920, Y: 0, Width: 1920, Height: 1080, Workspace: "11"},
		},
		Workspaces: []Workspace{
			{Name: "1", Layout: "splith", Windows: []json.RawMessage{[]byte("1"), []byte("2")}},
			{Name: "2", Layout: "fibonacci"},
			{Name: "3", Layout: "splith"},
			{Name: "11", Layout: "tabbed", Windows: []json.RawMessage{[]byte("3")}},
			{Name: "15", Layout: "splith", Windows: []json.RawMessage{[]byte("4"), []byte("5"), []byte("6")}},
		},
	}
}

func TestBuildTree(t *testing.T) {
	raw := MarshalNoEscape(BuildTree(sampleTreeState()))
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		t.Fatal(err)
	}
	if int(root["id"].(float64)) != 1 || root["type"] != "root" || root["name"] != "root" {
		t.Errorf("root = %v", root)
	}
	rootRect := root["rect"].(map[string]any)
	if int(rootRect["width"].(float64)) != 3840 || int(rootRect["height"].(float64)) != 1080 {
		t.Errorf("root rect = %v", rootRect)
	}
	outputs := root["nodes"].([]any)
	if len(outputs) != 2 {
		t.Fatalf("outputs = %d", len(outputs))
	}

	hdmi := outputs[0].(map[string]any)
	if hdmi["type"] != "output" || hdmi["name"] != "HDMI-A-1" || !hdmi["focused"].(bool) ||
		int(hdmi["id"].(float64)) != 500 || hdmi["layout"] != "output" {
		t.Errorf("hdmi output = %v", hdmi)
	}
	hdmiNodes := hdmi["nodes"].([]any)
	// Workspaces 1 (has windows), 2 (visible/focused); 3 omitted.
	if len(hdmiNodes) != 2 {
		t.Fatalf("hdmi workspaces = %d: %v", len(hdmiNodes), hdmiNodes)
	}
	ws1 := hdmiNodes[0].(map[string]any)
	if int(ws1["id"].(float64)) != 1001 || int(ws1["num"].(float64)) != 1 ||
		ws1["name"] != "1" || ws1["output"] != "HDMI-A-1" ||
		ws1["visible"].(bool) || ws1["focused"].(bool) || ws1["type"] != "workspace" {
		t.Errorf("ws1 = %v", ws1)
	}
	con1 := ws1["nodes"].([]any)[0].(map[string]any)
	if int(con1["id"].(float64)) != 10100 || con1["type"] != "con" || con1["window"] != nil {
		t.Errorf("con1 = %v", con1)
	}
	ws2 := hdmiNodes[1].(map[string]any)
	if int(ws2["id"].(float64)) != 1002 || int(ws2["num"].(float64)) != 2 ||
		!ws2["visible"].(bool) || !ws2["focused"].(bool) {
		t.Errorf("ws2 = %v", ws2)
	}
	if len(ws2["nodes"].([]any)) != 0 {
		t.Errorf("ws2 nodes = %v", ws2["nodes"])
	}

	dp := outputs[1].(map[string]any)
	if dp["name"] != "DP-3" || dp["focused"].(bool) || int(dp["id"].(float64)) != 501 {
		t.Errorf("dp output = %v", dp)
	}
	dpNodes := dp["nodes"].([]any)
	if len(dpNodes) != 2 {
		t.Fatalf("dp workspaces = %d", len(dpNodes))
	}
	ws11 := dpNodes[0].(map[string]any)
	if int(ws11["num"].(float64)) != 11 || !ws11["visible"].(bool) || ws11["focused"].(bool) {
		t.Errorf("ws11 = %v", ws11)
	}
	if len(ws11["nodes"].([]any)) != 1 {
		t.Errorf("ws11 dummy nodes = %v", ws11["nodes"])
	}
	ws15 := dpNodes[1].(map[string]any)
	if int(ws15["num"].(float64)) != 15 || ws15["visible"].(bool) || len(ws15["nodes"].([]any)) != 3 {
		t.Errorf("ws15 = %v", ws15)
	}
	if int(ws15["nodes"].([]any)[2].(map[string]any)["id"].(float64)) != 11502 {
		t.Errorf("ws15 dummy id = %v", ws15["nodes"])
	}
}

func TestBuildTreeEmptyHasArrays(t *testing.T) {
	raw := MarshalNoEscape(BuildTree(nil))
	if !strings.Contains(raw, `"nodes":[]`) {
		t.Errorf("empty tree raw = %s", raw)
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		t.Fatal(err)
	}
	if len(root["nodes"].([]any)) != 0 {
		t.Errorf("root nodes = %v", root["nodes"])
	}
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "qwh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestI3ServerIntegration(t *testing.T) {
	dir := shortTempDir(t)
	path := filepath.Join(dir, "i3.sock")
	var mu sync.Mutex
	state := sampleTreeState()
	var calls []string
	srv := NewI3Server(path, func() *State {
		mu.Lock()
		defer mu.Unlock()
		cp := *state
		return &cp
	}, func(action, target string) bool {
		mu.Lock()
		calls = append(calls, action+" "+target)
		mu.Unlock()
		return target != "9"
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	if fi, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode = %v", fi.Mode().Perm())
	}

	dial := func() net.Conn {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		return conn
	}
	roundTrip := func(conn net.Conn, mtype uint32, payload []byte) (uint32, []byte) {
		if _, err := conn.Write(EncodeI3Message(mtype, payload)); err != nil {
			t.Fatal(err)
		}
		rt, pl, err := ReadI3Message(conn)
		if err != nil {
			t.Fatal(err)
		}
		return rt, pl
	}

	// GET_TREE
	conn := dial()
	rt, pl := roundTrip(conn, I3TypeGetTree, nil)
	if rt != I3TypeGetTree {
		t.Errorf("tree reply type = %d", rt)
	}
	var tree map[string]any
	if err := json.Unmarshal(pl, &tree); err != nil {
		t.Fatalf("tree json %q: %v", pl, err)
	}
	if tree["type"] != "root" {
		t.Errorf("tree = %v", tree)
	}

	// GET_VERSION, GET_INPUTS, unknown type
	rt, pl = roundTrip(conn, I3TypeGetVersion, nil)
	if rt != I3TypeGetVersion || !strings.Contains(string(pl), `"human_readable":"1.0"`) {
		t.Errorf("version = %d %s", rt, pl)
	}
	rt, pl = roundTrip(conn, I3TypeGetInputs, nil)
	if rt != I3TypeGetInputs || string(pl) != "[]" {
		t.Errorf("inputs = %d %q", rt, pl)
	}
	rt, pl = roundTrip(conn, 42, []byte("x"))
	if rt != 42 || string(pl) != "{}" {
		t.Errorf("unknown = %d %q", rt, pl)
	}

	// RUN_COMMAND view/send/failure
	rt, pl = roundTrip(conn, I3TypeRunCommand, []byte(`"workspace number 3"`))
	if rt != I3TypeRunCommand || string(pl) != `[{"success": true}]` {
		t.Errorf("run view = %d %q", rt, pl)
	}
	rt, pl = roundTrip(conn, I3TypeRunCommand, []byte(`move container to workspace number 12`))
	if rt != I3TypeRunCommand || string(pl) != `[{"success": true}]` {
		t.Errorf("run send = %d %q", rt, pl)
	}
	rt, pl = roundTrip(conn, I3TypeRunCommand, []byte(`workspace number 9`))
	if rt != I3TypeRunCommand || string(pl) != `[{"success": false}]` {
		t.Errorf("run fail = %d %q", rt, pl)
	}
	rt, pl = roundTrip(conn, I3TypeRunCommand, []byte(`nop`))
	if rt != I3TypeRunCommand || string(pl) != `[{"success": false}]` {
		t.Errorf("run bad = %d %q", rt, pl)
	}
	mu.Lock()
	gotCalls := strings.Join(calls, "|")
	mu.Unlock()
	if gotCalls != "view 3|send 12|view 9" {
		t.Errorf("calls = %q", gotCalls)
	}

	// SUBSCRIBE then event broadcast.
	sub := dial()
	rt, pl = roundTrip(sub, I3TypeSubscribe, nil)
	if rt != I3TypeSubscribe || string(pl) != `{"success": true}` {
		t.Errorf("subscribe = %d %q", rt, pl)
	}
	srv.BroadcastStateChange()
	rt, pl, err := ReadI3Message(sub)
	if err != nil {
		t.Fatal(err)
	}
	if rt != I3EventType || string(pl) != `{"change":"focus","current":{},"old":{}}` {
		t.Errorf("event = %d %q", rt, pl)
	}

	// Second server on the same live path must fail, stale socket removed.
	if s2 := NewI3Server(path, nil, nil); s2.Start() == nil {
		s2.Close()
		t.Error("expected live socket conflict")
	}
	srv.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("socket not removed: %v", err)
	}
}
