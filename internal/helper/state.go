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
	Name    string       `json:"name"`
	Output  string       `json:"output,omitempty"`
	Visible bool         `json:"visible"`
	Layout  string       `json:"layout"`
	Params  LayoutParams `json:"params"`
	Windows []uint64     `json:"windows"`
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

// Window mirrors the relevant fields of core.WindowSnapshot.
type Window struct {
	ID         uint64 `json:"id"`
	AppID      string `json:"app_id,omitempty"`
	Title      string `json:"title,omitempty"`
	Workspace  string `json:"workspace"`
	Floating   bool   `json:"floating,omitempty"`
	Fullscreen bool   `json:"fullscreen,omitempty"`
	Parent     uint64 `json:"parent,omitempty"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Focused    bool   `json:"focused"`
	PID        int    `json:"pid,omitempty"`
	Identifier string `json:"identifier,omitempty"`
	// Per-window rule properties saved/restored with the session.
	Sticky               bool    `json:"sticky,omitempty"`
	Scratchpad           string  `json:"scratchpad,omitempty"`
	DecorationOverride   string  `json:"decoration_override,omitempty"`
	BorderWidthOverride  *int32  `json:"border_width_override,omitempty"`
	BorderColorFocused   *uint32 `json:"border_color_focused_override,omitempty"`
	BorderColorUnfocused *uint32 `json:"border_color_unfocused_override,omitempty"`
	BorderColorUrgent    *uint32 `json:"border_color_urgent_override,omitempty"`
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
	type item struct {
		name string
		x    int
	}
	items := make([]item, 0, len(outputs))
	for _, o := range outputs {
		if o.Name != "" {
			items = append(items, item{name: o.Name, x: o.X})
		}
	}
	if len(items) == 0 {
		return "", ""
	}
	for _, it := range items {
		if strings.HasPrefix(it.name, "HDMI") {
			primary = it.name
			break
		}
	}
	if primary == "" {
		best := items[0]
		for _, it := range items[1:] {
			if it.x < best.x {
				best = it
			}
		}
		primary = best.name
	}

	others := make([]string, 0, len(items))
	for _, it := range items {
		if it.name != primary {
			others = append(others, it.name)
		}
	}
	for _, name := range others {
		if strings.HasPrefix(name, "DP") {
			secondary = name
			break
		}
	}
	if secondary == "" && len(others) > 0 {
		secondary = others[0]
	}
	if secondary == "" {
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
