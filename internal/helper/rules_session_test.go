package helper

import (
	"testing"
	"time"
)

func TestRestoreWindowArgsIncludeRuleProperties(t *testing.T) {
	bw := int32(4)
	cf := uint32(0xff0000ff)
	cu := uint32(0x00ff00ff)
	sw := SessionWindow{
		AppID: "foot", Workspace: "2", Floating: false, Sticky: true,
		Scratchpad: "notes", Decoration: "ssd",
		BorderWidth: &bw, BorderColorFocused: &cf, BorderColorUnfocused: &cu,
	}
	args := restoreWindowArgs(7, sw)
	got := ""
	for _, a := range args {
		got += a + " "
	}
	for _, want := range []string{
		"restore-window 7 ",
		"workspace 2",
		"tiled",
		"sticky on",
		"scratchpad notes",
		"decoration ssd",
		"border-width 4",
		"border-color-focused 0xff0000ff",
		"border-color-unfocused 0x00ff00ff",
	} {
		if !containsSub(got, want) {
			t.Errorf("args %q missing %q", got, want)
		}
	}
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestBuildSessionCapturesRuleProperties(t *testing.T) {
	bw := int32(3)
	cf := uint32(0xff0000ff)
	st := State{
		Outputs:    []Output{{Name: "HDMI-A-1", Workspace: "1", Focused: true}},
		Workspaces: []Workspace{{Name: "1", Output: "HDMI-A-1", Visible: true, Layout: "splith"}},
		Windows: []Window{{
			ID: 1, AppID: "foot", Title: "term", Workspace: "1", Width: 800, Height: 600,
			Sticky: true, Scratchpad: "notes", DecorationOverride: "ssd",
			BorderWidthOverride: &bw, BorderColorFocused: &cf,
		}},
	}
	s := BuildSession(st, newFakeProc(), SessionOptions{Now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), Home: "/home/u", SelfPID: 999})
	if len(s.Windows) != 1 {
		t.Fatalf("windows = %d, want 1", len(s.Windows))
	}
	w := s.Windows[0]
	if !w.Sticky || w.Scratchpad != "notes" || w.Decoration != "ssd" {
		t.Errorf("captured props: sticky=%v scratchpad=%q decoration=%q", w.Sticky, w.Scratchpad, w.Decoration)
	}
	if w.BorderWidth == nil || *w.BorderWidth != 3 || w.BorderColorFocused == nil || *w.BorderColorFocused != 0xff0000ff {
		t.Errorf("captured border overrides: %v %v", w.BorderWidth, w.BorderColorFocused)
	}
	// Sanitize keeps valid values and drops invalid ones.
	bad := int32(-1)
	w2 := w
	w2.BorderWidth = &bad
	clean, _ := SanitizeSession(Session{Version: SessionVersion, Windows: []SessionWindow{w2}})
	if len(clean.Windows) != 1 || clean.Windows[0].BorderWidth != nil {
		t.Errorf("sanitize kept invalid border width")
	}
}
