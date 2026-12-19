package helper

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStableKey(t *testing.T) {
	out := MonitorOutput{
		"name":   "HDMI-A-1",
		"make":   "Hikom Co., Ltd.",
		"model":  " HIKVISION ",
		"serial": "FT7634371",
	}
	if got := StableKey(out); got != "Hikom Co., Ltd. HIKVISION FT7634371" {
		t.Errorf("stable key = %q", got)
	}
	if got := StableKey(MonitorOutput{"name": "DP-3"}); got != "" {
		t.Errorf("empty stable key = %q", got)
	}
	if got := StableKey(MonitorOutput{"make": "A", "model": nil, "serial": ""}); got != "A" {
		t.Errorf("partial stable key = %q", got)
	}
}

func TestConfigFor(t *testing.T) {
	conf := map[string]any{
		"Samsung Electric Company LF27T35 H9VT504958": map[string]any{"mode": "1920x1080@74.973Hz"},
		"HDMI-A-1": map[string]any{"mode": "fallback"},
		"DP-3":     map[string]any{"transform": "90"},
	}
	out := MonitorOutput{
		"name":   "HDMI-A-1",
		"make":   "Samsung Electric Company",
		"model":  "LF27T35",
		"serial": "H9VT504958",
	}
	cfg := ConfigFor(out, conf)
	if cfg == nil || cfg["mode"] != "1920x1080@74.973Hz" {
		t.Errorf("stable key config = %v", cfg)
	}
	cfg = ConfigFor(MonitorOutput{"name": "HDMI-A-1", "make": "unknown"}, conf)
	if cfg == nil || cfg["mode"] != "fallback" {
		t.Errorf("name fallback config = %v", cfg)
	}
	if cfg := ConfigFor(MonitorOutput{"name": "other"}, conf); cfg != nil {
		t.Errorf("missing config = %v", cfg)
	}
}

func TestOutputPosition(t *testing.T) {
	cases := []struct {
		out  MonitorOutput
		want string
	}{
		{MonitorOutput{"position": map[string]any{"x": float64(0), "y": float64(0)}}, "0,0"},
		{MonitorOutput{"position": map[string]any{"x": float64(1920)}}, "1920,0"},
		{MonitorOutput{"position": []any{float64(10), float64(20)}}, "10,20"},
		{MonitorOutput{"position": "1280,0"}, "1280,0"},
		{MonitorOutput{}, "?"},
		{MonitorOutput{"position": nil}, "?"},
	}
	for _, tc := range cases {
		if got := OutputPosition(tc.out); got != tc.want {
			t.Errorf("OutputPosition(%v) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestOutputEnabled(t *testing.T) {
	if !OutputEnabled(MonitorOutput{}) {
		t.Error("missing enabled should default true")
	}
	if OutputEnabled(MonitorOutput{"enabled": false}) {
		t.Error("enabled false")
	}
	if !OutputEnabled(MonitorOutput{"enabled": true}) {
		t.Error("enabled true")
	}
}

type fakeExec struct {
	mu     sync.Mutex
	calls  [][]string
	output func(call int, argv []string) (string, string, int, error)
}

func (f *fakeExec) run(argv []string) (string, string, int, error) {
	f.mu.Lock()
	idx := len(f.calls)
	f.calls = append(f.calls, append([]string(nil), argv...))
	f.mu.Unlock()
	if f.output != nil {
		return f.output(idx, argv)
	}
	return "", "", 0, nil
}

func TestApplyOutput(t *testing.T) {
	fe := &fakeExec{}
	eng := &MonitorsEngine{Exec: fe.run, Stderr: &bytes.Buffer{}}
	out := MonitorOutput{"name": "HDMI-A-1"}
	cfg := map[string]any{
		"mode":      "1920x1080@74.973Hz",
		"position":  "0,0",
		"transform": "normal",
		"scale":     "1",
	}
	if !eng.ApplyOutput(out, cfg) {
		t.Fatal("ApplyOutput failed")
	}
	if len(fe.calls) != 1 {
		t.Fatalf("calls = %v", fe.calls)
	}
	want := "wlr-randr --output HDMI-A-1 --on --mode 1920x1080@74.973Hz --pos 0,0 --transform normal --scale 1"
	if got := strings.Join(fe.calls[0], " "); got != want {
		t.Errorf("cmd = %q, want %q", got, want)
	}
}

func TestApplyOutputOff(t *testing.T) {
	fe := &fakeExec{}
	eng := &MonitorsEngine{Exec: fe.run, Stderr: &bytes.Buffer{}}
	if !eng.ApplyOutput(MonitorOutput{"name": "DP-3"}, map[string]any{"enabled": false}) {
		t.Fatal("off failed")
	}
	want := "wlr-randr --output DP-3 --off"
	if got := strings.Join(fe.calls[0], " "); got != want {
		t.Errorf("cmd = %q", got)
	}
}

func TestApplyOutputRetriesWithoutHz(t *testing.T) {
	fe := &fakeExec{
		output: func(call int, argv []string) (string, string, int, error) {
			if call == 0 {
				return "", "bad mode", 1, nil
			}
			return "", "", 0, nil
		},
	}
	eng := &MonitorsEngine{Exec: fe.run, Stderr: &bytes.Buffer{}}
	cfg := map[string]any{
		"mode":      "1920x1080@75.003Hz",
		"position":  "1920,0",
		"transform": "90",
		"scale":     "1",
	}
	if !eng.ApplyOutput(MonitorOutput{"name": "DP-3"}, cfg) {
		t.Fatal("retry failed")
	}
	if len(fe.calls) != 2 {
		t.Fatalf("calls = %d", len(fe.calls))
	}
	first := strings.Join(fe.calls[0], " ")
	second := strings.Join(fe.calls[1], " ")
	if !strings.Contains(first, "--mode 1920x1080@75.003Hz") {
		t.Errorf("first = %q", first)
	}
	if !strings.Contains(second, "--mode 1920x1080 --pos 1920,0") {
		t.Errorf("second = %q", second)
	}
}

func TestApplyOutputFailureMessage(t *testing.T) {
	fe := &fakeExec{
		output: func(call int, argv []string) (string, string, int, error) {
			return "", "", 1, errors.New("nope")
		},
	}
	var stderr bytes.Buffer
	eng := &MonitorsEngine{Exec: fe.run, Stderr: &stderr}
	if eng.ApplyOutput(MonitorOutput{"name": "HDMI-A-1"}, map[string]any{"mode": "1024x768"}) {
		t.Fatal("expected failure")
	}
	if !strings.Contains(stderr.String(), "qwerty-monitors: falló HDMI-A-1: nope") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestReadOutputsAndList(t *testing.T) {
	jsonOut := `[
		{"name":"HDMI-A-1","make":"Samsung","model":"LF27T35","serial":"H9","enabled":true,"position":{"x":0,"y":0},"transform":"normal","scale":1},
		{"name":"","make":"x"},
		{"name":"DP-3","enabled":false,"position":[1920,0],"transform":"90","scale":"1"}
	]`
	fe := &fakeExec{output: func(call int, argv []string) (string, string, int, error) {
		if strings.Join(argv, " ") == "wlr-randr --json" {
			return jsonOut, "", 0, nil
		}
		return "", "", 1, nil
	}}
	eng := &MonitorsEngine{Exec: fe.run, Stderr: &bytes.Buffer{}}
	outs := eng.ReadOutputs()
	if len(outs) != 2 || outs[0]["name"] != "HDMI-A-1" || outs[1]["name"] != "DP-3" {
		t.Fatalf("outs = %v", outs)
	}
	var buf bytes.Buffer
	if code := eng.List(&buf); code != 0 {
		t.Errorf("list code = %d", code)
	}
	got := buf.String()
	if !strings.Contains(got, "HDMI-A-1") || !strings.Contains(got, "clave=Samsung LF27T35 H9") ||
		!strings.Contains(got, "enabled=yes") || !strings.Contains(got, "position=0,0") ||
		!strings.Contains(got, "transform=normal scale=1") {
		t.Errorf("list = %q", got)
	}
	if !strings.Contains(got, "DP-3") || !strings.Contains(got, "enabled=no") ||
		!strings.Contains(got, "position=1920,0") || !strings.Contains(got, "clave=DP-3") {
		t.Errorf("list second = %q", got)
	}
}

func TestApplyMonitorsWithConf(t *testing.T) {
	dir := t.TempDir()
	confPath := dir + "/monitors.json"
	conf := map[string]any{
		"HDMI-A-1": map[string]any{"mode": "1920x1080@74.973Hz", "position": "0,0"},
		"DP-3":     map[string]any{"enabled": false},
	}
	b, _ := json.Marshal(conf)
	if err := writeFile(confPath, b); err != nil {
		t.Fatal(err)
	}
	randrJSON := `[
		{"name":"HDMI-A-1","enabled":true,"position":{"x":0,"y":0}},
		{"name":"DP-3","enabled":true,"position":{"x":1920,"y":0}}
	]`
	fe := &fakeExec{output: func(call int, argv []string) (string, string, int, error) {
		if len(argv) == 2 && argv[1] == "--json" {
			return randrJSON, "", 0, nil
		}
		return "", "", 0, nil
	}}
	eng := &MonitorsEngine{
		ConfPath: confPath,
		Exec:     fe.run,
		Stderr:   &bytes.Buffer{},
		Sleep:    func(time.Duration) {},
		Now:      time.Now,
	}
	if code := eng.Apply(); code != 0 {
		t.Errorf("code = %d", code)
	}
	foundHdmi, foundDp := false, false
	for _, c := range fe.calls {
		s := strings.Join(c, " ")
		if s == "wlr-randr --output HDMI-A-1 --on --mode 1920x1080@74.973Hz --pos 0,0" {
			foundHdmi = true
		}
		if s == "wlr-randr --output DP-3 --off" {
			foundDp = true
		}
	}
	if !foundHdmi || !foundDp {
		t.Errorf("calls = %v", fe.calls)
	}
}
