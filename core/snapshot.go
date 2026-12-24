package core

import (
	"fmt"
	"sort"
)

// Snapshot is a JSON-serializable copy of the model, returned by
// "get state" and friends. It is the scripting surface for bars and tools
// and the oracle for integration tests, so its field names are part of
// weir's public interface — change them deliberately.
type Snapshot struct {
	Mode          WorkspaceMode       `json:"mode"`
	FocusedOutput string              `json:"focused_output,omitempty"`
	FocusedWindow WindowID            `json:"focused_window,omitempty"`
	Settings      SettingsSnapshot    `json:"settings"`
	Outputs       []OutputSnapshot    `json:"outputs"`
	Workspaces    []WorkspaceSnapshot `json:"workspaces"`
	Windows       []WindowSnapshot    `json:"windows"`
	Bindings      []BindingSnapshot   `json:"bindings,omitempty"`
}

// SettingsSnapshot holds the global (non-per-workspace) settings so that
// everything configurable with "set" is also queryable. Colors are
// 0xRRGGBBAA strings to match the format "set" accepts.
type SettingsSnapshot struct {
	BorderWidth          int32      `json:"border_width"`
	BorderColorFocused   string     `json:"border_color_focused"`
	BorderColorUnfocused string     `json:"border_color_unfocused"`
	BorderColorUrgent    string     `json:"border_color_urgent"`
	SmartBorders         bool       `json:"smart_borders"`
	FocusFollowsCursor   bool       `json:"focus_follows_cursor"`
	SessionRestore       bool       `json:"session_restore"`
	DefaultLayout        LayoutName `json:"default_layout"`
	XcursorTheme         string     `json:"xcursor_theme,omitempty"`
	XcursorSize          uint32     `json:"xcursor_size,omitempty"`
}

type BindingSnapshot struct {
	Chord   string   `json:"chord"`
	Pointer bool     `json:"pointer,omitempty"`
	Action  string   `json:"action,omitempty"`
	Command []string `json:"command,omitempty"`
}

type OutputSnapshot struct {
	Name      string `json:"name"`
	X         int32  `json:"x"`
	Y         int32  `json:"y"`
	Width     int32  `json:"width"`
	Height    int32  `json:"height"`
	Workspace string `json:"workspace"`
	Focused   bool   `json:"focused"`
	// Usable is the area windows are arranged within after layer shell
	// surfaces (bars, docks) reserve their exclusive zones. Equal to the
	// output geometry when nothing is reserved.
	Usable RectSnapshot `json:"usable"`
}

type RectSnapshot struct {
	X      int32 `json:"x"`
	Y      int32 `json:"y"`
	Width  int32 `json:"width"`
	Height int32 `json:"height"`
}

type WorkspaceSnapshot struct {
	Name             string        `json:"name"`
	Output           string        `json:"output,omitempty"`
	Visible          bool          `json:"visible"`
	Layout           LayoutName    `json:"layout"`
	Params           LayoutParams  `json:"params"`
	Windows          []WindowID    `json:"windows"`
	Focus            int           `json:"focus"`
	FocusedWindow    WindowID      `json:"focused_window,omitempty"`
	FocusMode        string        `json:"focus_mode,omitempty"`
	FocusedContainer NodeID        `json:"focused_container,omitempty"`
	Floating         []WindowID    `json:"floating,omitempty"`
	Tree             *NodeSnapshot `json:"tree,omitempty"`
}

// NodeSnapshot is the JSON form of a tiling tree node.
type NodeSnapshot struct {
	ID           NodeID         `json:"id"`
	Window       WindowID       `json:"window,omitempty"`
	Axis         string         `json:"axis,omitempty"` // "h" | "v"
	Weight       float64        `json:"weight,omitempty"`
	PendingSplit string         `json:"pending_split,omitempty"`
	Children     []NodeSnapshot `json:"children,omitempty"`
}

func snapshotNode(n *Node, weight float64) NodeSnapshot {
	ns := NodeSnapshot{ID: n.ID, Weight: weight}
	switch n.PendingAxis {
	case AxisHorizontal:
		ns.PendingSplit = "h"
	case AxisVertical:
		ns.PendingSplit = "v"
	}
	if n.Window != 0 {
		ns.Window = n.Window
		return ns
	}
	if n.Axis == AxisVertical {
		ns.Axis = "v"
	} else {
		ns.Axis = "h"
	}
	for i, c := range n.Children {
		var w float64
		if i < len(n.Weights) {
			w = n.Weights[i]
		}
		ns.Children = append(ns.Children, snapshotNode(c, w))
	}
	return ns
}

type WindowSnapshot struct {
	ID         WindowID `json:"id"`
	AppID      string   `json:"app_id,omitempty"`
	Title      string   `json:"title,omitempty"`
	Workspace  string   `json:"workspace"`
	Floating   bool     `json:"floating,omitempty"`
	Fullscreen bool     `json:"fullscreen,omitempty"`
	// Parent and the size hints are reported so "why did/didn't this
	// window float by default" is answerable from get windows.
	Parent    WindowID `json:"parent,omitempty"`
	NodeID    NodeID   `json:"node_id,omitempty"`
	MinWidth  int32    `json:"min_width,omitempty"`
	MinHeight int32    `json:"min_height,omitempty"`
	MaxWidth  int32    `json:"max_width,omitempty"`
	MaxHeight int32    `json:"max_height,omitempty"`
	X         int32    `json:"x"`
	Y         int32    `json:"y"`
	Width     int32    `json:"width"`
	Height    int32    `json:"height"`
	// ActualWidth/Height are the dimensions the client most recently
	// reported, which may differ from the assigned Width/Height (terminal
	// cell snapping, fixed-size windows). Zero until first reported.
	ActualWidth  int32  `json:"actual_width,omitempty"`
	ActualHeight int32  `json:"actual_height,omitempty"`
	Visible      bool   `json:"visible"`
	Focused      bool   `json:"focused"`
	PID          int    `json:"pid,omitempty"`
	Identifier   string `json:"identifier,omitempty"`
	// Sticky and Scratchpad are per-window rule properties. Border
	// overrides are omitted when unset.
	Sticky     bool   `json:"sticky,omitempty"`
	Scratchpad string `json:"scratchpad,omitempty"`
	// DecorationOverride is "ssd" or "csd" when a rule forces it.
	DecorationOverride   string  `json:"decoration_override,omitempty"`
	BorderWidthOverride  *int32  `json:"border_width_override,omitempty"`
	BorderColorFocused   *uint32 `json:"border_color_focused_override,omitempty"`
	BorderColorUnfocused *uint32 `json:"border_color_unfocused_override,omitempty"`
	BorderColorUrgent    *uint32 `json:"border_color_urgent_override,omitempty"`
}

// colorString renders a color the same way the set command accepts it.
func colorString(c uint32) string {
	return fmt.Sprintf("0x%08x", c)
}

// Snapshot builds a serializable copy of the model, including the computed
// arrangement so callers see actual geometry rather than internal state.
func (m *Model) Snapshot() Snapshot {
	arr := m.Arrange()

	s := Snapshot{
		Mode: m.Mode,
		Settings: SettingsSnapshot{
			BorderWidth:          m.Borders.Width,
			BorderColorFocused:   colorString(m.Borders.FocusedColor),
			BorderColorUnfocused: colorString(m.Borders.UnfocusedColor),
			BorderColorUrgent:    colorString(m.Borders.UrgentColor),
			SmartBorders:         m.Borders.SmartBorders,
			FocusFollowsCursor:   m.FocusFollowsCursor,
			SessionRestore:       m.SessionRestore,
			DefaultLayout:        m.defaultLayout(),
			XcursorTheme:         m.XcursorTheme,
			XcursorSize:          m.XcursorSize,
		},
	}
	if out, ok := m.Outputs[m.FocusedOutput]; ok {
		s.FocusedOutput = out.Name
	}
	s.FocusedWindow = arr.Focus

	for _, id := range m.outputOrder {
		out := m.Outputs[id]
		usable := out.Usable()
		s.Outputs = append(s.Outputs, OutputSnapshot{
			Name:      out.Name,
			X:         out.Rect.X,
			Y:         out.Rect.Y,
			Width:     out.Rect.W,
			Height:    out.Rect.H,
			Workspace: out.Workspace,
			Focused:   id == m.FocusedOutput,
			Usable:    RectSnapshot{X: usable.X, Y: usable.Y, Width: usable.W, Height: usable.H},
		})
	}

	for _, name := range m.sortedWorkspaceNames() {
		ws := m.Workspaces[name]
		focusMode := "window"
		if ws.FocusContainer != 0 {
			focusMode = "container"
		}
		wss := WorkspaceSnapshot{
			Name:             name,
			Layout:           ws.Layout,
			Params:           ws.Params,
			Windows:          ws.AllWindows(),
			Focus:            ws.FocusedIndex(),
			FocusedWindow:    ws.Focus,
			FocusMode:        focusMode,
			FocusedContainer: ws.FocusContainer,
			Floating:         append([]WindowID(nil), ws.Floating...),
		}
		if ws.Root != nil {
			t := snapshotNode(ws.Root, 0)
			wss.Tree = &t
		}
		if outID := m.workspaceVisibleOn(name); outID != 0 {
			wss.Output = m.Outputs[outID].Name
			wss.Visible = true
		}
		s.Workspaces = append(s.Workspaces, wss)
	}

	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		w := m.Windows[id]
		p := arr.Placements[id]
		var nodeID NodeID
		if !w.Floating {
			if ws, ok := m.Workspaces[w.Workspace]; ok {
				if leaf, _ := findLeaf(ws.Root, id); leaf != nil {
					nodeID = leaf.ID
				}
			}
		}
		ws := WindowSnapshot{
			ID:                 id,
			AppID:              w.AppID,
			Title:              w.Title,
			Workspace:          w.Workspace,
			Floating:           w.Floating,
			Fullscreen:         w.FullscreenOn != 0,
			Parent:             w.Parent,
			NodeID:             nodeID,
			MinWidth:           w.MinW,
			MinHeight:          w.MinH,
			MaxWidth:           w.MaxW,
			MaxHeight:          w.MaxH,
			X:                  p.Rect.X,
			Y:                  p.Rect.Y,
			Width:              p.Rect.W,
			Height:             p.Rect.H,
			ActualWidth:        w.ActualW,
			ActualHeight:       w.ActualH,
			Visible:            p.Visible,
			Focused:            p.Focused,
			PID:                w.PID,
			Identifier:         w.Identifier,
			Sticky:             w.Sticky,
			Scratchpad:         w.Scratchpad,
			DecorationOverride: w.DecorationOverride,
		}
		if w.HasBorderWidthOverride {
			v := w.BorderWidthOverride
			ws.BorderWidthOverride = &v
		}
		if w.HasBorderColorFocusedOverride {
			v := w.BorderColorFocusedOverride
			ws.BorderColorFocused = &v
		}
		if w.HasBorderColorUnfocusedOverride {
			v := w.BorderColorUnfocusedOverride
			ws.BorderColorUnfocused = &v
		}
		if w.HasBorderColorUrgentOverride {
			v := w.BorderColorUrgentOverride
			ws.BorderColorUrgent = &v
		}
		s.Windows = append(s.Windows, ws)
	}

	for _, b := range m.Bindings {
		s.Bindings = append(s.Bindings, BindingSnapshot{
			Chord:   b.Chord(),
			Command: append([]string(nil), b.Command...),
		})
	}
	for _, b := range m.PointerBindings {
		s.Bindings = append(s.Bindings, BindingSnapshot{
			Chord:   b.Chord(),
			Pointer: true,
			Action:  string(b.Action),
			Command: append([]string(nil), b.Command...),
		})
	}
	sort.Slice(s.Bindings, func(i, j int) bool {
		if s.Bindings[i].Pointer != s.Bindings[j].Pointer {
			return !s.Bindings[i].Pointer
		}
		return s.Bindings[i].Chord < s.Bindings[j].Chord
	})
	return s
}
