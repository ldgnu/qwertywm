package helper

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"qwertywm/ipc"
)

type fakeCommand struct {
	mu          sync.Mutex
	calls       [][]string
	outputs     []Output
	state       State
	failOutputs bool
}

func newFakeCommand(outputs ...Output) *fakeCommand {
	cp := make([]Output, len(outputs))
	copy(cp, outputs)
	return &fakeCommand{outputs: cp}
}

func (f *fakeCommand) Command(args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string(nil), args...))
	if len(args) == 0 {
		return "", errors.New("empty command")
	}
	switch args[0] {
	case "get":
		if len(args) > 1 && args[1] == "outputs" {
			if f.failOutputs {
				return "", errors.New("ipc unavailable")
			}
			b, _ := json.Marshal(f.outputs)
			return string(b), nil
		}
		if len(args) > 1 && args[1] == "state" {
			b, _ := json.Marshal(f.state)
			return string(b), nil
		}
	case "focus-output":
		if len(args) > 1 {
			for i := range f.outputs {
				f.outputs[i].Focused = f.outputs[i].Name == args[1]
			}
		}
	case "view":
		if len(args) > 1 {
			ns := args[1]
			target := ""
			for _, o := range f.outputs {
				if o.Focused {
					target = o.Name
				}
			}
			if target != "" {
				other := ""
				for _, o := range f.outputs {
					if o.Workspace == ns && o.Name != target {
						other = o.Name
						break
					}
				}
				if other != "" {
					for i := range f.outputs {
						f.outputs[i].Focused = f.outputs[i].Name == other
					}
				} else {
					for i := range f.outputs {
						if f.outputs[i].Name == target {
							f.outputs[i].Workspace = ns
						}
					}
				}
			}
		}
	}
	return "", nil
}

func (f *fakeCommand) snapshotCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	for i, c := range f.calls {
		out[i] = strings.Join(c, " ")
	}
	return out
}

func (f *fakeCommand) hasCall(want string) bool {
	for _, c := range f.snapshotCalls() {
		if c == want {
			return true
		}
	}
	return false
}

func hasCallWithPrefix(calls []string, prefix string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

type testHelperReply struct {
	OK      bool            `json:"ok"`
	Error   string          `json:"error,omitempty"`
	State   json.RawMessage `json:"state,omitempty"`
	Next    string          `json:"next,omitempty"`
	Focused *bool           `json:"focused,omitempty"`
}

func startTestDaemon(t *testing.T, cfg DaemonConfig) (*Daemon, string) {
	t.Helper()
	dir := shortTempDir(t)
	if cfg.HelperSock == "" {
		cfg.HelperSock = filepath.Join(dir, "helper.sock")
	}
	if cfg.SwayIPCSock == "" {
		cfg.SwayIPCSock = filepath.Join(dir, "sway.sock")
	}
	if cfg.IPCPath == "" {
		cfg.IPCPath = filepath.Join(dir, "no-ipc.sock")
	}
	if cfg.HotplugDelay == 0 {
		cfg.HotplugDelay = -1
	}
	if cfg.HotplugLogPath == "" {
		cfg.HotplugLogPath = filepath.Join(dir, "hotplug.log")
	}
	if cfg.SubscribeRetryMin == 0 {
		cfg.SubscribeRetryMin = 25 * time.Millisecond
	}
	if cfg.SubscribeRetryMax == 0 {
		cfg.SubscribeRetryMax = 50 * time.Millisecond
	}
	if cfg.MonitorsApply == nil {
		cfg.MonitorsApply = func() error { return nil }
	}
	d := NewDaemon(cfg)
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, dir
}

func dialHelperSocket(t *testing.T, d *Daemon) net.Conn {
	t.Helper()
	conn, err := net.Dial("unix", d.cfg.HelperSock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return conn
}

func helperRequest(t *testing.T, conn net.Conn, req any) testHelperReply {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var rep testHelperReply
	if err := json.Unmarshal(line, &rep); err != nil {
		t.Fatalf("reply %q: %v", line, err)
	}
	return rep
}

const daemonTestState = `{
  "focused_output":"HDMI-A-1",
  "settings":{"focus_follows_cursor":true},
  "outputs":[
    {"name":"HDMI-A-1","x":0,"y":0,"width":1920,"height":1080,"workspace":"1","focused":true},
    {"name":"DP-3","x":1920,"y":0,"width":1920,"height":1080,"workspace":"11","focused":false}
  ],
  "workspaces":[
    {"name":"1","layout":"fibonacci","windows":[]},
    {"name":"11","layout":"tabbed","windows":[]}
  ]
}`

func TestDaemonNoState(t *testing.T) {
	fake := newFakeCommand()
	d, _ := startTestDaemon(t, DaemonConfig{Command: fake.Command})
	conn := dialHelperSocket(t, d)
	rep := helperRequest(t, conn, map[string]any{"op": "state"})
	if !rep.OK || string(rep.State) != "null" {
		t.Errorf("state reply = %+v raw=%s", rep, rep.State)
	}
	// subscribe initial line is null too.
	sub := dialHelperSocket(t, d)
	if _, err := sub.Write([]byte("{\"op\":\"subscribe\"}\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(sub).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	if string(line) != "{\"ok\":true,\"state\":null}\n" {
		t.Errorf("subscribe initial = %q", line)
	}
}

func TestDaemonHelperOps(t *testing.T) {
	fake := newFakeCommand(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "11"},
	)
	d, _ := startTestDaemon(t, DaemonConfig{Command: fake.Command})
	d.applyState([]byte(daemonTestState))

	conn := dialHelperSocket(t, d)

	rep := helperRequest(t, conn, map[string]any{"op": "state"})
	if !rep.OK || len(rep.State) == 0 {
		t.Fatalf("state reply = %+v", rep)
	}
	var st State
	if err := json.Unmarshal(rep.State, &st); err != nil {
		t.Fatal(err)
	}
	if st.FocusedOutput != "HDMI-A-1" || !st.Settings.FocusFollowsCursor {
		t.Errorf("state = %+v", st)
	}

	// pointer-focus executes focus-output when focus_follows_cursor=true.
	rep = helperRequest(t, conn, map[string]any{"op": "pointer-focus", "name": "DP-3"})
	if !rep.OK || rep.Focused == nil || !*rep.Focused {
		t.Errorf("pointer-focus = %+v", rep)
	}
	if !fake.hasCall("focus-output DP-3") {
		t.Errorf("calls = %v", fake.snapshotCalls())
	}

	// With focus_follows_cursor=false no command is sent.
	d.applyState([]byte(strings.Replace(daemonTestState, `"focus_follows_cursor":true`, `"focus_follows_cursor":false`, 1)))
	before := len(fake.snapshotCalls())
	rep = helperRequest(t, conn, map[string]any{"op": "pointer-focus", "name": "DP-3"})
	if !rep.OK || rep.Focused == nil || *rep.Focused {
		t.Errorf("pointer-focus disabled = %+v", rep)
	}
	if len(fake.snapshotCalls()) != before {
		t.Errorf("disabled pointer-focus ran command: %v", fake.snapshotCalls()[before:])
	}

	// cycle-layout uses cached focused_output layout: fibonacci -> splith.
	rep = helperRequest(t, conn, map[string]any{"op": "cycle-layout"})
	if !rep.OK || rep.Next != "splith" {
		t.Errorf("cycle layout = %+v", rep)
	}
	if !fake.hasCall("layout splith") {
		t.Errorf("calls = %v", fake.snapshotCalls())
	}
	// Unknown layout cycles to fibonacci.
	d.applyState([]byte(strings.Replace(daemonTestState, `"layout":"fibonacci"`, `"layout":"weird"`, 1)))
	rep = helperRequest(t, conn, map[string]any{"op": "cycle-layout"})
	if !rep.OK || rep.Next != "fibonacci" {
		t.Errorf("cycle unknown layout = %+v", rep)
	}

	// ws ops through fresh fake outputs + commands.
	fake.mu.Lock()
	fake.outputs = []Output{
		{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		{Name: "DP-3", Workspace: "11"},
	}
	fake.mu.Unlock()

	rep = helperRequest(t, conn, map[string]any{"op": "ws", "action": "view", "n": 3})
	if !rep.OK {
		t.Errorf("ws view = %+v", rep)
	}
	calls := fake.snapshotCalls()
	if !hasCallWithPrefix(calls, "focus-output HDMI-A-1") || !hasCallWithPrefix(calls, "view 3") {
		t.Errorf("ws view calls = %v", calls)
	}

	rep = helperRequest(t, conn, map[string]any{"op": "ws", "action": "send", "n": 5})
	if !rep.OK || !fake.hasCall("send 5") {
		t.Errorf("ws send = %+v calls=%v", rep, fake.snapshotCalls())
	}

	rep = helperRequest(t, conn, map[string]any{"op": "ws", "action": "move", "n": 7})
	if !rep.OK || !fake.hasCall("send 7") || !fake.hasCall("view 7") {
		t.Errorf("ws move = %+v calls=%v", rep, fake.snapshotCalls())
	}

	// Focused output now shows workspace 7; cycle next -> 8.
	rep = helperRequest(t, conn, map[string]any{"op": "ws", "action": "cycle", "dir": "next"})
	if !rep.OK || !fake.hasCall("view 8") {
		t.Errorf("ws cycle = %+v calls=%v", rep, fake.snapshotCalls())
	}

	rep = helperRequest(t, conn, map[string]any{"op": "ws", "action": "view", "n": 21})
	if rep.OK {
		t.Errorf("invalid ws view succeeded: %+v", rep)
	}
	rep = helperRequest(t, conn, map[string]any{"op": "bogus"})
	if rep.OK || rep.Error == "" {
		t.Errorf("unknown op = %+v", rep)
	}
}

func TestDaemonSubscribeStream(t *testing.T) {
	fake := newFakeCommand(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "11"},
	)
	d, _ := startTestDaemon(t, DaemonConfig{Command: fake.Command})
	d.applyState([]byte(daemonTestState))

	sub := dialHelperSocket(t, d)
	if _, err := sub.Write([]byte("{\"op\":\"subscribe\"}\n")); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(sub)
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var rep testHelperReply
	if err := json.Unmarshal(line, &rep); err != nil || !rep.OK || len(rep.State) == 0 {
		t.Fatalf("initial subscribe line = %q err=%v", line, err)
	}

	updated := strings.Replace(daemonTestState, `"focused_output":"HDMI-A-1"`, `"focused_output":"DP-3"`, 1)
	d.applyState([]byte(updated))
	line, err = r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var rep2 testHelperReply
	if err := json.Unmarshal(line, &rep2); err != nil {
		t.Fatal(err)
	}
	var st State
	if err := json.Unmarshal(rep2.State, &st); err != nil {
		t.Fatal(err)
	}
	if st.FocusedOutput != "DP-3" {
		t.Errorf("streamed state = %+v", st)
	}
}

func TestDaemonI3AndHotplug(t *testing.T) {
	fake := newFakeCommand(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "11"},
	)
	var applyMu sync.Mutex
	applyCount := 0
	applyCh := make(chan struct{}, 4)
	d, _ := startTestDaemon(t, DaemonConfig{
		Command: fake.Command,
		MonitorsApply: func() error {
			applyMu.Lock()
			applyCount++
			applyMu.Unlock()
			select {
			case applyCh <- struct{}{}:
			default:
			}
			return nil
		},
	})

	initial := `{
	  "focused_output":"HDMI-A-1",
	  "outputs":[
	    {"name":"HDMI-A-1","x":0,"y":0,"width":1920,"height":1080,"workspace":"1","focused":true}
	  ],
	  "workspaces":[
	    {"name":"1","layout":"splith","windows":[1,2]}
	  ]
	}`
	d.applyState([]byte(initial))

	conn, err := net.Dial("unix", d.cfg.SwayIPCSock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	// GET_TREE through the daemon.
	if _, err := conn.Write(EncodeI3Message(I3TypeGetTree, nil)); err != nil {
		t.Fatal(err)
	}
	rt, pl, err := ReadI3Message(conn)
	if err != nil {
		t.Fatal(err)
	}
	if rt != I3TypeGetTree {
		t.Errorf("tree type = %d", rt)
	}
	var tree map[string]any
	if err := json.Unmarshal(pl, &tree); err != nil {
		t.Fatalf("tree = %q: %v", pl, err)
	}
	outs := tree["nodes"].([]any)
	if len(outs) != 1 || outs[0].(map[string]any)["name"] != "HDMI-A-1" {
		t.Errorf("tree outputs = %v", outs)
	}
	wsNodes := outs[0].(map[string]any)["nodes"].([]any)
	if len(wsNodes) != 1 || len(wsNodes[0].(map[string]any)["nodes"].([]any)) != 2 {
		t.Errorf("ws nodes = %v", wsNodes)
	}

	// SUBSCRIBE and event broadcast on state update.
	subConn, err := net.Dial("unix", d.cfg.SwayIPCSock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { subConn.Close() })
	_ = subConn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := subConn.Write(EncodeI3Message(I3TypeSubscribe, nil)); err != nil {
		t.Fatal(err)
	}
	rt, pl, err = ReadI3Message(subConn)
	if err != nil {
		t.Fatal(err)
	}
	if rt != I3TypeSubscribe || string(pl) != `{"success": true}` {
		t.Errorf("subscribe reply = %d %q", rt, pl)
	}

	// RUN_COMMAND workspace view via daemon internal routing.
	if _, err := conn.Write(EncodeI3Message(I3TypeRunCommand, []byte(`"workspace number 4"`))); err != nil {
		t.Fatal(err)
	}
	rt, pl, err = ReadI3Message(conn)
	if err != nil {
		t.Fatal(err)
	}
	if rt != I3TypeRunCommand || string(pl) != `[{"success": true}]` {
		t.Errorf("run command = %d %q", rt, pl)
	}
	if !fake.hasCall("view 4") {
		t.Errorf("i3 run commands = %v", fake.snapshotCalls())
	}

	// State change triggers i3 event.
	sameOutputsTabbed := strings.Replace(initial, `"layout":"splith"`, `"layout":"tabbed"`, 1)
	d.applyState([]byte(sameOutputsTabbed))
	rt, pl, err = ReadI3Message(subConn)
	if err != nil {
		t.Fatal(err)
	}
	if rt != I3EventType || string(pl) != `{"change":"focus","current":{},"old":{}}` {
		t.Errorf("event = %d %q", rt, pl)
	}

	// Synthetic-only added output: no monitors apply.
	synthetic := `{
	  "focused_output":"HDMI-A-1",
	  "outputs":[
	    {"name":"HDMI-A-1","x":0,"y":0,"width":1920,"height":1080,"workspace":"4","focused":true},
	    {"name":"output-1","x":1920,"y":0,"width":1920,"height":1080,"workspace":"11"}
	  ],
	  "workspaces":[{"name":"1","layout":"tabbed","windows":[1,2]}]
	}`
	d.applyState([]byte(synthetic))
	time.Sleep(40 * time.Millisecond)
	applyMu.Lock()
	if applyCount != 0 {
		applyMu.Unlock()
		t.Fatalf("synthetic hotplug triggered monitors apply %d times", applyCount)
	}
	applyMu.Unlock()

	// Real added DP-3: monitors apply, view 11 on secondary, restore focus.
	realAdded := `{
	  "focused_output":"HDMI-A-1",
	  "outputs":[
	    {"name":"HDMI-A-1","x":0,"y":0,"width":1920,"height":1080,"workspace":"4","focused":true},
	    {"name":"DP-3","x":1920,"y":0,"width":1920,"height":1080,"workspace":"12"}
	  ],
	  "workspaces":[{"name":"1","layout":"tabbed","windows":[1,2]}]
	}`
	d.applyState([]byte(realAdded))
	select {
	case <-applyCh:
	case <-time.After(3 * time.Second):
		t.Fatal("monitors apply was not called for real hotplug")
	}

	logPath := d.cfg.HotplugLogPath
	deadline := time.Now().Add(3 * time.Second)
	var logData string
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(logPath)
		logData = string(b)
		if strings.Contains(logData, "restore focus=HDMI-A-1") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(logData, "hotplug added=DP-3") {
		t.Errorf("hotplug log = %q", logData)
	}
	if !strings.Contains(logData, "restore focus=HDMI-A-1") {
		t.Errorf("hotplug log missing restore = %q", logData)
	}
	calls := fake.snapshotCalls()
	if !hasCallWithPrefix(calls, "focus-output DP-3") || !hasCallWithPrefix(calls, "view 11") {
		t.Errorf("hotplug calls = %v", calls)
	}
	if !hasCallWithPrefix(calls, "focus-output HDMI-A-1") {
		t.Errorf("hotplug restore call missing: %v", calls)
	}
}

func TestDaemonSubscribeFakeIPCReconnect(t *testing.T) {
	dir := shortTempDir(t)
	ipcPath := filepath.Join(dir, "ipc.sock")
	l, err := net.Listen("unix", ipcPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })

	layouts := []string{"fibonacci", "columns"}
	go func() {
		for n := 0; n < 2; n++ {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			br := bufio.NewReader(conn)
			line, err := br.ReadBytes('\n')
			if err != nil {
				conn.Close()
				continue
			}
			var req ipc.Request
			if err := json.Unmarshal(line, &req); err != nil || !req.Subscribe {
				conn.Close()
				continue
			}
			state := fmt.Sprintf(`{"focused_output":"HDMI-A-1","outputs":[{"name":"HDMI-A-1","focused":true,"workspace":"1"}],"workspaces":[{"name":"1","layout":"%s"}]}`, layouts[n])
			ev := `{"event":"state","state":` + state + `}` + "\n"
			_, _ = conn.Write([]byte(ev))
			time.Sleep(60 * time.Millisecond)
			conn.Close()
		}
	}()

	fake := newFakeCommand()
	d, _ := startTestDaemon(t, DaemonConfig{
		Command:           fake.Command,
		IPCPath:           ipcPath,
		SubscribeRetryMin: 20 * time.Millisecond,
		SubscribeRetryMax: 50 * time.Millisecond,
	})

	deadline := time.Now().Add(4 * time.Second)
	gotColumns := false
	for time.Now().Before(deadline) {
		if st, ok := d.currentState(); ok {
			if len(st.Workspaces) > 0 && st.Workspaces[0].Layout == "columns" {
				gotColumns = true
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !gotColumns {
		st, ok := d.currentState()
		t.Fatalf("subscribe reconnect did not deliver second state; state=%+v ok=%v", st, ok)
	}
}
