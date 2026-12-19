package helper

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
)

// DefaultLayoutFG is used when waybar's colors.json has no usable "fg".
const DefaultLayoutFG = "#ffffff"

// LayoutSymbols maps qwertywm layout names to waybar glyphs.
var LayoutSymbols = map[string]string{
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
}

// LayoutCycleOrder is the order used by "layout --cycle".
var LayoutCycleOrder = []string{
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

// CurrentLayout returns the layout of the workspace on the focused output,
// mapping legacy "tile" to "splith" as the Python indicator did. An empty
// string means no layout could be determined.
func CurrentLayout(state State) string {
	focused := state.FocusedOutput
	var out *Output
	for i := range state.Outputs {
		if state.Outputs[i].Name == focused {
			out = &state.Outputs[i]
			break
		}
	}
	if out == nil {
		for i := range state.Outputs {
			if state.Outputs[i].Focused {
				out = &state.Outputs[i]
				break
			}
		}
	}
	if out == nil {
		return ""
	}
	wsName := out.Workspace
	if wsName == "" {
		return ""
	}
	for _, ws := range state.Workspaces {
		if ws.Name == wsName {
			layout := ws.Layout
			if layout == "" {
				return ""
			}
			if layout == "tile" {
				return "splith"
			}
			return layout
		}
	}
	return ""
}

// SymbolFor returns the waybar symbol for a layout, falling back to "[]=".
func SymbolFor(layout string) string {
	if sym, ok := LayoutSymbols[layout]; ok {
		return sym
	}
	return "[]="
}

// NextLayout returns the next layout in the cycle, or "fibonacci" when the
// current layout is not part of the cycle.
func NextLayout(current string) string {
	for i, l := range LayoutCycleOrder {
		if l == current {
			return LayoutCycleOrder[(i+1)%len(LayoutCycleOrder)]
		}
	}
	return "fibonacci"
}

type layoutOutput struct {
	Text    string `json:"text"`
	Tooltip string `json:"tooltip"`
	Class   string `json:"class"`
}

// marshalNoEscape marshals JSON without escaping HTML characters such as
// the angle brackets in pango markup.
func marshalNoEscape(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "{}"
	}
	return strings.TrimRight(buf.String(), "\n")
}

// MarshalNoEscape exposes compact non-HTML-escaping JSON encoding for the
// helper package.
func MarshalNoEscape(v any) string { return marshalNoEscape(v) }

// RenderLayout renders the waybar custom/layout JSON line for a state.
func RenderLayout(state *State, fg string) string {
	if state == nil {
		return marshalNoEscape(layoutOutput{Class: "layout"})
	}
	layout := CurrentLayout(*state)
	if layout == "" {
		return marshalNoEscape(layoutOutput{Class: "layout"})
	}
	if fg == "" {
		fg = DefaultLayoutFG
	}
	symbol := SymbolFor(layout)
	text := `<span foreground="` + fg + `">` + symbol + `</span>`
	tooltip := "<b>Layout</b> " + layout + "\nclick: ciclar layout"
	return marshalNoEscape(layoutOutput{Text: text, Tooltip: tooltip, Class: "layout"})
}

// LoadColorsFG reads the "fg" color from a waybar colors.json file.
func LoadColorsFG(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultLayoutFG
	}
	var colors map[string]any
	if err := json.Unmarshal(data, &colors); err != nil {
		return DefaultLayoutFG
	}
	if fg, ok := colors["fg"].(string); ok && fg != "" {
		return fg
	}
	return DefaultLayoutFG
}

// DefaultWaybarColorsPath returns ~/.config/waybar/colors.json.
func DefaultWaybarColorsPath() string {
	return homePath(".config/waybar/colors.json")
}
