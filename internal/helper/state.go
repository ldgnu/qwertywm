// Package helper implements the pure logic and daemon plumbing for
// qwertywm-helper: a single Go helper process replacing the high-memory
// Python helpers (swayipc bridge, hotplug watcher, workspace router,
// layout indicator, monitor config applier) with one shared subscribe
// connection to qwertywm.
package helper

import (
	"encoding/json"
	"strings"
)

// State is the subset of qwertywm's snapshot needed by the helper.
type State struct {
	Mode          string      `json:"mode,omitempty"`
	FocusedOutput string      `json:"focused_output,omitempty"`
	FocusedWindow uint64      `json:"focused_window,omitempty"`
	Settings      Settings    `json:"settings"`
	Outputs       []Output    `json:"outputs"`
	Workspaces    []Workspace `json:"workspaces"`
	Windows       []Window    `json:"windows"`
}

// Settings holds the snapshot settings the helper cares about.
type Settings struct {
	FocusFollowsCursor bool `json:"focus_follows_cursor"`
	SessionRestore     bool `json:"session_restore"`
}

// Output mirrors the relevant fields of core.OutputSnapshot.
type Output struct {
	Name      string `json:"name"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Workspace string `json:"workspace"`
	Focused   bool   `json:"focused"`
}

// Workspace mirrors the relevant fields of core.WorkspaceSnapshot.
type Workspace struct {
	Name          string       `json:"name"`
	Output        string       `json:"output,omitempty"`
	Visible       bool         `json:"visible"`
	Layout        string       `json:"layout"`
	Params        LayoutParams `json:"params"`
	Windows       []uint64     `json:"windows"`
	Focus         int          `json:"focus,omitempty"`
	FocusedWindow uint64       `json:"focused_window,omitempty"`
}

// LayoutParams mirrors the workspace layout parameters in the snapshot.
type LayoutParams struct {
	MainRatio    float64 `json:"main_ratio,omitempty"`
	MainCount    int     `json:"main_count,omitempty"`
	MainLocation string  `json:"main_location,omitempty"`
	InnerGap     int32   `json:"inner_gap,omitempty"`
	OuterGap     int32   `json:"outer_gap,omitempty"`
	SmartGaps    bool    `json:"smart_gaps,omitempty"`
}

// WindowRect mirrors core.RectSnapshot for the floating rect.
type WindowRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Window mirrors the relevant fields of core.WindowSnapshot.
type Window struct {
	ID         uint64      `json:"id"`
	AppID      string      `json:"app_id,omitempty"`
	Title      string      `json:"title,omitempty"`
	Workspace  string      `json:"workspace"`
	Floating   bool        `json:"floating,omitempty"`
	Fullscreen bool        `json:"fullscreen,omitempty"`
	Parent     uint64      `json:"parent,omitempty"`
	X          int         `json:"x"`
	Y          int         `json:"y"`
	Width      int         `json:"width"`
	Height     int         `json:"height"`
	FloatRect  *WindowRect `json:"float_rect,omitempty"`
	Focused    bool        `json:"focused"`
	PID        int         `json:"pid,omitempty"`
	Identifier string      `json:"identifier,omitempty"`
	// Scratchpad is the scratchpad name the window belongs to, if any.
	Scratchpad string `json:"scratchpad,omitempty"`
}

// ParseState decodes a raw qwertywm state snapshot. Invalid or null JSON
// yields a zero State; callers that need strictness should unmarshal
// themselves.
func ParseState(raw []byte) State {
	var st State
	if len(raw) == 0 || string(raw) == "null" {
		return st
	}
	_ = json.Unmarshal(raw, &st)
	return st
}

// ParseOutputs decodes the output of "get outputs" and drops entries with
// an empty name, matching the Python helpers.
func ParseOutputs(data []byte) ([]Output, error) {
	var raw []Output
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	outs := make([]Output, 0, len(raw))
	for _, o := range raw {
		if o.Name != "" {
			outs = append(outs, o)
		}
	}
	return outs, nil
}

// PickOutputs chooses the primary and secondary outputs using the same
// convention as the Python helpers: primary is the first HDMI output,
// otherwise the leftmost output (lowest x); secondary is the first
// non-primary DP output, otherwise the first other output, otherwise the
// primary itself.
func PickOutputs(outputs []Output) (primary, secondary string) {
	// Scan without intermediate slices: primary is the first HDMI named
	// output, otherwise the leftmost named output (first on ties).
	hasPrimary := false
	bestX := 0
	for _, o := range outputs {
		if o.Name == "" {
			continue
		}
		if strings.HasPrefix(o.Name, "HDMI") {
			primary = o.Name
			break
		}
		if !hasPrimary || o.X < bestX {
			primary = o.Name
			bestX = o.X
			hasPrimary = true
		}
	}
	if primary == "" {
		return "", ""
	}
	var firstOther, firstDP string
	for _, o := range outputs {
		if o.Name == "" || o.Name == primary {
			continue
		}
		if firstOther == "" {
			firstOther = o.Name
		}
		if firstDP == "" && strings.HasPrefix(o.Name, "DP") {
			firstDP = o.Name
		}
	}
	if firstDP != "" {
		secondary = firstDP
	} else if firstOther != "" {
		secondary = firstOther
	} else {
		secondary = primary
	}
	return primary, secondary
}

// RangeFor returns the workspace number range owned by an output:
// secondary gets 11-20, everything else gets 1-10.
func RangeFor(name, primary, secondary string) (lo, hi int) {
	if secondary != "" && secondary != primary && name == secondary {
		return 11, 20
	}
	return 1, 10
}

// FocusedName returns the name of the focused output, or the first output
// when none is marked focused, matching the Python helper.
func FocusedName(outs []Output) string {
	for _, o := range outs {
		if o.Focused {
			return o.Name
		}
	}
	if len(outs) > 0 {
		return outs[0].Name
	}
	return ""
}
