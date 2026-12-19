package helper

import (
	"testing"
)

func TestPickOutputs(t *testing.T) {
	cases := []struct {
		name      string
		outs      []Output
		primary   string
		secondary string
	}{
		{
			name: "hdmi primary dp secondary",
			outs: []Output{
				{Name: "DP-3", X: 1920},
				{Name: "HDMI-A-1", X: 0},
				{Name: "DP-4", X: 3840},
			},
			primary:   "HDMI-A-1",
			secondary: "DP-3",
		},
		{
			name: "no hdmi leftmost primary",
			outs: []Output{
				{Name: "eDP-1", X: 100},
				{Name: "DP-2", X: 0},
				{Name: "DP-1", X: 0},
			},
			primary:   "DP-2",
			secondary: "DP-1",
		},
		{
			name: "single output is both",
			outs: []Output{
				{Name: "eDP-1", X: 0},
			},
			primary:   "eDP-1",
			secondary: "eDP-1",
		},
		{
			name: "non dp other becomes secondary",
			outs: []Output{
				{Name: "HDMI-A-1", X: 0},
				{Name: "DVI-I-1", X: 1920},
			},
			primary:   "HDMI-A-1",
			secondary: "DVI-I-1",
		},
		{
			name: "empty",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, s := PickOutputs(tc.outs)
			if p != tc.primary || s != tc.secondary {
				t.Errorf("PickOutputs = (%q,%q), want (%q,%q)", p, s, tc.primary, tc.secondary)
			}
		})
	}
}

func TestRangeFor(t *testing.T) {
	if lo, hi := RangeFor("DP-3", "HDMI-A-1", "DP-3"); lo != 11 || hi != 20 {
		t.Errorf("secondary range = %d-%d", lo, hi)
	}
	if lo, hi := RangeFor("HDMI-A-1", "HDMI-A-1", "DP-3"); lo != 1 || hi != 10 {
		t.Errorf("primary range = %d-%d", lo, hi)
	}
	if lo, hi := RangeFor("DP-3", "DP-3", "DP-3"); lo != 1 || hi != 10 {
		t.Errorf("single output range = %d-%d", lo, hi)
	}
}

func TestParseOutputsAndState(t *testing.T) {
	outs, err := ParseOutputs([]byte(`[
		{"name":"HDMI-A-1","x":0,"y":0,"width":1920,"height":1080,"workspace":"2","focused":true},
		{"name":"","x":1},
		{"name":"DP-3","x":1920,"y":0,"width":1920,"height":1080,"workspace":"11","focused":false}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != 2 || outs[0].Name != "HDMI-A-1" || !outs[0].Focused || outs[0].Workspace != "2" {
		t.Errorf("outs = %+v", outs)
	}
	outsNull, err := ParseOutputs([]byte(`null`))
	if err != nil || len(outsNull) != 0 {
		t.Errorf("null outputs = %v, %v", outsNull, err)
	}

	st := ParseState([]byte(`{
		"focused_output":"HDMI-A-1",
		"settings":{"focus_follows_cursor":true},
		"outputs":[{"name":"HDMI-A-1","workspace":"2","focused":true}],
		"workspaces":[{"name":"2","layout":"splith","windows":[1,2]}]
	}`))
	if st.FocusedOutput != "HDMI-A-1" || !st.Settings.FocusFollowsCursor {
		t.Errorf("state = %+v", st)
	}
	if len(st.Workspaces) != 1 || len(st.Workspaces[0].Windows) != 2 {
		t.Errorf("workspaces = %+v", st.Workspaces)
	}
}

func TestParseStateWindowsSettingsAndParams(t *testing.T) {
	st := ParseState([]byte(`{
		"mode":"independent",
		"focused_output":"HDMI-A-1",
		"settings":{"focus_follows_cursor":true,"session_restore":true},
		"outputs":[{"name":"HDMI-A-1","workspace":"2"}],
		"workspaces":[{"name":"2","output":"HDMI-A-1","visible":true,"layout":"fibonacci",
			"params":{"main_ratio":0.6,"main_count":2,"main_location":"right"},
			"windows":[1,2]}],
		"windows":[
			{"id":1,"app_id":"kitty","title":"x","workspace":"2","floating":true,
			 "rect":{"x":1},"x":10,"y":20,"width":300,"height":200,
			 "fullscreen":false,"parent":0,"focused":true,"pid":4321,"identifier":"abc"}
		]
	}`))
	if !st.Settings.SessionRestore {
		t.Error("session_restore not parsed")
	}
	if len(st.Windows) != 1 {
		t.Fatalf("windows = %+v", st.Windows)
	}
	w := st.Windows[0]
	if w.ID != 1 || w.AppID != "kitty" || w.Workspace != "2" || !w.Floating || !w.Focused ||
		w.PID != 4321 || w.Identifier != "abc" || w.Width != 300 || w.Height != 200 {
		t.Errorf("window = %+v", w)
	}
	ws := st.Workspaces[0]
	if ws.Params.MainRatio != 0.6 || ws.Params.MainCount != 2 || ws.Params.MainLocation != "right" {
		t.Errorf("params = %+v", ws.Params)
	}
}

func TestCurrentLayout(t *testing.T) {
	st := State{
		FocusedOutput: "HDMI-A-1",
		Outputs: []Output{
			{Name: "HDMI-A-1", Workspace: "1"},
			{Name: "DP-3", Workspace: "11", Focused: true},
		},
		Workspaces: []Workspace{
			{Name: "1", Layout: "fibonacci"},
			{Name: "11", Layout: "tile"},
		},
	}
	if got := CurrentLayout(st); got != "fibonacci" {
		t.Errorf("focused output layout = %q", got)
	}
	st.FocusedOutput = "missing"
	if got := CurrentLayout(st); got != "splith" {
		t.Errorf("fallback focused output tile layout = %q", got)
	}
	st.FocusedOutput = ""
	if got := CurrentLayout(st); got != "splith" {
		t.Errorf("focused flag fallback layout = %q", got)
	}
	st.Outputs[1].Focused = false
	if got := CurrentLayout(st); got != "" {
		t.Errorf("no focused output layout = %q", got)
	}
	if got := CurrentLayout(State{}); got != "" {
		t.Errorf("empty state layout = %q", got)
	}
	st.Workspaces[1].Layout = ""
	st.FocusedOutput = "DP-3"
	if got := CurrentLayout(st); got != "" {
		t.Errorf("empty layout = %q", got)
	}
}
