package helper

import (
	"os"
	"strings"
	"testing"
)

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func TestHotplugBaselineAndSynthetic(t *testing.T) {
	st := State{
		FocusedOutput: "HDMI-A-1",
		Outputs: []Output{
			{Name: "HDMI-A-1", X: 0, Focused: true},
		},
	}
	res := HotplugStep(st, nil, "")
	if res.Trigger || !res.Known["HDMI-A-1"] || res.PrevFocused != "HDMI-A-1" {
		t.Errorf("baseline = %+v", res)
	}

	// Synthetic-only added is ignored but known is updated.
	st2 := st
	st2.Outputs = append(append([]Output(nil), st.Outputs...), Output{Name: "output-1"})
	res2 := HotplugStep(st2, res.Known, res.PrevFocused)
	if res2.Trigger || !res2.Known["output-1"] || len(res2.Added) != 1 || res2.Added[0] != "output-1" {
		t.Errorf("synthetic = %+v", res2)
	}
}

func TestHotplugRealAddedSecondaryView11(t *testing.T) {
	known := map[string]bool{"HDMI-A-1": true}
	st := State{
		FocusedOutput: "DP-3",
		Outputs: []Output{
			{Name: "HDMI-A-1", X: 0},
			{Name: "DP-3", X: 1920, Focused: true},
		},
	}
	res := HotplugStep(st, known, "HDMI-A-1")
	if !res.Trigger {
		t.Fatalf("expected trigger: %+v", res)
	}
	if strings.Join(res.Added, ",") != "DP-3" {
		t.Errorf("added = %v", res.Added)
	}
	if len(res.Views) != 1 || res.Views[0].Output != "DP-3" || res.Views[0].WS != "11" {
		t.Errorf("views = %+v", res.Views)
	}
	if res.Restore != "HDMI-A-1" {
		t.Errorf("restore = %q", res.Restore)
	}
	if res.PrevFocused != "DP-3" {
		t.Errorf("prevFocused = %q", res.PrevFocused)
	}
}

func TestHotplugRealAddedPrimaryView1(t *testing.T) {
	known := map[string]bool{"DP-3": true}
	st := State{
		FocusedOutput: "HDMI-A-1",
		Outputs: []Output{
			{Name: "DP-3", X: 1920},
			{Name: "HDMI-A-1", X: 0, Focused: true},
		},
	}
	res := HotplugStep(st, known, "DP-3")
	if !res.Trigger || len(res.Views) != 1 || res.Views[0].Output != "HDMI-A-1" || res.Views[0].WS != "1" {
		t.Errorf("res = %+v", res)
	}
	if res.Restore != "DP-3" {
		t.Errorf("restore = %q", res.Restore)
	}

	// Previous focus disappeared: restore falls back to primary.
	st.Outputs = []Output{{Name: "HDMI-A-1", X: 0, Focused: true}}
	known2 := map[string]bool{"DP-3": true}
	res2 := HotplugStep(st, known2, "DP-3")
	if res2.Restore != "HDMI-A-1" {
		t.Errorf("restore fallback = %q", res2.Restore)
	}
}

func TestHotplugRemovalOnlyAndSyntheticPlusReal(t *testing.T) {
	known := map[string]bool{"HDMI-A-1": true, "DP-3": true}
	st := State{
		FocusedOutput: "HDMI-A-1",
		Outputs:       []Output{{Name: "HDMI-A-1", X: 0}},
	}
	res := HotplugStep(st, known, "DP-3")
	if res.Trigger || len(res.Removed) != 1 || res.Removed[0] != "DP-3" || res.Known["DP-3"] {
		t.Errorf("removal = %+v", res)
	}
	if res.PrevFocused != "HDMI-A-1" {
		t.Errorf("prevFocused = %q", res.PrevFocused)
	}

	known = map[string]bool{"HDMI-A-1": true}
	st.Outputs = []Output{
		{Name: "HDMI-A-1", X: 0, Focused: true},
		{Name: "output-2", X: 3840},
		{Name: "DP-3", X: 1920},
	}
	res = HotplugStep(st, known, "HDMI-A-1")
	if !res.Trigger {
		t.Fatalf("expected trigger with real+synthetic: %+v", res)
	}
	if len(res.Views) != 1 || res.Views[0].Output != "DP-3" {
		t.Errorf("views = %+v", res.Views)
	}
}

func TestIsSyntheticOutput(t *testing.T) {
	for _, n := range []string{"output-0", "output-12"} {
		if !IsSyntheticOutput(n) {
			t.Errorf("%q should be synthetic", n)
		}
	}
	for _, n := range []string{"output-", "output-x", "HDMI-A-1", "DP-3", "output-1-2"} {
		if IsSyntheticOutput(n) {
			t.Errorf("%q should not be synthetic", n)
		}
	}
}
