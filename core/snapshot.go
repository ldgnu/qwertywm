package core

import (
	"sort"
)

// Snapshot is a JSON-serializable copy of the model, returned by
// "get state" and friends. It is the scripting surface for bars and tools
// and the oracle for integration tests, so its field names are part of
// weir's public interface — change them deliberately.
type Snapshot struct {
	Mode          WorkspaceMode        `json:"mode"`
	FocusedOutput string               `json:"focused_output,omitempty"`
	FocusedWindow WindowID             `json:"focused_window,omitempty"`
	Settings      SettingsSnapshot     `json:"settings"`
	Outputs       []OutputSnapshot     `json:"outputs"`
	Workspaces    []WorkspaceSnapshot  `json:"workspaces"`
	Windows       []WindowSnapshot     `json:"windows"`
	Scratchpads   []ScratchpadSnapshot `json:"scratchpads,omitempty"`
	Bindings      []BindingSnapshot    `json:"bindings,omitempty"`
}

// ScratchpadSnapshot is the JSON form of a scratchpad definition.
type ScratchpadSnapshot struct {
	Name           string   `json:"name"`
	Window         WindowID `json:"window,omitempty"`
	Width          int32    `json:"width,omitempty"`
	Height         int32    `json:"height,omitempty"`
	Spawn          string   `json:"spawn,omitempty"`
	Shown          bool     `json:"shown"`
	ShownWorkspace string   `json:"shown_workspace,omitempty"`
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
	if len(n.Children) > 0 {
		ns.Children = make([]NodeSnapshot, len(n.Children))
		for i, c := range n.Children {
			var w float64
			if i < len(n.Weights) {
				w = n.Weights[i]
			}
			ns.Children[i] = snapshotNode(c, w)
		}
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
	// Scratchpad is the scratchpad name this window belongs to, if any.
	Scratchpad string `json:"scratchpad,omitempty"`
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
	// FloatRect is the stored floating geometry (independent of fullscreen
	// placement), present for floating windows with an explicit rect. X/Y/
	// Width/Height above are the computed arrangement rect, which for a
	// fullscreen window is the output rect.
	FloatRect *RectSnapshot `json:"float_rect,omitempty"`
	// ActualWidth/Height are the dimensions the client most recently
	// reported, which may differ from the assigned Width/Height (terminal
	// cell snapping, fixed-size windows). Zero until first reported.
	ActualWidth  int32  `json:"actual_width,omitempty"`
	ActualHeight int32  `json:"actual_height,omitempty"`
	Visible      bool   `json:"visible"`
	Focused      bool   `json:"focused"`
	PID          int    `json:"pid,omitempty"`
	Identifier   string `json:"identifier,omitempty"`
}

// colorString renders a color the same way the set command accepts it.
func colorString(c uint32) string {
	const digits = "0123456789abcdef"
	var buf [10]byte
	buf[0], buf[1] = '0', 'x'
	for i := 9; i >= 2; i-- {
		buf[i] = digits[c&0xf]
		c >>= 4
	}
	return string(buf[:])
}

// Snapshot builds a serializable copy of the model, including the computed
// arrangement so callers see actual geometry rather than internal state.
// The returned value (including its Bindings slice) is intended as
// read-only snapshot data and must not be mutated by callers.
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
		// Hidden scratchpad workspaces are an implementation detail of the
		// scratchpad commands: they are never visible and must not show up
		// in bars/workspace lists, so they are omitted here (the scratchpad
		// itself is reported in Snapshot.Scratchpads).
		if isScratchpadWorkspace(name) {
			continue
		}
		ws := m.Workspaces[name]
		focusMode := "window"
		if ws.FocusContainer != 0 {
			focusMode = "container"
		}
		windows := ws.AllWindows()
		focus := -1
		if ws.Focus != 0 {
			focus = indexOf(windows, ws.Focus)
		}
		wss := WorkspaceSnapshot{
			Name:             name,
			Layout:           ws.Layout,
			Params:           ws.Params,
			Windows:          windows,
			Focus:            focus,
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
				if leaf := findLeafNode(ws.Root, id); leaf != nil {
					nodeID = leaf.ID
				}
			}
		}
		var floatRect *RectSnapshot
		if w.Floating && !w.FloatRect.Empty() {
			floatRect = &RectSnapshot{
				X:      w.FloatRect.X,
				Y:      w.FloatRect.Y,
				Width:  w.FloatRect.W,
				Height: w.FloatRect.H,
			}
		}
		s.Windows = append(s.Windows, WindowSnapshot{
			ID:           id,
			AppID:        w.AppID,
			Title:        w.Title,
			Workspace:    w.Workspace,
			Floating:     w.Floating,
			Fullscreen:   w.FullscreenOn != 0,
			Scratchpad:   w.Scratchpad,
			Parent:       w.Parent,
			NodeID:       nodeID,
			MinWidth:     w.MinW,
			MinHeight:    w.MinH,
			MaxWidth:     w.MaxW,
			MaxHeight:    w.MaxH,
			X:            p.Rect.X,
			Y:            p.Rect.Y,
			Width:        p.Rect.W,
			Height:       p.Rect.H,
			FloatRect:    floatRect,
			ActualWidth:  w.ActualW,
			ActualHeight: w.ActualH,
			Visible:      p.Visible,
			Focused:      p.Focused,
			PID:          w.PID,
			Identifier:   w.Identifier,
		})
	}

	for _, name := range m.sortedScratchpadNames() {
		sc := m.Scratchpads[name]
		if sc == nil {
			continue
		}
		snap := ScratchpadSnapshot{
			Name:   sc.Name,
			Width:  sc.Width,
			Height: sc.Height,
			Spawn:  sc.Spawn,
			Shown:  sc.Shown,
		}
		if w := m.scratchpadWindow(sc); w != nil {
			snap.Window = w.ID
		}
		if sc.Shown {
			snap.ShownWorkspace = sc.ShownWorkspace
		}
		s.Scratchpads = append(s.Scratchpads, snap)
	}

	if bindings := m.cachedBindingSnapshots(); len(bindings) > 0 {
		s.Bindings = bindings
	}
	return s
}

// invalidateBindingsCache drops the cached binding snapshot after any
// wholesale replacement or edit of Bindings/PointerBindings.
func (m *Model) invalidateBindingsCache() {
	m.bindingSnapshots = nil
	m.bindingsCacheInvalid = true
}

// cachedBindingSnapshots rebuilds the sorted snapshot of key and pointer
// bindings only when a binding changed, so repeated snapshots (events and
// get state) do not re-chord and re-sort every binding.
func (m *Model) cachedBindingSnapshots() []BindingSnapshot {
	if !m.bindingsCacheInvalid && m.bindingSnapshots != nil {
		return m.bindingSnapshots
	}
	out := make([]BindingSnapshot, 0, len(m.Bindings)+len(m.PointerBindings))
	for _, b := range m.Bindings {
		out = append(out, BindingSnapshot{
			Chord:   b.Chord(),
			Command: append([]string(nil), b.Command...),
		})
	}
	for _, b := range m.PointerBindings {
		out = append(out, BindingSnapshot{
			Chord:   b.Chord(),
			Pointer: true,
			Action:  string(b.Action),
			Command: append([]string(nil), b.Command...),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pointer != out[j].Pointer {
			return !out[i].Pointer
		}
		return out[i].Chord < out[j].Chord
	})
	m.bindingSnapshots = out
	m.bindingsCacheInvalid = false
	return out
}
