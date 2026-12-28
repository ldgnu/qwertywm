package core

import (
	"sort"
	"strconv"
	"strings"
)

// Scratchpads are named windows that live hidden and are summoned on demand
// (i3/Hyprland style). A scratchpad window keeps being managed by the
// compositor: it is parked — floating — on a private hidden workspace named
// "scratchpad:<name>". That workspace is never shown on an output, never
// appears in the workspace cycle list and never shows up in "get workspaces",
// so the parked window is not tiled, not focused, not drawn and does not
// clutter bars. Showing a scratchpad moves its window to the focused output's
// workspace as a centered floating window; hiding it parks it back home and
// restores the previously focused window.
//
// Policy (documented behaviour):
//   - showing is idempotent and refocuses the scratchpad if already shown;
//   - switching the workspace on the output showing a scratchpad hides it;
//   - focusing another output hides scratchpads shown on the output that
//     lost focus (so they never linger on a screen you are not looking at);
//   - hiding a scratchpad exits fullscreen (a scratchpad is never left
//     fullscreen while parked);
//   - scratchpad definitions and window assignments survive reload-config and
//     the hot restart; they are not config-derived state.

const (
	scratchpadWorkspacePrefix = "scratchpad:"
	scratchpadMaxNameLen      = 64
	// Default summoned size is this fraction of the usable area of the
	// output the scratchpad appears on.
	scratchpadDefaultNum = 3
	scratchpadDefaultDen = 5
	scratchpadMinSize    = 120
	scratchpadMaxSize    = 16384
)

// Scratchpad is a named hidden window plus its summon options.
type Scratchpad struct {
	Name string
	// Width and Height are the size used when summoned. Zero (one or both)
	// means the default: 3/5 of the usable area of the output.
	Width, Height int32
	// Spawn is an optional shell command launched by show/toggle when the
	// scratchpad has no window yet. The window then joins the scratchpad
	// through a "scratchpad <name>" window rule.
	Spawn string
	// Window is the window currently assigned, or 0.
	Window WindowID
	// Shown reports whether the scratchpad is currently visible, and
	// ShownWorkspace is the internal workspace it is shown on.
	Shown          bool
	ShownWorkspace string
	// PrevFocus is the window that had focus before the scratchpad was
	// summoned; it gets focus back when the scratchpad is hidden.
	PrevFocus WindowID
}

// scratchpadWorkspace returns the hidden workspace a scratchpad's window is
// parked on.
func scratchpadWorkspace(name string) string { return scratchpadWorkspacePrefix + name }

// isScratchpadWorkspace reports whether name is a hidden scratchpad
// workspace.
func isScratchpadWorkspace(name string) bool {
	return strings.HasPrefix(name, scratchpadWorkspacePrefix)
}

// validateScratchpadName rejects names that cannot be used as a workspace
// suffix or that would be ambiguous in commands.
func validateScratchpadName(name string) error {
	if name == "" {
		return cmdErrf("scratchpad name must not be empty")
	}
	if len(name) > scratchpadMaxNameLen {
		return cmdErrf("scratchpad name %q is too long (max %d)", name, scratchpadMaxNameLen)
	}
	for _, r := range name {
		switch {
		case r == ':' || r == ' ' || r == '\t' || r == '\n' || r == '\r':
			return cmdErrf("invalid scratchpad name %q (no spaces or ':')", name)
		case r < 0x20:
			return cmdErrf("invalid scratchpad name %q", name)
		}
	}
	return nil
}

// ensureScratchpad returns the named scratchpad definition, creating it with
// defaults if needed.
func (m *Model) ensureScratchpad(name string) *Scratchpad {
	if m.Scratchpads == nil {
		m.Scratchpads = make(map[string]*Scratchpad)
	}
	if sc, ok := m.Scratchpads[name]; ok {
		return sc
	}
	sc := &Scratchpad{Name: name}
	m.Scratchpads[name] = sc
	m.markChanged()
	return sc
}

// scratchpadWindow returns the live window assigned to sc, or nil. It
// resynchronises sc.Window with Window.Scratchpad, which is the source of
// truth (it survives session restore before the map is rebuilt).
func (m *Model) scratchpadWindow(sc *Scratchpad) *Window {
	if sc == nil {
		return nil
	}
	if w, ok := m.Windows[sc.Window]; ok && w.Scratchpad == sc.Name {
		return w
	}
	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if w := m.Windows[id]; w != nil && w.Scratchpad == sc.Name {
			sc.Window = id
			return w
		}
	}
	sc.Window = 0
	return nil
}

// sortedScratchpadNames returns the defined scratchpad names in stable order.
func (m *Model) sortedScratchpadNames() []string {
	names := make([]string, 0, len(m.Scratchpads))
	for name := range m.Scratchpads {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// clampScratchpadSize clamps a requested size to something usable on the
// given area.
func clampScratchpadSize(w, h int32, area Rect) (int32, int32) {
	clamp := func(v, max int32) int32 {
		if max < scratchpadMinSize {
			return max
		}
		if v < scratchpadMinSize {
			v = scratchpadMinSize
		}
		if v > max {
			v = max
		}
		if v > scratchpadMaxSize {
			v = scratchpadMaxSize
		}
		return v
	}
	return clamp(w, area.W), clamp(h, area.H)
}

// moveWindowToWorkspaceNoFocus moves w to the named workspace without moving
// focus there. If w was focused on the origin workspace the origin's focus is
// repaired. Used to park scratchpad windows on their hidden workspace.
func (m *Model) moveWindowToWorkspaceNoFocus(w *Window, name string) {
	if w == nil || w.Workspace == name {
		return
	}
	origin := m.Workspaces[w.Workspace]
	wasFocused := origin != nil && origin.Focus == w.ID
	if origin != nil {
		if w.Floating {
			origin.Floating = removeWindowID(origin.Floating, w.ID)
		} else {
			m.removeWindowFromTree(origin, w.ID)
		}
	}
	w.Workspace = name
	dst := m.ensureWorkspace(name)
	if w.Floating {
		if indexOf(dst.Floating, w.ID) < 0 {
			dst.Floating = append(dst.Floating, w.ID)
		}
	} else {
		m.insertWindowLeaf(dst, w.ID)
	}
	// A parked/hidden workspace still needs a valid focus so the model
	// invariants hold; the parked window becomes its focus when it has none.
	if dst.Focus == 0 {
		m.setFocus(dst, w.ID)
	}
	if origin != nil {
		m.resetFocusAfterRemoval(origin, w.ID, w.Parent, wasFocused)
		m.pruneFocusHistory(origin)
	}
	m.markChanged()
}

// assignScratchpad binds w to the named scratchpad and parks it hidden,
// floating, on the scratchpad's private workspace. It is the shared path for
// the "scratchpad <name>" window rule, restore-window and remove.
func (m *Model) assignScratchpad(w *Window, name string) {
	if w == nil {
		return
	}
	sc := m.ensureScratchpad(name)
	w.Scratchpad = name
	sc.Window = w.ID
	m.setFloating(w, true)
	if w.Workspace != scratchpadWorkspace(name) {
		m.moveWindowToWorkspaceNoFocus(w, scratchpadWorkspace(name))
	}
	if w.FullscreenOn != 0 {
		w.FullscreenOn = 0
	}
	sc.Shown = false
	sc.ShownWorkspace = ""
	m.markChanged()
}

// ShowScratchpad summons the named scratchpad on the focused output's
// workspace: floating, centered and focused. Showing an already shown
// scratchpad is idempotent (it just takes focus back).
func (m *Model) ShowScratchpad(name string) error {
	if err := validateScratchpadName(name); err != nil {
		return err
	}
	if len(m.Outputs) == 0 {
		return cmdErrf("no outputs")
	}
	sc := m.ensureScratchpad(name)
	w := m.scratchpadWindow(sc)
	if w == nil {
		if sc.Spawn != "" {
			m.SpawnRequests = append(m.SpawnRequests, sc.Spawn)
			m.markChanged()
			return nil
		}
		return cmdErrf("scratchpad %q has no window (assign one with a rule: rule add -app-id <app-id> scratchpad %s)", name, name)
	}
	dst := m.currentWorkspaceName()
	if isScratchpadWorkspace(dst) {
		return cmdErrf("cannot show scratchpad %q on a scratchpad workspace", name)
	}
	// A scratchpad shown on another workspace moves here: hide it there
	// first so its previous workspace gets focus back cleanly.
	if sc.Shown && sc.ShownWorkspace != dst {
		if err := m.HideScratchpad(name); err != nil {
			return err
		}
	}
	dstWS := m.ensureWorkspace(dst)
	if w.Workspace == dst {
		// Already on this workspace: make sure it is floating, sized and
		// focused (idempotent toggle).
		m.setFloating(w, true)
		if sc.Shown && dstWS.Focus == w.ID {
			return nil
		}
	}
	prev := dstWS.Focus
	if prev == w.ID {
		prev = sc.PrevFocus
	}
	if sc.Shown && sc.ShownWorkspace == dst && prev == 0 {
		prev = sc.PrevFocus
	}
	area := m.outputAreaForWorkspace(dst)
	ww, wh := sc.Width, sc.Height
	if ww <= 0 || wh <= 0 {
		ww = area.W * scratchpadDefaultNum / scratchpadDefaultDen
		wh = area.H * scratchpadDefaultNum / scratchpadDefaultDen
	}
	ww, wh = clampScratchpadSize(ww, wh, area)
	if w.FullscreenOn != 0 {
		m.WindowExitFullscreenRequested(w.ID)
	}
	m.setFloating(w, true)
	if w.Workspace != dst {
		m.MoveWindowToWorkspace(w, dst) // moves and focuses it there
	}
	w.FloatRect = area.CenterIn(ww, wh)
	w.pendingFloatCenter = false
	if prev != 0 && prev != w.ID {
		sc.PrevFocus = prev
	}
	sc.Window = w.ID
	sc.Shown = true
	sc.ShownWorkspace = dst
	m.setFocus(dstWS, w.ID)
	m.markChanged()
	return nil
}

// HideScratchpad parks the scratchpad's window on its hidden workspace again
// and restores the focus that was active before it was summoned. Hiding a
// hidden or unknown scratchpad is a no-op.
func (m *Model) HideScratchpad(name string) error {
	if err := validateScratchpadName(name); err != nil {
		return err
	}
	sc, ok := m.Scratchpads[name]
	if !ok {
		return nil
	}
	w := m.scratchpadWindow(sc)
	if w == nil || isScratchpadWorkspace(w.Workspace) {
		sc.Shown = false
		sc.ShownWorkspace = ""
		sc.PrevFocus = 0
		return nil
	}
	origin := m.Workspaces[w.Workspace]
	wasFocused := origin != nil && origin.Focus == w.ID
	prev := sc.PrevFocus
	if w.FullscreenOn != 0 {
		m.WindowExitFullscreenRequested(w.ID)
	}
	m.moveWindowToWorkspaceNoFocus(w, scratchpadWorkspace(name))
	sc.Shown = false
	sc.ShownWorkspace = ""
	sc.PrevFocus = 0
	if origin != nil && wasFocused {
		target := WindowID(0)
		if pw, ok := m.Windows[prev]; ok && prev != w.ID && pw.Workspace == origin.Name {
			target = prev
		}
		if target == 0 {
			for i := len(origin.FocusHistory) - 1; i >= 0; i-- {
				id := origin.FocusHistory[i]
				if pw, ok := m.Windows[id]; ok && pw.Workspace == origin.Name && id != w.ID {
					target = id
					break
				}
			}
		}
		if target != 0 {
			m.setFocus(origin, target)
		}
	}
	m.markChanged()
	return nil
}

// ToggleScratchpad shows the scratchpad if hidden, hides it if shown.
func (m *Model) ToggleScratchpad(name string) error {
	if err := validateScratchpadName(name); err != nil {
		return err
	}
	if sc, ok := m.Scratchpads[name]; ok && sc.Shown {
		return m.HideScratchpad(name)
	}
	return m.ShowScratchpad(name)
}

// RemoveScratchpad deletes a scratchpad definition and releases its window:
// the window becomes a plain floating window on the focused workspace.
func (m *Model) RemoveScratchpad(name string) error {
	sc, ok := m.Scratchpads[name]
	if !ok {
		return cmdErrf("no such scratchpad %q", name)
	}
	w := m.scratchpadWindow(sc)
	if w != nil && !isScratchpadWorkspace(w.Workspace) {
		_ = m.HideScratchpad(name)
	}
	delete(m.Scratchpads, name)
	if w != nil {
		sc.Window = 0
		w.Scratchpad = ""
		dst := m.currentWorkspaceName()
		if isScratchpadWorkspace(w.Workspace) && !isScratchpadWorkspace(dst) {
			m.MoveWindowToWorkspace(w, dst)
		}
	}
	if ws, ok := m.Workspaces[scratchpadWorkspace(name)]; ok && ws.WindowCount() == 0 {
		delete(m.Workspaces, scratchpadWorkspace(name))
	}
	m.markChanged()
	return nil
}

// hideScratchpadsShownOn hides every scratchpad currently shown on the given
// internal workspace. Called before the workspace stops being visible.
func (m *Model) hideScratchpadsShownOn(workspace string) {
	if workspace == "" {
		return
	}
	for _, name := range m.sortedScratchpadNames() {
		sc := m.Scratchpads[name]
		if sc != nil && sc.Shown && sc.ShownWorkspace == workspace {
			_ = m.HideScratchpad(name)
		}
	}
}

// hideScratchpadsShownOnOutput hides scratchpads shown on the workspace the
// output is currently displaying (before the output switches or is removed).
func (m *Model) hideScratchpadsShownOnOutput(id OutputID) {
	out, ok := m.Outputs[id]
	if !ok {
		return
	}
	m.hideScratchpadsShownOn(out.Workspace)
}

// hideScratchpadsNotOnFocusedOutput hides scratchpads shown anywhere other
// than the focused output's workspace.
func (m *Model) hideScratchpadsNotOnFocusedOutput() {
	cur := ""
	if out, ok := m.Outputs[m.FocusedOutput]; ok {
		cur = out.Workspace
	}
	for _, name := range m.sortedScratchpadNames() {
		sc := m.Scratchpads[name]
		if sc != nil && sc.Shown && sc.ShownWorkspace != cur {
			_ = m.HideScratchpad(name)
		}
	}
}

// ScratchpadList renders the "scratchpad list" output: one line per defined
// scratchpad in name order.
func (m *Model) ScratchpadList() string {
	var lines []string
	for _, name := range m.sortedScratchpadNames() {
		sc := m.Scratchpads[name]
		w := m.scratchpadWindow(sc)
		var b strings.Builder
		b.WriteString(name)
		if w != nil {
			b.WriteString(" window=" + strconv.FormatUint(uint64(w.ID), 10))
		}
		if sc.Width > 0 && sc.Height > 0 {
			b.WriteString(" size=" + strconv.Itoa(int(sc.Width)) + "x" + strconv.Itoa(int(sc.Height)))
		}
		if sc.Spawn != "" {
			b.WriteString(" spawn=" + strconv.Quote(sc.Spawn))
		}
		if sc.Shown {
			b.WriteString(" shown=true workspace=" + sc.ShownWorkspace)
		} else {
			b.WriteString(" shown=false")
		}
		lines = append(lines, b.String())
	}
	return strings.Join(lines, "\n")
}

const scratchpadUsage = "usage: scratchpad add <name> [size <W>x<H>] [spawn <cmd...>] | show <name> | hide <name> | toggle <name> | list | remove <name>"

// cmdScratchpad implements: scratchpad add|show|hide|toggle|list|remove ...
func cmdScratchpad(m *Model, args []string) (string, error) {
	if len(args) == 0 {
		return "", cmdErrf(scratchpadUsage)
	}
	switch args[0] {
	case "add":
		return cmdScratchpadAdd(m, args[1:])
	case "show", "hide", "toggle":
		if len(args) != 2 || args[1] == "" {
			return "", cmdErrf("usage: scratchpad %s <name>", args[0])
		}
		var err error
		switch args[0] {
		case "show":
			err = m.ShowScratchpad(args[1])
		case "hide":
			err = m.HideScratchpad(args[1])
		case "toggle":
			err = m.ToggleScratchpad(args[1])
		}
		return "", err
	case "list":
		if len(args) != 1 {
			return "", cmdErrf("usage: scratchpad list")
		}
		return m.ScratchpadList(), nil
	case "remove":
		if len(args) != 2 || args[1] == "" {
			return "", cmdErrf("usage: scratchpad remove <name>")
		}
		return "", m.RemoveScratchpad(args[1])
	default:
		return "", cmdErrf(scratchpadUsage)
	}
}

func cmdScratchpadAdd(m *Model, args []string) (string, error) {
	if len(args) == 0 || args[0] == "" {
		return "", cmdErrf(scratchpadUsage)
	}
	name := args[0]
	if err := validateScratchpadName(name); err != nil {
		return "", err
	}
	args = args[1:]
	sc := m.ensureScratchpad(name)
	for len(args) > 0 {
		switch args[0] {
		case "size":
			if len(args) < 2 {
				return "", cmdErrf("usage: scratchpad add <name> size <W>x<H>")
			}
			wStr, hStr, ok := strings.Cut(strings.ToLower(args[1]), "x")
			if !ok {
				return "", cmdErrf("invalid scratchpad size %q (want <W>x<H>)", args[1])
			}
			ww, err := strconv.Atoi(wStr)
			if err != nil || ww < scratchpadMinSize || ww > scratchpadMaxSize {
				return "", cmdErrf("invalid scratchpad width %q (want %d..%d)", wStr, scratchpadMinSize, scratchpadMaxSize)
			}
			hh, err := strconv.Atoi(hStr)
			if err != nil || hh < scratchpadMinSize || hh > scratchpadMaxSize {
				return "", cmdErrf("invalid scratchpad height %q (want %d..%d)", hStr, scratchpadMinSize, scratchpadMaxSize)
			}
			sc.Width, sc.Height = int32(ww), int32(hh)
			args = args[2:]
		case "spawn":
			// Everything after "spawn" is the shell command to run.
			cmd := strings.TrimSpace(strings.Join(args[1:], " "))
			if cmd == "" {
				return "", cmdErrf("usage: scratchpad add <name> spawn <cmd...>")
			}
			sc.Spawn = cmd
			args = nil
		default:
			return "", cmdErrf("unknown scratchpad add option %q (want size <W>x<H> or spawn <cmd...>)", args[0])
		}
	}
	m.markChanged()
	return "", nil
}
