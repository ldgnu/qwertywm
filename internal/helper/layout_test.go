package helper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSymbols(t *testing.T) {
	want := map[string]string{
		"splith":    "[]=",
		"splitv":    "[V]",
		"stacking":  "><>",
		"tabbed":    "[T]",
		"monocle":   "[M]",
		"fibonacci": "[F]",
		"columns":   "[C]",
		"scroll":    "[S]",
		"floating":  "[~]",
		"tile":      "[]=",
		"unknown":   "[]=",
	}
	for layout, sym := range want {
		if got := SymbolFor(layout); got != sym {
			t.Errorf("SymbolFor(%q) = %q, want %q", layout, got, sym)
		}
	}
}

func TestNextLayoutCycle(t *testing.T) {
	order := []string{
		"fibonacci",
		"splith",
		"splitv",
		"floating",
		"columns",
		"scroll",
		"stacking",
		"tabbed",
		"monocle",
	}
	for i, cur := range order {
		want := order[(i+1)%len(order)]
		if got := NextLayout(cur); got != want {
			t.Errorf("NextLayout(%q) = %q, want %q", cur, got, want)
		}
	}
	if got := NextLayout("tile"); got != "fibonacci" {
		t.Errorf("NextLayout(tile) = %q", got)
	}
	if got := NextLayout(""); got != "fibonacci" {
		t.Errorf("NextLayout(empty) = %q", got)
	}
}

type renderedLayout struct {
	Text    string `json:"text"`
	Tooltip string `json:"tooltip"`
	Class   string `json:"class"`
}

func TestRenderLayout(t *testing.T) {
	st := State{
		FocusedOutput: "HDMI-A-1",
		Outputs:       []Output{{Name: "HDMI-A-1", Workspace: "1", Focused: true}},
		Workspaces:    []Workspace{{Name: "1", Layout: "fibonacci"}},
	}
	raw := RenderLayout(&st, "#abcdef")
	if strings.Contains(raw, `\u003c`) {
		t.Errorf("HTML escaped output: %s", raw)
	}
	var r renderedLayout
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("invalid json %q: %v", raw, err)
	}
	if r.Text != `<span foreground="#abcdef">[F]</span>` {
		t.Errorf("text = %q", r.Text)
	}
	if r.Tooltip != "<b>Layout</b> fibonacci\nclick: ciclar layout" {
		t.Errorf("tooltip = %q", r.Tooltip)
	}
	if r.Class != "layout" {
		t.Errorf("class = %q", r.Class)
	}

	emptyRaw := RenderLayout(nil, "")
	if strings.Contains(emptyRaw, `\u003c`) {
		t.Errorf("empty escaped: %s", emptyRaw)
	}
	var e renderedLayout
	if err := json.Unmarshal([]byte(emptyRaw), &e); err != nil {
		t.Fatal(err)
	}
	if e.Text != "" || e.Tooltip != "" || e.Class != "layout" {
		t.Errorf("empty render = %+v", e)
	}
	if got := RenderLayout(&State{}, "#fff"); got != RenderLayout(nil, "") {
		t.Errorf("state with no layout = %s", got)
	}
}

func TestLoadColorsFG(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "colors.json")
	if err := os.WriteFile(p, []byte(`{"fg":"#123456","dim":"#888888"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadColorsFG(p); got != "#123456" {
		t.Errorf("fg = %q", got)
	}
	if got := LoadColorsFG(filepath.Join(dir, "missing.json")); got != DefaultLayoutFG {
		t.Errorf("missing fg = %q", got)
	}
	if err := os.WriteFile(p, []byte(`{"fg":""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadColorsFG(p); got != DefaultLayoutFG {
		t.Errorf("empty fg = %q", got)
	}
}
