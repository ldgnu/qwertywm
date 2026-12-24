package core

import (
	"math"
	"strconv"
	"strings"
)

const restoreWorkspaceUsage = "usage: restore-workspace <output|-> <workspace> <layout> [main-ratio=<f>] [main-count=<n>] [main-location=<loc>]"

// cmdRestoreWorkspace configures a workspace for session restore and shows
// it on the requested output without stealing focus from the currently
// focused output.
func cmdRestoreWorkspace(m *Model, args []string) (string, error) {
	if len(args) < 3 {
		return "", cmdErrf(restoreWorkspaceUsage)
	}
	outputArg, wsArg, layoutArg := args[0], args[1], args[2]
	if outputArg == "" || wsArg == "" {
		return "", cmdErrf(restoreWorkspaceUsage)
	}
	layout := LayoutName(layoutArg)
	if !ValidLayout(layout) {
		return "", cmdErrf(invalidLayoutSpecError, layoutArg)
	}
	var (
		hasRatio bool
		ratio    float64
		hasCount bool
		count    int
		hasLoc   bool
		loc      MainLocation
	)
	for _, tok := range args[3:] {
		eq := strings.IndexByte(tok, '=')
		if eq <= 0 || eq == len(tok)-1 {
			return "", cmdErrf(restoreWorkspaceUsage)
		}
		key, val := tok[:eq], tok[eq+1:]
		switch key {
		case "main-ratio":
			v, err := strconv.ParseFloat(val, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return "", cmdErrf("invalid main-ratio %q", val)
			}
			ratio, hasRatio = v, true
		case "main-count":
			v, err := strconv.Atoi(val)
			if err != nil {
				return "", cmdErrf("invalid main-count %q", val)
			}
			count, hasCount = v, true
		case "main-location":
			v, err := ParseMainLocation(val)
			if err != nil {
				return "", cmdErrf("%v", err)
			}
			loc, hasLoc = v, true
		default:
			return "", cmdErrf("unknown restore-workspace option %q\n%s", key, restoreWorkspaceUsage)
		}
	}

	var outID OutputID
	if outputArg != "-" {
		for _, id := range m.outputOrder {
			if m.Outputs[id].Name == outputArg {
				outID = id
				break
			}
		}
	}

	name := wsArg
	if m.Mode == ModeLocked && outID != 0 {
		if suf := "@" + m.Outputs[outID].Name; !strings.HasSuffix(name, suf) {
			name = m.ResolveWorkspace(name, outID)
		}
	}
	ws := m.ensureWorkspace(name)
	if hasRatio {
		ws.Params.MainRatio = ratio
	}
	if hasCount {
		ws.Params.MainCount = count
	}
	if hasLoc {
		ws.Params.MainLocation = loc
	}
	ws.Params = ws.Params.Clamp()
	if !m.applyLayoutName(ws, layout) && ws.Layout != layout {
		ws.Layout = layout
	}

	if outID != 0 {
		out := m.Outputs[outID]
		if out.Workspace != name {
			if other := m.workspaceVisibleOn(name); other != 0 && other != outID {
				// Swap the destination's current workspace to the other
				// output so the workspace appears exactly once.
				otherOut := m.Outputs[other]
				m.carryStickyWindows(otherOut.Workspace, out.Workspace)
				otherOut.Workspace = out.Workspace
				otherOut.workspaceAutoAssigned = false
			}
			m.carryStickyWindows(out.Workspace, name)
			ws.FocusContainer = 0
			out.Workspace = name
			out.workspaceAutoAssigned = false
		} else {
			out.workspaceAutoAssigned = false
			if ws.FocusContainer != 0 {
				ws.FocusContainer = 0
			}
		}
		if m.FocusedOutput == 0 {
			m.FocusedOutput = outID
		}
	}
	m.markChanged()
	return "", nil
}

const restoreWindowUsage = "usage: restore-window <window-id> [workspace <ws>] [floating <x> <y> <w> <h> | tiled] [fullscreen on|off] [sticky on|off] [scratchpad <name>] [decoration ssd|csd] [border-width <px>] [border-color-focused|unfocused|urgent <color>] [focus]"

type restoreWindowOpts struct {
	hasWorkspace bool
	workspace    string
	floatMode    int // 0 keep, 1 floating, 2 tiled
	hasRect      bool
	rect         Rect
	hasFullscr   bool
	fullscreen   bool
	hasSticky    bool
	sticky       bool
	scratchpad   string
	decoration   string
	hasBorderW   bool
	borderW      int32
	hasColorFoc  bool
	colorFoc     uint32
	hasColorUnf  bool
	colorUnf     uint32
	hasColorUrg  bool
	colorUrg     uint32
	focus        bool
}

func cmdRestoreWindow(m *Model, args []string) (string, error) {
	if len(args) < 1 {
		return "", cmdErrf(restoreWindowUsage)
	}
	idVal, err := strconv.ParseUint(args[0], 10, 64)
	if err != nil || idVal == 0 {
		return "", cmdErrf("invalid window id %q\n%s", args[0], restoreWindowUsage)
	}
	id := WindowID(idVal)
	w, ok := m.Windows[id]
	if !ok {
		return "", cmdErrf("no such window %d", idVal)
	}
	var opts restoreWindowOpts
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "workspace":
			if i+1 >= len(args) || args[i+1] == "" {
				return "", cmdErrf(restoreWindowUsage)
			}
			opts.hasWorkspace = true
			opts.workspace = args[i+1]
			i++
		case "floating":
			// "floating" alone means float with the default/centered rect;
			// the four-number form sets an explicit rect.
			if i+1 < len(args) {
				if _, perr := strconv.ParseInt(args[i+1], 10, 32); perr == nil {
					if i+4 >= len(args) {
						return "", cmdErrf(restoreWindowUsage)
					}
					vals := make([]int64, 4)
					for j := 0; j < 4; j++ {
						v, verr := strconv.ParseInt(args[i+1+j], 10, 32)
						if verr != nil {
							return "", cmdErrf("invalid floating rect %q", args[i+1+j])
						}
						vals[j] = v
					}
					i += 4
					r, rerr := validateRestoreRect(int32(vals[0]), int32(vals[1]), int32(vals[2]), int32(vals[3]))
					if rerr != nil {
						return "", rerr
					}
					opts.floatMode = 1
					opts.hasRect = true
					opts.rect = r
					break
				}
			}
			opts.floatMode = 1
			opts.hasRect = false
		case "tiled":
			opts.floatMode = 2
		case "fullscreen":
			if i+1 >= len(args) || (args[i+1] != "on" && args[i+1] != "off") {
				return "", cmdErrf(restoreWindowUsage)
			}
			opts.hasFullscr = true
			opts.fullscreen = args[i+1] == "on"
			i++
		case "sticky":
			if i+1 >= len(args) || (args[i+1] != "on" && args[i+1] != "off") {
				return "", cmdErrf(restoreWindowUsage)
			}
			opts.hasSticky, opts.sticky = true, args[i+1] == "on"
			i++
		case "scratchpad":
			if i+1 >= len(args) || args[i+1] == "" {
				return "", cmdErrf(restoreWindowUsage)
			}
			if strings.ContainsAny(args[i+1], "\x00\n") {
				return "", cmdErrf("invalid scratchpad name %q", args[i+1])
			}
			opts.scratchpad = args[i+1]
			i++
		case "decoration":
			if i+1 >= len(args) || (args[i+1] != "ssd" && args[i+1] != "csd") {
				return "", cmdErrf(restoreWindowUsage)
			}
			opts.decoration = args[i+1]
			i++
		case "border-width":
			if i+1 >= len(args) {
				return "", cmdErrf(restoreWindowUsage)
			}
			v, err := strconv.ParseInt(args[i+1], 10, 32)
			if err != nil || v < 0 || v > 64 {
				return "", cmdErrf("invalid border width %q (want 0..64)", args[i+1])
			}
			opts.hasBorderW, opts.borderW = true, int32(v)
			i++
		case "border-color-focused", "border-color-unfocused", "border-color-urgent":
			if i+1 >= len(args) {
				return "", cmdErrf(restoreWindowUsage)
			}
			c, err := parseColor(args[i+1])
			if err != nil {
				return "", err
			}
			switch args[i] {
			case "border-color-focused":
				opts.hasColorFoc, opts.colorFoc = true, c
			case "border-color-unfocused":
				opts.hasColorUnf, opts.colorUnf = true, c
			case "border-color-urgent":
				opts.hasColorUrg, opts.colorUrg = true, c
			}
			i++
		case "focus":
			opts.focus = true
		default:
			return "", cmdErrf("unknown restore-window argument %q\n%s", args[i], restoreWindowUsage)
		}
	}

	// 1. Workspace assignment first (affects output/rect clamping).
	if opts.hasWorkspace {
		target := opts.workspace
		if m.Mode == ModeLocked && !strings.Contains(target, "@") {
			outID := m.FocusedOutput
			if _, ok := m.Outputs[outID]; !ok && len(m.outputOrder) > 0 {
				outID = m.outputOrder[0]
			}
			if outID != 0 {
				target = m.ResolveWorkspace(target, outID)
			}
		}
		if w.Workspace != target {
			m.MoveWindowToWorkspace(w, target)
		}
	}
	// 2. Floating/tiled state and rect.
	switch opts.floatMode {
	case 1:
		m.setFloating(w, true)
		if opts.hasRect {
			w.FloatRect = clampRectToArea(opts.rect, m.outputAreaForWorkspace(w.Workspace))
			w.pendingFloatCenter = false
		} else if w.FloatRect.Empty() {
			m.initFloatRect(w)
		}
		m.markChanged()
	case 2:
		m.setFloating(w, false)
		w.pendingFloatCenter = false
		m.markChanged()
	}
	// 3. Fullscreen, respecting an existing FullscreenOn.
	if opts.hasFullscr {
		if opts.fullscreen {
			if w.FullscreenOn == 0 {
				m.WindowFullscreenRequested(w.ID, 0)
			}
		} else {
			m.WindowExitFullscreenRequested(w.ID)
		}
	}
	// 4. Per-window rule properties (persisted across session restore).
	if opts.hasSticky {
		w.Sticky = opts.sticky
	}
	if opts.scratchpad != "" {
		w.Scratchpad = opts.scratchpad
	}
	if opts.decoration != "" {
		w.DecorationOverride = opts.decoration
	}
	if opts.hasBorderW {
		w.HasBorderWidthOverride = true
		w.BorderWidthOverride = opts.borderW
	}
	if opts.hasColorFoc {
		w.HasBorderColorFocusedOverride = true
		w.BorderColorFocusedOverride = opts.colorFoc
	}
	if opts.hasColorUnf {
		w.HasBorderColorUnfocusedOverride = true
		w.BorderColorUnfocusedOverride = opts.colorUnf
	}
	if opts.hasColorUrg {
		w.HasBorderColorUrgentOverride = true
		w.BorderColorUrgentOverride = opts.colorUrg
	}
	// 5. Focus last so intermediate moves do not flicker focus.
	if opts.focus {
		m.focusWindow(w)
	}
	m.markChanged()
	return "", nil
}

func validateRestoreRect(x, y, w, h int32) (Rect, error) {
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return Rect{}, cmdErrf("invalid floating size %dx%d (want 1..16384)", w, h)
	}
	if x < -32768 || x > 32768 || y < -32768 || y > 32768 {
		return Rect{}, cmdErrf("invalid floating position %d,%d (want -32768..32768)", x, y)
	}
	return Rect{X: x, Y: y, W: w, H: h}, nil
}
