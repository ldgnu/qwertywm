package core

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CmdError is returned for user errors (bad arguments, unknown commands).
// The IPC layer reports these to the client without logging them as
// internal failures.
type CmdError struct{ msg string }

func (e *CmdError) Error() string { return e.msg }

func cmdErrf(format string, args ...any) error {
	return &CmdError{msg: fmt.Sprintf(format, args...)}
}

// command describes one entry in the command table.
type command struct {
	name    string
	usage   string
	summary string
	group   string
	run     func(m *Model, args []string) (string, error)
}

// helpGroups is the order sections appear in the help output. Every
// command's group must be one of these.
var helpGroups = []string{
	"windows",
	"workspaces",
	"scratchpads",
	"outputs",
	"layout",
	"settings",
	"bindings",
	"rules",
	"input",
	"queries",
	"session",
}

// commands is the single table of every action weir can perform.
// Keybindings, pointer bindings, the IPC socket, and tests all dispatch
// through it. Output (if any) is a string; mutating commands return "".
// Help output preserves this order within each group.
var commands []command

func init() {
	commands = []command{
		{"focus", "focus next|prev|main|left|right|up|down|parent|mode_toggle", "shift focus within the workspace or focus the parent container", "windows", cmdFocus},
		{"swap", "swap next|prev|main", "swap the focused window within the stack", "windows", cmdSwap},
		{"zoom", "zoom", "promote the focused window to main (or cycle if already main)", "windows", cmdZoom},
		{"close", "close", "ask the focused window to close", "windows", cmdClose},
		{"toggle-float", "toggle-float [<w>x<h>]", "toggle floating for the focused window (optional initial centered size)", "windows", cmdToggleFloat},
		{"toggle-fullscreen", "toggle-fullscreen", "toggle fullscreen for the focused window", "windows", cmdToggleFullscreen},
		{"move", "move left|right|up|down [<px>]", "move the focused window in the tiling tree or floating layer (1 arg moves in tree / 20px; legacy <px> floats and shifts)", "windows", cmdMove},
		{"snap", "snap left|right|up|down", "snap the focused window to an output edge (floating it if tiled)", "windows", cmdSnap},
		{"resize", "resize shrink|grow width|height <amount> [px|ppt] | resize left|right|up|down <amount> [px|ppt] | resize horizontal|vertical <±px>", "resize a split (or floating window) in px or percentage points; directional amounts expand toward that edge (negative shrinks); legacy horizontal|vertical <px> floats and resizes centered", "windows", cmdResize},

		{"view", "view <workspace>|next|prev", "show a workspace on the focused output", "workspaces", cmdView},
		{"pull", "pull <workspace>", "bring a workspace here, swapping if visible elsewhere", "workspaces", cmdPull},
		{"send", "send <workspace>", "move the focused window to a workspace", "workspaces", cmdSend},
		{"workspace-mode", "workspace-mode independent|locked", "set how workspaces map to outputs", "workspaces", cmdWorkspaceMode},

		{"scratchpad", "scratchpad add <name> [size <W>x<H>] [spawn <cmd...>] | show|hide|toggle <name> | list | remove <name>", "named hidden windows: summon/toggle on demand, parked out of tiling and bars", "scratchpads", cmdScratchpad},

		{"focus-output", "focus-output next|prev|left|right|up|down|<name>", "focus another output", "outputs", cmdFocusOutput},
		{"send-to-output", "send-to-output next|prev|left|right|up|down|<name>", "move the focused window to another output", "outputs", cmdSendToOutput},

		{"layout", "layout splith|splitv|stacking|tabbed|monocle|floating|fibonacci|columns|tile | layout toggle split | layout toggle <layout> <layout>...", "set the workspace/container layout or toggle between layouts", "layout", cmdLayout},
		{"split", "split h|v|horizontal|vertical|splith|splitv", "set the next split orientation for the focused node", "layout", cmdSplit},
		{"toggle-split", "toggle-split", "toggle the split axis of the focused container (or workspace layout)", "layout", cmdToggleSplit},
		{"set-layout", "set-layout <layout>", "alias of layout <layout>", "layout", cmdSetLayout},
		{"cycle-layout", "cycle-layout <l>[,<l>...]", "cycle through layouts (splith|splitv|stacking|tabbed|monocle|floating|fibonacci|columns|tile|left|right|top|bottom)", "layout", cmdCycleLayout},

		{"set", "set <option> <value...>", "set a layout, appearance, or behavior option (run \"set\" alone to list them)", "settings", cmdSet},

		{"bind", "bind <mods+key> <command...>", "bind a key chord to a command", "bindings", cmdBind},
		{"unbind", "unbind <mods+key>", "remove a key binding", "bindings", cmdUnbind},
		{"bind-pointer", "bind-pointer <mods+button> move|float-move|resize|<command...>", "bind a pointer button", "bindings", cmdBindPointer},
		{"unbind-pointer", "unbind-pointer <mods+button>", "remove a pointer binding", "bindings", cmdUnbindPointer},
		{"list-bindings", "list-bindings", "list all key and pointer bindings", "bindings", cmdListBindings},

		{"rule", "rule add|del [-app-id <glob>] [-title <glob>] <action> | rule list", "manage window rules (float|no-float|ssd|csd|workspace <ws>|scratchpad <name>)", "rules", cmdRule},

		{"keyboard-layout", "keyboard-layout [-options O] [-variant V] [-device <glob>] ... <layout>", "set the xkb keymap for matching keyboards", "input", cmdKeyboardLayout},
		{"input", "input <device-glob> <property> <value>", "set a libinput device property (run \"input\" alone to list them)", "input", cmdInput},
		{"list-inputs", "list-inputs", "list input devices", "input", cmdListInputs},

		{"get", "get state|outputs|windows|workspaces|settings", "query weir state as JSON", "queries", cmdGet},
		{"help", "help [command]", "list commands or show usage for one", "queries", cmdHelp},

		{"spawn", "spawn <command...>", "run a shell command", "session", cmdSpawn},
		{"restore-workspace", "restore-workspace <output|-> <workspace> <layout> [main-ratio=<f>] [main-count=<n>] [main-location=<loc>]", "set a workspace layout/params and show it on an output (session restore)", "session", cmdRestoreWorkspace},
		{"restore-window", "restore-window <window-id> [workspace <ws>] [floating <x> <y> <w> <h> | tiled] [fullscreen on|off] [scratchpad <name>] [focus]", "move/float/fullscreen/scratchpad/focus a window by id (session restore)", "session", cmdRestoreWindow},
		{"exit", "exit", "end the Wayland session", "session", cmdExit},
	}
}

// Dispatch parses and executes a command. The returned string is the
// command's output (empty for most mutating commands). Errors of type
// *CmdError are user errors; anything else is a bug.
func (m *Model) Dispatch(args []string) (string, error) {
	if len(args) == 0 {
		return "", cmdErrf("empty command")
	}
	for i := range commands {
		if commands[i].name == args[0] {
			return commands[i].run(m, args[1:])
		}
	}
	return "", cmdErrf("unknown command %q (try \"help\")", args[0])
}

// ---------------------------------------------------------------------------
// Focus and stack manipulation
// ---------------------------------------------------------------------------

// focusedWorkspace returns the workspace on the focused output, or nil.
func (m *Model) focusedWorkspace() *Workspace {
	out, ok := m.Outputs[m.FocusedOutput]
	if !ok {
		return nil
	}
	return m.Workspaces[out.Workspace]
}

func cmdFocus(m *Model, args []string) (string, error) {
	const usage = "usage: focus next|prev|main|left|right|up|down|parent|mode_toggle"
	if len(args) != 1 {
		return "", cmdErrf(usage)
	}
	switch args[0] {
	case "next", "prev", "main", "left", "right", "up", "down", "parent", "mode_toggle":
	default:
		return "", cmdErrf(usage)
	}
	ws := m.focusedWorkspace()
	if ws == nil || ws.WindowCount() == 0 {
		return "", nil
	}
	switch args[0] {
	case "next", "prev", "main":
		all := ws.AllWindows()
		n := len(all)
		idx := indexOf(all, ws.Focus)
		var target int
		switch args[0] {
		case "next":
			if idx < 0 {
				idx = -1
			}
			target = (idx + 1 + n) % n
		case "prev":
			if idx < 0 {
				idx = 0
			}
			target = (idx - 1 + n) % n
		case "main":
			target = 0
		}
		m.setFocus(ws, all[target])
	case "left", "right", "up", "down":
		m.focusDirectional(ws, args[0])
	case "parent":
		m.focusParent(ws)
	case "mode_toggle":
		m.focusModeToggle(ws)
	}
	return "", nil
}

// swapWindowSlots exchanges the windows occupying indices i and j in
// ws.AllWindows(), keeping floating/tree membership consistent.
func (m *Model) swapWindowSlots(ws *Workspace, i, j int) bool {
	if ws == nil || i == j {
		return false
	}
	tiled := ws.TiledLeaves()
	tiledCount := len(tiled)
	all := ws.AllWindows()
	if i < 0 || j < 0 || i >= len(all) || j >= len(all) {
		return false
	}
	a, b := all[i], all[j]
	iTiled := i < tiledCount
	jTiled := j < tiledCount
	switch {
	case iTiled && jTiled:
		return swapLeafWindows(ws.Root, a, b)
	case !iTiled && !jTiled:
		fi, fj := i-tiledCount, j-tiledCount
		ws.Floating[fi], ws.Floating[fj] = ws.Floating[fj], ws.Floating[fi]
		return true
	default:
		var tiledID, floatID WindowID
		var floatIdx int
		if iTiled {
			tiledID, floatID, floatIdx = a, b, j-tiledCount
		} else {
			tiledID, floatID, floatIdx = b, a, i-tiledCount
		}
		leaf := findLeafNode(ws.Root, tiledID)
		if leaf == nil || floatIdx < 0 || floatIdx >= len(ws.Floating) {
			return false
		}
		leaf.Window = floatID
		if wf := m.Windows[floatID]; wf != nil {
			wf.Floating = false
		}
		ws.Floating[floatIdx] = tiledID
		if wt := m.Windows[tiledID]; wt != nil {
			wt.Floating = true
			m.initFloatRect(wt)
		}
		return true
	}
}

func cmdSwap(m *Model, args []string) (string, error) {
	if len(args) != 1 {
		return "", cmdErrf("usage: swap next|prev|main")
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", nil
	}
	all := ws.AllWindows()
	if len(all) < 2 {
		return "", nil
	}
	idx := indexOf(all, ws.Focus)
	if idx < 0 {
		return "", nil
	}
	n := len(all)
	var target int
	switch args[0] {
	case "next":
		target = (idx + 1) % n
	case "prev":
		target = (idx - 1 + n) % n
	case "main":
		target = 0
	default:
		return "", cmdErrf("usage: swap next|prev|main")
	}
	if target == idx {
		return "", nil
	}
	if m.swapWindowSlots(ws, idx, target) {
		m.validateFocusContainer(ws)
		m.pruneFocusHistory(ws)
		m.markChanged()
	}
	return "", nil
}

// cmdZoom implements xmonad's promote: move the focused window to the main
// position. If it is already the main window, swap it with the second
// window so repeated zooms cycle the top of the stack.
func cmdZoom(m *Model, _ []string) (string, error) {
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", nil
	}
	all := ws.AllWindows()
	if len(all) < 2 {
		return "", nil
	}
	idx := indexOf(all, ws.Focus)
	if idx < 0 {
		return "", nil
	}
	if idx == 0 {
		promoted := all[1]
		if m.swapWindowSlots(ws, 0, 1) {
			m.setFocus(ws, promoted)
			m.pruneFocusHistory(ws)
			m.markChanged()
		}
	} else {
		if m.swapWindowSlots(ws, idx, 0) {
			m.validateFocusContainer(ws)
			m.pruneFocusHistory(ws)
			m.markChanged()
		}
	}
	return "", nil
}

func cmdClose(m *Model, _ []string) (string, error) {
	w := m.FocusedWindow()
	if w == nil {
		return "", nil
	}
	m.CloseRequests = append(m.CloseRequests, w.ID)
	m.markChanged()
	return "", nil
}

// ---------------------------------------------------------------------------
// Workspaces
// ---------------------------------------------------------------------------

func cmdView(m *Model, args []string) (string, error) {
	if len(args) != 1 || args[0] == "" {
		return "", cmdErrf("usage: view <workspace>|next|prev")
	}
	switch args[0] {
	case "next":
		return "", m.viewRelative(1)
	case "prev":
		return "", m.viewRelative(-1)
	}
	return "", m.View(args[0], false)
}

func cmdPull(m *Model, args []string) (string, error) {
	if len(args) != 1 || args[0] == "" {
		return "", cmdErrf("usage: pull <workspace>")
	}
	return "", m.View(args[0], true)
}

// cycleWorkspaces returns the user-facing workspace names to cycle through
// with view next/prev: the default workspaces in their declared order,
// followed by any other non-empty workspaces in sorted order.
func (m *Model) cycleWorkspaces() []string {
	names := append([]string(nil), m.DefaultWorkspaces...)
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		seen[n] = true
	}
	var extra []string
	for _, internal := range m.sortedWorkspaceNames() {
		if isScratchpadWorkspace(internal) {
			continue
		}
		ws := m.Workspaces[internal]
		if ws.WindowCount() == 0 {
			continue
		}
		user := userWorkspaceName(internal)
		if !seen[user] {
			seen[user] = true
			extra = append(extra, user)
		}
	}
	sort.Strings(extra)
	return append(names, extra...)
}

// userWorkspaceName strips the locked-mode "@output" suffix from an
// internal workspace name.
func userWorkspaceName(internal string) string {
	if i := strings.LastIndexByte(internal, '@'); i > 0 {
		return internal[:i]
	}
	return internal
}

// viewRelative advances the focused output to the next or previous
// workspace in the cycle list.
func (m *Model) viewRelative(dir int) error {
	out, ok := m.Outputs[m.FocusedOutput]
	if !ok {
		return cmdErrf("no outputs")
	}
	names := m.cycleWorkspaces()
	if len(names) == 0 {
		return nil
	}
	cur := userWorkspaceName(out.Workspace)
	idx := -1
	for i, n := range names {
		if n == cur {
			idx = i
			break
		}
	}
	// Starting outside the list lands on the first or last entry.
	next := 0
	if idx >= 0 {
		next = (idx + dir + len(names)) % len(names)
	} else if dir < 0 {
		next = len(names) - 1
	}
	return m.View(names[next], false)
}

// View shows the user-facing workspace name on the focused output.
//
// If the workspace is already visible on another output: with greedy=false
// (xmonad's view) focus simply moves to that output; with greedy=true
// (xmonad's greedyView) the two outputs swap workspaces so the requested
// one appears on the focused output.
//
// In locked mode every output switches to its own expansion of the name in
// the same call, which the bridge applies in one atomic manage sequence.
func (m *Model) View(userName string, greedy bool) error {
	if len(m.Outputs) == 0 {
		return cmdErrf("no outputs")
	}
	if isScratchpadWorkspace(userName) {
		return cmdErrf("workspace %q does not exist", userName)
	}
	if m.Mode == ModeLocked {
		for _, outID := range m.outputOrder {
			name := m.ResolveWorkspace(userName, outID)
			ws := m.ensureWorkspace(name)
			if m.Outputs[outID].Workspace != name {
				m.hideScratchpadsShownOnOutput(outID)
			}
			m.Outputs[outID].Workspace = name
			m.Outputs[outID].workspaceAutoAssigned = false
			ws.FocusContainer = 0
		}
		m.markChanged()
		return nil
	}

	out := m.Outputs[m.FocusedOutput]
	name := m.ResolveWorkspace(userName, m.FocusedOutput)
	ws := m.ensureWorkspace(name)
	if isScratchpadWorkspace(name) {
		return cmdErrf("workspace %q does not exist", userName)
	}
	if out.Workspace == name {
		// Viewing the already-shown workspace is still an explicit choice:
		// it must not be replaced by a later rename-time restoration.
		out.workspaceAutoAssigned = false
		if ws.FocusContainer != 0 {
			ws.FocusContainer = 0
			m.markChanged()
		}
		return nil
	}
	if other := m.workspaceVisibleOn(name); other != 0 {
		if !greedy {
			m.FocusedOutput = other
			if ws.FocusContainer != 0 {
				ws.FocusContainer = 0
			}
			m.hideScratchpadsNotOnFocusedOutput()
			m.markChanged()
			return nil
		}
		m.hideScratchpadsShownOnOutput(other)
		m.Outputs[other].Workspace = out.Workspace
		m.Outputs[other].workspaceAutoAssigned = false
	}
	if ws.FocusContainer != 0 {
		ws.FocusContainer = 0
	}
	m.hideScratchpadsShownOnOutput(m.FocusedOutput)
	out.Workspace = name
	out.workspaceAutoAssigned = false
	m.markChanged()
	return nil
}

func cmdSend(m *Model, args []string) (string, error) {
	if len(args) != 1 || args[0] == "" {
		return "", cmdErrf("usage: send <workspace>")
	}
	w := m.FocusedWindow()
	if w == nil {
		return "", nil
	}
	name := m.ResolveWorkspace(args[0], m.FocusedOutput)
	m.MoveWindowToWorkspace(w, name)
	return "", nil
}

// MoveWindowToWorkspace moves a window to the named internal workspace,
// inserting it into the destination's tree or floating list and focusing it
// there.
func (m *Model) MoveWindowToWorkspace(w *Window, name string) {
	if w == nil || w.Workspace == name {
		return
	}
	originName := w.Workspace
	origin := m.Workspaces[originName]
	wasFocused := origin != nil && origin.Focus == w.ID
	parentID := w.Parent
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
	if origin != nil {
		m.resetFocusAfterRemoval(origin, w.ID, parentID, wasFocused)
	}
	m.setFocus(dst, w.ID)
	m.pruneFocusHistory(dst)
	m.markChanged()
}

// ---------------------------------------------------------------------------
// Outputs
// ---------------------------------------------------------------------------

func cmdFocusOutput(m *Model, args []string) (string, error) {
	if len(args) != 1 {
		return "", cmdErrf("usage: focus-output next|prev|left|right|up|down|<name>")
	}
	target := m.resolveOutput(args[0])
	if target == 0 {
		return "", nil
	}
	if target != m.FocusedOutput {
		m.FocusedOutput = target
		// Scratchpads are summoned on the output you are looking at:
		// focusing another output hides any shown elsewhere.
		m.hideScratchpadsNotOnFocusedOutput()
		m.markChanged()
	}
	return "", nil
}

func cmdSendToOutput(m *Model, args []string) (string, error) {
	if len(args) != 1 {
		return "", cmdErrf("usage: send-to-output next|prev|left|right|up|down|<name>")
	}
	w := m.FocusedWindow()
	if w == nil {
		return "", nil
	}
	target := m.resolveOutput(args[0])
	if target == 0 || target == m.FocusedOutput {
		return "", nil
	}
	m.MoveWindowToWorkspace(w, m.Outputs[target].Workspace)
	return "", nil
}

// resolveOutput maps a direction or output name to an output ID. Returns 0
// if there is no match (e.g. no output to the left).
func (m *Model) resolveOutput(arg string) OutputID {
	if len(m.outputOrder) == 0 {
		return 0
	}
	cur := -1
	for i, id := range m.outputOrder {
		if id == m.FocusedOutput {
			cur = i
			break
		}
	}
	switch arg {
	case "next":
		if cur < 0 {
			return m.outputOrder[0]
		}
		return m.outputOrder[(cur+1)%len(m.outputOrder)]
	case "prev":
		if cur < 0 {
			return m.outputOrder[0]
		}
		return m.outputOrder[(cur-1+len(m.outputOrder))%len(m.outputOrder)]
	case "left", "right", "up", "down":
		return m.outputInDirection(arg)
	default:
		for _, id := range m.outputOrder {
			if m.Outputs[id].Name == arg {
				return id
			}
		}
		return 0
	}
}

// outputInDirection returns the nearest output whose center lies in the
// given direction from the focused output's center, or 0.
func (m *Model) outputInDirection(dir string) OutputID {
	cur, ok := m.Outputs[m.FocusedOutput]
	if !ok {
		return 0
	}
	cx, cy := cur.Rect.Center()
	var best OutputID
	var bestDist int64 = 1<<63 - 1
	for _, id := range m.outputOrder {
		if id == m.FocusedOutput {
			continue
		}
		ox, oy := m.Outputs[id].Rect.Center()
		dx, dy := int64(ox-cx), int64(oy-cy)
		var ahead bool
		switch dir {
		case "left":
			ahead = dx < 0
		case "right":
			ahead = dx > 0
		case "up":
			ahead = dy < 0
		case "down":
			ahead = dy > 0
		}
		if !ahead {
			continue
		}
		dist := dx*dx + dy*dy
		if dist < bestDist {
			bestDist = dist
			best = id
		}
	}
	return best
}

// ---------------------------------------------------------------------------
// Layout options
// ---------------------------------------------------------------------------

const layoutUsage = "usage: layout splith|splitv|stacking|tabbed|monocle|floating|fibonacci|columns|tile | layout toggle split | layout toggle <layout> <layout>..."

const invalidLayoutSpecError = "invalid layout %q (want monocle|splith|splitv|stacking|tabbed|floating|fibonacci|columns|tile|left|right|top|bottom)"

func cmdLayout(m *Model, args []string) (string, error) {
	if len(args) == 0 {
		return "", cmdErrf(layoutUsage)
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", cmdErrf("no focused workspace")
	}
	if args[0] == "toggle" {
		if len(args) == 2 {
			if args[1] == "split" {
				m.toggleSplit(ws, !isSplitLayout(ws.Layout))
				return "", nil
			}
			return "", cmdErrf(layoutUsage)
		}
		if len(args) < 3 {
			return "", cmdErrf(layoutUsage)
		}
		specs := args[1:]
		for _, s := range specs {
			if !validLayoutSpec(s) {
				return "", cmdErrf(invalidLayoutSpecError, s)
			}
		}
		cur := currentLayoutSpec(ws)
		next := specs[0]
		for i, s := range specs {
			if s == cur {
				next = specs[(i+1)%len(specs)]
				break
			}
		}
		beforeLayout, beforeLoc := ws.Layout, ws.Params.MainLocation
		applyLayoutSpec(ws, next)
		if ws.Layout != beforeLayout || ws.Params.MainLocation != beforeLoc {
			m.markChanged()
		}
		return "", nil
	}
	if len(args) != 1 {
		return "", cmdErrf(layoutUsage)
	}
	name := LayoutName(args[0])
	if !ValidLayout(name) {
		return "", cmdErrf(layoutUsage)
	}
	m.applyLayoutName(ws, name)
	return "", nil
}

func cmdSplit(m *Model, args []string) (string, error) {
	const usage = "usage: split h|v|horizontal|vertical|splith|splitv"
	if len(args) != 1 {
		return "", cmdErrf(usage)
	}
	var axis SplitAxis
	switch args[0] {
	case "h", "horizontal", "splith":
		axis = AxisHorizontal
	case "v", "vertical", "splitv":
		axis = AxisVertical
	default:
		return "", cmdErrf(usage)
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", nil
	}
	target := m.targetNode(ws)
	if target == nil {
		return "", nil
	}
	if target.PendingAxis != axis {
		target.PendingAxis = axis
		m.markChanged()
	}
	return "", nil
}

func cmdToggleSplit(m *Model, args []string) (string, error) {
	if len(args) != 0 {
		return "", cmdErrf("usage: toggle-split")
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", nil
	}
	m.toggleSplit(ws, false)
	return "", nil
}

func cmdSetLayout(m *Model, args []string) (string, error) {
	if len(args) != 1 || !ValidLayout(LayoutName(args[0])) {
		return "", cmdErrf("usage: set-layout <layout>")
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", cmdErrf("no focused workspace")
	}
	m.applyLayoutName(ws, LayoutName(args[0]))
	return "", nil
}

// cmdCycleLayout advances the focused workspace to the next entry in a
// user-supplied list of layout specs. A spec is either "monocle" or a main
// location ("left", "right", "top", "bottom", which imply the tile layout).
// The current position in the cycle is derived from the workspace's actual
// layout state, so the command is stateless and the cycle stays coherent
// even if the layout is changed by other means in between.
func cmdCycleLayout(m *Model, args []string) (string, error) {
	if len(args) != 1 {
		return "", cmdErrf("usage: cycle-layout <layout>[,<layout>...] (e.g. cycle-layout monocle,left,top)")
	}
	specs := strings.Split(args[0], ",")
	if len(specs) < 2 {
		return "", cmdErrf("cycle-layout needs at least two layouts to cycle between")
	}
	for _, s := range specs {
		if !validLayoutSpec(s) {
			return "", cmdErrf(invalidLayoutSpecError, s)
		}
	}
	ws := m.focusedWorkspace()
	if ws == nil {
		return "", cmdErrf("no focused workspace")
	}
	cur := currentLayoutSpec(ws)
	next := specs[0]
	for i, s := range specs {
		if s == cur {
			next = specs[(i+1)%len(specs)]
			break
		}
	}
	applyLayoutSpec(ws, next)
	m.markChanged()
	return "", nil
}

// validLayoutSpec reports whether s is a valid cycle-layout entry.
func validLayoutSpec(s string) bool {
	switch LayoutName(s) {
	case LayoutMonocle, LayoutSplith, LayoutSplitV, LayoutStacking, LayoutTabbed, LayoutTile,
		LayoutFibonacci, LayoutColumns, LayoutFloating:
		return true
	}
	_, err := ParseMainLocation(s)
	return err == nil
}

// currentLayoutSpec returns the cycle-layout spec describing the
// workspace's current layout.
func currentLayoutSpec(ws *Workspace) string {
	if ws.Layout == LayoutTile {
		return string(ws.Params.MainLocation)
	}
	if ws.Layout == "" {
		return string(DefaultLayout)
	}
	return string(ws.Layout)
}

// applyLayoutSpec sets the workspace's layout to match a cycle-layout spec.
// Switching away from tile preserves the main location so cycling back to a
// tiled spec restores it.
func applyLayoutSpec(ws *Workspace, spec string) {
	if loc, err := ParseMainLocation(spec); err == nil {
		ws.Layout = LayoutTile
		ws.Params.MainLocation = loc
		return
	}
	ws.Layout = LayoutName(spec)
}

// setUsage lists every option the set command accepts. Returned whenever
// set is invoked without an option or with an unknown one, so the full
// surface is discoverable from the command line.
const setUsage = `usage: set <option> <value...>

layout (absolute values apply to every workspace; +/- to the focused one):
  main-ratio <r|+d|-d>             main area fraction of the output (0.1-0.9)
  main-count <n|+d|-d>             number of windows in the main area
  main-location left|right|top|bottom
  gaps <inner> <outer>             pixels between windows / at output edges
  smart-gaps on|off                drop the gaps when only one window is tiled
  default-layout <layout>          layout for new workspaces (also retargets workspaces on the old default)

appearance:
  border-width <px>
  border-color-focused 0xRRGGBB[AA]
  border-color-unfocused 0xRRGGBB[AA]
  border-color-urgent 0xRRGGBB[AA]
  smart-borders on|off             drop the borders when only one window is tiled
  xcursor-theme <name> [size]

behavior:
  focus-follows-cursor on|off
  session-restore on|off            persist/restore the window session (default off)`

// applyParams mutates the layout parameters everywhere an absolute set
// should reach: the default for new workspaces and every existing
// workspace.
func (m *Model) applyParams(f func(*LayoutParams)) {
	f(&m.DefaultParams)
	m.DefaultParams = m.DefaultParams.Clamp()
	for _, ws := range m.Workspaces {
		f(&ws.Params)
		ws.Params = ws.Params.Clamp()
	}
}

// isRelative reports whether a set value is a +/- adjustment rather than an
// absolute value.
func isRelative(s string) bool {
	return strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-")
}

func cmdSet(m *Model, args []string) (string, error) {
	if len(args) < 1 {
		return "", cmdErrf("%s", setUsage)
	}
	opt, vals := args[0], args[1:]
	ws := m.focusedWorkspace()
	switch opt {
	case "main-ratio":
		if len(vals) != 1 {
			return "", cmdErrf("usage: set main-ratio <ratio|+delta|-delta>")
		}
		if isRelative(vals[0]) {
			if ws == nil {
				return "", cmdErrf("no focused workspace")
			}
			v, err := parseAdjustFloat(vals[0], ws.Params.MainRatio)
			if err != nil {
				return "", err
			}
			ws.Params.MainRatio = v
			ws.Params = ws.Params.Clamp()
		} else {
			v, err := strconv.ParseFloat(vals[0], 64)
			if err != nil {
				return "", cmdErrf("invalid value %q", vals[0])
			}
			m.applyParams(func(p *LayoutParams) { p.MainRatio = v })
		}
	case "main-count":
		if len(vals) != 1 {
			return "", cmdErrf("usage: set main-count <n|+delta|-delta>")
		}
		if isRelative(vals[0]) {
			if ws == nil {
				return "", cmdErrf("no focused workspace")
			}
			v, err := parseAdjustInt(vals[0], ws.Params.MainCount)
			if err != nil {
				return "", err
			}
			ws.Params.MainCount = v
			ws.Params = ws.Params.Clamp()
		} else {
			v, err := strconv.Atoi(vals[0])
			if err != nil {
				return "", cmdErrf("invalid value %q", vals[0])
			}
			m.applyParams(func(p *LayoutParams) { p.MainCount = v })
		}
	case "main-location":
		if len(vals) != 1 {
			return "", cmdErrf("usage: set main-location left|right|top|bottom")
		}
		loc, err := ParseMainLocation(vals[0])
		if err != nil {
			return "", cmdErrf("%v", err)
		}
		m.applyParams(func(p *LayoutParams) { p.MainLocation = loc })
	case "gaps":
		if len(vals) != 2 {
			return "", cmdErrf("usage: set gaps <inner> <outer>")
		}
		inner, err1 := strconv.ParseInt(vals[0], 10, 32)
		outer, err2 := strconv.ParseInt(vals[1], 10, 32)
		if err1 != nil || err2 != nil || inner < 0 || outer < 0 {
			return "", cmdErrf("gaps must be non-negative integers")
		}
		m.applyParams(func(p *LayoutParams) {
			p.InnerGap = int32(inner)
			p.OuterGap = int32(outer)
		})
	case "smart-gaps":
		if len(vals) != 1 || (vals[0] != "on" && vals[0] != "off") {
			return "", cmdErrf("usage: set smart-gaps on|off")
		}
		on := vals[0] == "on"
		m.applyParams(func(p *LayoutParams) { p.SmartGaps = on })
	case "default-layout":
		if len(vals) != 1 || !ValidLayout(LayoutName(vals[0])) {
			return "", cmdErrf("usage: set default-layout splith|splitv|stacking|tabbed|monocle|floating|fibonacci|columns|tile")
		}
		newLayout := LayoutName(vals[0])
		oldLayout := m.defaultLayout()
		if oldLayout == newLayout {
			return "", nil
		}
		m.DefaultLayout = newLayout
		for _, ws := range m.Workspaces {
			if ws.Layout == oldLayout {
				ws.Layout = newLayout
			}
		}
		m.markChanged()
		return "", nil
	case "border-width":
		if len(vals) != 1 {
			return "", cmdErrf("usage: set border-width <px>")
		}
		n, err := strconv.ParseInt(vals[0], 10, 32)
		if err != nil || n < 0 {
			return "", cmdErrf("border width must be a non-negative integer")
		}
		m.Borders.Width = int32(n)
	case "border-color-focused", "border-color-unfocused", "border-color-urgent":
		if len(vals) != 1 {
			return "", cmdErrf("usage: set %s 0xRRGGBBAA", opt)
		}
		c, err := parseColor(vals[0])
		if err != nil {
			return "", err
		}
		switch opt {
		case "border-color-focused":
			m.Borders.FocusedColor = c
		case "border-color-unfocused":
			m.Borders.UnfocusedColor = c
		case "border-color-urgent":
			m.Borders.UrgentColor = c
		}
	case "smart-borders":
		if len(vals) != 1 || (vals[0] != "on" && vals[0] != "off") {
			return "", cmdErrf("usage: set smart-borders on|off")
		}
		m.Borders.SmartBorders = vals[0] == "on"
	case "focus-follows-cursor":
		if len(vals) != 1 || (vals[0] != "on" && vals[0] != "off") {
			return "", cmdErrf("usage: set focus-follows-cursor on|off")
		}
		m.FocusFollowsCursor = vals[0] == "on"
	case "session-restore":
		if len(vals) != 1 || (vals[0] != "on" && vals[0] != "off") {
			return "", cmdErrf("usage: set session-restore on|off")
		}
		m.SessionRestore = vals[0] == "on"
	case "xcursor-theme":
		if len(vals) < 1 || len(vals) > 2 {
			return "", cmdErrf("usage: set xcursor-theme <name> [size]")
		}
		size := int64(24)
		if len(vals) == 2 {
			var err error
			size, err = strconv.ParseInt(vals[1], 10, 32)
			if err != nil || size <= 0 {
				return "", cmdErrf("cursor size must be a positive integer")
			}
		}
		m.XcursorTheme = vals[0]
		m.XcursorSize = uint32(size)
	default:
		return "", cmdErrf("unknown option %q\n\n%s", opt, setUsage)
	}
	m.markChanged()
	return "", nil
}

// parseAdjustFloat parses either an absolute float or a +/- prefixed delta
// applied to cur.
func parseAdjustFloat(s string, cur float64) (float64, error) {
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		d, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, cmdErrf("invalid adjustment %q", s)
		}
		return cur + d, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, cmdErrf("invalid value %q", s)
	}
	return v, nil
}

// parseAdjustInt parses either an absolute int or a +/- prefixed delta.
func parseAdjustInt(s string, cur int) (int, error) {
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		d, err := strconv.Atoi(s)
		if err != nil {
			return 0, cmdErrf("invalid adjustment %q", s)
		}
		return cur + d, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, cmdErrf("invalid value %q", s)
	}
	return v, nil
}

// parseColor parses a 0xRRGGBBAA or RRGGBBAA color. A 6-digit value is
// treated as fully opaque.
func parseColor(s string) (uint32, error) {
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "#")
	switch len(s) {
	case 6:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return 0, cmdErrf("invalid color %q", s)
		}
		return uint32(v)<<8 | 0xff, nil
	case 8:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return 0, cmdErrf("invalid color %q", s)
		}
		return uint32(v), nil
	default:
		return 0, cmdErrf("invalid color %q (want RRGGBB or RRGGBBAA)", s)
	}
}

// ---------------------------------------------------------------------------
// Window state toggles
// ---------------------------------------------------------------------------

func cmdToggleFloat(m *Model, args []string) (string, error) {
	const usage = "usage: toggle-float [<w>x<h>]"
	if len(args) > 1 {
		return "", cmdErrf(usage)
	}
	var wantW, wantH int32
	hasSize := len(args) == 1
	if hasSize {
		parts := strings.Split(args[0], "x")
		if len(parts) != 2 {
			return "", cmdErrf(usage)
		}
		wv, err1 := strconv.ParseInt(parts[0], 10, 32)
		hv, err2 := strconv.ParseInt(parts[1], 10, 32)
		if err1 != nil || err2 != nil || wv <= 0 || hv <= 0 {
			return "", cmdErrf(usage)
		}
		wantW, wantH = int32(wv), int32(hv)
	}
	w := m.FocusedWindow()
	if w == nil {
		return "", nil
	}
	if w.Floating {
		m.setFloating(w, false)
		return "", nil
	}
	m.setFloating(w, true)
	if hasSize {
		if w.MinW > 0 && wantW < w.MinW {
			wantW = w.MinW
		}
		if w.MaxW > 0 && wantW > w.MaxW {
			wantW = w.MaxW
		}
		if w.MinH > 0 && wantH < w.MinH {
			wantH = w.MinH
		}
		if w.MaxH > 0 && wantH > w.MaxH {
			wantH = w.MaxH
		}
		if wantW < 1 {
			wantW = 1
		}
		if wantH < 1 {
			wantH = 1
		}
		area := m.outputAreaForWorkspace(w.Workspace)
		w.FloatRect = area.CenterIn(wantW, wantH)
		w.pendingFloatCenter = false
		m.markChanged()
	}
	return "", nil
}

func cmdToggleFullscreen(m *Model, _ []string) (string, error) {
	w := m.FocusedWindow()
	if w == nil {
		return "", nil
	}
	if w.FullscreenOn != 0 {
		w.FullscreenOn = 0
	} else {
		out := m.workspaceVisibleOn(w.Workspace)
		if out == 0 {
			out = m.FocusedOutput
		}
		if out == 0 {
			return "", cmdErrf("no output to fullscreen on")
		}
		w.FullscreenOn = out
	}
	m.markChanged()
	return "", nil
}

func cmdWorkspaceMode(m *Model, args []string) (string, error) {
	if len(args) != 1 {
		return "", cmdErrf("usage: workspace-mode independent|locked")
	}
	switch WorkspaceMode(args[0]) {
	case ModeIndependent, ModeLocked:
		if m.Mode != WorkspaceMode(args[0]) {
			m.Mode = WorkspaceMode(args[0])
			m.markChanged()
		}
		return "", nil
	}
	return "", cmdErrf("usage: workspace-mode independent|locked")
}

// ---------------------------------------------------------------------------
// Queries
// ---------------------------------------------------------------------------

func cmdGet(m *Model, args []string) (string, error) {
	if len(args) != 1 {
		return "", cmdErrf("usage: get state|outputs|windows|workspaces|settings|scratchpads")
	}
	var v any
	switch args[0] {
	case "state":
		v = m.Snapshot()
	case "outputs":
		v = m.Snapshot().Outputs
	case "windows":
		v = m.Snapshot().Windows
	case "workspaces":
		v = m.Snapshot().Workspaces
	case "settings":
		v = m.Snapshot().Settings
	case "scratchpads":
		v = m.Snapshot().Scratchpads
	default:
		return "", cmdErrf("usage: get state|outputs|windows|workspaces|settings|scratchpads")
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal state: %w", err)
	}
	return string(b), nil
}

func cmdExit(m *Model, _ []string) (string, error) {
	m.ExitRequested = true
	return "", nil
}

func cmdHelp(_ *Model, args []string) (string, error) {
	var b strings.Builder
	if len(args) == 1 {
		for i := range commands {
			if commands[i].name == args[0] {
				fmt.Fprintf(&b, "%s\n  %s\n", commands[i].usage, commands[i].summary)
				return b.String(), nil
			}
		}
		return "", cmdErrf("unknown command %q", args[0])
	}

	// Column width for the usage column: wide enough for most usages;
	// the few very long ones overflow onto their own line.
	const col = 44
	for gi, group := range helpGroups {
		if gi > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s:\n", group)
		for i := range commands {
			if commands[i].group != group {
				continue
			}
			usage := commands[i].usage
			if len(usage) > col {
				fmt.Fprintf(&b, "  %s\n  %-*s %s\n", usage, col, "", commands[i].summary)
			} else {
				fmt.Fprintf(&b, "  %-*s %s\n", col, usage, commands[i].summary)
			}
		}
	}
	b.WriteString("\nrun \"help <command>\" for one command, \"set\" for all options,\n")
	b.WriteString("\"input\" for device properties, \"list-bindings\" and \"rule list\" and\n")
	b.WriteString("\"get state\" for the current configuration")
	return b.String(), nil
}
