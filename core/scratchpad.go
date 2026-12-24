package core

import (
	"sort"
	"strings"
)

const scratchpadWorkspacePrefix = "scratchpad:"

// scratchpadWorkspace returns the hidden workspace name a scratchpad's
// windows are parked on.
func scratchpadWorkspace(name string) string { return scratchpadWorkspacePrefix + name }

// isScratchpadWorkspace reports whether name is a hidden scratchpad
// workspace (excluded from workspace cycling and automatic output assignment).
func isScratchpadWorkspace(name string) bool {
	return strings.HasPrefix(name, scratchpadWorkspacePrefix)
}

// cmdScratchpad implements: scratchpad <name>
//
// It toggles the window assigned to the scratchpad <name> (via a
// "scratchpad <name>" window rule): when parked on its hidden scratchpad
// workspace it is summoned to the focused workspace, floated and centered;
// otherwise it is parked again out of sight.
func cmdScratchpad(m *Model, args []string) (string, error) {
	if len(args) != 1 || args[0] == "" {
		return "", cmdErrf("usage: scratchpad <name>")
	}
	name := args[0]
	var target *Window
	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if w := m.Windows[id]; w != nil && w.Scratchpad == name {
			target = w
			break
		}
	}
	if target == nil {
		return "", nil
	}
	park := scratchpadWorkspace(name)
	if target.Workspace == park {
		dstName := m.currentWorkspaceName()
		if w := m.ensureWorkspace(dstName); w != nil {
			m.MoveWindowToWorkspace(target, dstName)
			m.setFloating(target, true)
			area := m.outputAreaForWorkspace(target.Workspace)
			w0, h0 := target.FloatRect.W, target.FloatRect.H
			if w0 <= 0 || h0 <= 0 {
				if target.ActualW > 0 && target.ActualH > 0 {
					w0, h0 = target.ActualW, target.ActualH
				} else {
					w0, h0 = area.W/2, area.H/2
				}
			}
			target.FloatRect = area.CenterIn(w0, h0)
			target.pendingFloatCenter = false
			m.setFocus(w, target.ID)
			m.markChanged()
		}
	} else {
		m.MoveWindowToWorkspace(target, park)
	}
	return "", nil
}

// carryStickyWindows moves the sticky windows of from to to when an output
// switches workspace, so they stay visible on the newly shown workspace.
func (m *Model) carryStickyWindows(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	ws := m.Workspaces[from]
	if ws == nil {
		return
	}
	var sticky []WindowID
	for _, id := range ws.AllWindows() {
		if w := m.Windows[id]; w != nil && w.Sticky {
			sticky = append(sticky, id)
		}
	}
	for _, id := range sticky {
		w := m.Windows[id]
		if w == nil {
			continue
		}
		m.moveWindowToWorkspaceNoFocus(w, to)
		m.markChanged()
	}
}

// moveWindowToWorkspaceNoFocus moves w to the named workspace without
// changing focus (used for sticky windows carried across a workspace switch).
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
	if origin != nil {
		m.resetFocusAfterRemoval(origin, w.ID, w.Parent, wasFocused)
	}
	m.markChanged()
}
