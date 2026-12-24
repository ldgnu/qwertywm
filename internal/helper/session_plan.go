package helper

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// RestoreEnv carries planning inputs that are not part of the saved session
// or the current compositor state.
type RestoreEnv struct {
	Deny []string
	Home string
}

// PlanLaunch is one application launch that must be spawned once for one or
// more pending expectations.
type PlanLaunch struct {
	Launch  Launch
	Expects []int // indexes into Plan.Expectations
}

// Plan is the pure, ordered restore plan produced by PlanRestore.
type Plan struct {
	// WorkspaceCmds run first: restore-workspace and focus-output commands.
	WorkspaceCmds [][]string
	// ExistingCmds are restore-window commands for windows already present
	// in the current state (manual restore) — no respawn needed.
	ExistingCmds [][]string
	// ExistingFocus holds live window IDs that must receive focus at the end.
	ExistingFocus []uint64
	// Launches are spawned once each, in session order.
	Launches []PlanLaunch
	// Expectations are the saved windows waiting for a newly spawned window.
	Expectations []SessionWindow
	// Log records planning decisions and issues.
	Log []string
}

// sortedSessionWindows returns a copy of the session windows in stable
// order (by Order, preserving slice order for ties).
func sortedSessionWindows(s Session) []SessionWindow {
	wins := append([]SessionWindow(nil), s.Windows...)
	sort.SliceStable(wins, func(i, j int) bool { return wins[i].Order < wins[j].Order })
	return wins
}

func restoreWindowArgs(id uint64, w SessionWindow) []string {
	args := []string{"restore-window", strconv.FormatUint(id, 10)}
	if w.Workspace != "" {
		args = append(args, "workspace", w.Workspace)
	}
	if w.Floating {
		if w.Rect != nil {
			args = append(args, "floating",
				strconv.Itoa(w.Rect.X), strconv.Itoa(w.Rect.Y),
				strconv.Itoa(w.Rect.W), strconv.Itoa(w.Rect.H))
		} else {
			args = append(args, "floating")
		}
	} else {
		args = append(args, "tiled")
	}
	if w.Fullscreen {
		args = append(args, "fullscreen", "on")
	} else {
		args = append(args, "fullscreen", "off")
	}
	if w.Sticky {
		args = append(args, "sticky", "on")
	}
	if w.Scratchpad != "" {
		args = append(args, "scratchpad", w.Scratchpad)
	}
	if w.Decoration != "" {
		args = append(args, "decoration", w.Decoration)
	}
	if w.BorderWidth != nil {
		args = append(args, "border-width", strconv.Itoa(int(*w.BorderWidth)))
	}
	if w.BorderColorFocused != nil {
		args = append(args, "border-color-focused", fmt.Sprintf("0x%08x", *w.BorderColorFocused))
	}
	if w.BorderColorUnfocused != nil {
		args = append(args, "border-color-unfocused", fmt.Sprintf("0x%08x", *w.BorderColorUnfocused))
	}
	if w.BorderColorUrgent != nil {
		args = append(args, "border-color-urgent", fmt.Sprintf("0x%08x", *w.BorderColorUrgent))
	}
	return args
}

func restoreWorkspaceArgs(output, ws, layout string, p LayoutParams) []string {
	if layout == "" {
		layout = "splith"
	}
	args := []string{"restore-workspace", output, ws, layout}
	if p.MainRatio != 0 {
		args = append(args, fmt.Sprintf("main-ratio=%g", p.MainRatio))
	}
	if p.MainCount != 0 {
		args = append(args, fmt.Sprintf("main-count=%d", p.MainCount))
	}
	if p.MainLocation != "" {
		args = append(args, "main-location="+p.MainLocation)
	}
	return args
}

// PlanRestore builds a deterministic restore plan from a saved session and
// the current compositor state. It performs no I/O and no mutations.
func PlanRestore(session Session, current State, env RestoreEnv) Plan {
	var plan Plan
	logf := func(format string, args ...any) {
		plan.Log = append(plan.Log, fmt.Sprintf(format, args...))
	}
	if session.Version != SessionVersion {
		logf("unsupported session version %d; nothing to restore", session.Version)
		return plan
	}
	session, issues := SanitizeSession(session)
	for _, issue := range issues {
		logf("%s", issue)
	}
	deny := env.Deny
	if deny == nil {
		deny = DefaultDeny
	}

	curOutputs := make(map[string]Output, len(current.Outputs))
	var firstOutput string
	for _, o := range current.Outputs {
		if o.Name == "" {
			continue
		}
		curOutputs[o.Name] = o
		if firstOutput == "" {
			firstOutput = o.Name
		}
	}
	focusedOutput := current.FocusedOutput
	if focusedOutput == "" || curOutputs[focusedOutput].Name == "" {
		focusedOutput = FocusedName(current.Outputs)
	}
	if focusedOutput == "" {
		focusedOutput = firstOutput
	}

	// Index saved workspaces by name and keep session order.
	wsByName := make(map[string]SessionWorkspace, len(session.Workspaces))
	for _, ws := range session.Workspaces {
		wsByName[ws.Name] = ws
	}
	handleWorkspace := func(output, wsName string, visible bool, fallbackOutput string) {
		if wsName == "" {
			return
		}
		ws, ok := wsByName[wsName]
		if !ok {
			ws = SessionWorkspace{Name: wsName, Output: fallbackOutput, Visible: visible}
		}
		plan.WorkspaceCmds = append(plan.WorkspaceCmds, restoreWorkspaceArgs(output, wsName, ws.Layout, ws.Params))
	}

	handled := make(map[string]bool)
	// 1. Saved outputs that exist today: make their workspace visible.
	for _, o := range session.Outputs {
		if o.Name == "" {
			continue
		}
		wsName := o.Workspace
		if wsName == "" {
			// Fall back to the workspace marked visible on this output.
			for _, ws := range session.Workspaces {
				if ws.Visible && (ws.Output == o.Name || ws.Output == "") {
					wsName = ws.Name
					break
				}
			}
		}
		if wsName == "" {
			continue
		}
		if _, exists := curOutputs[o.Name]; !exists {
			logf("output %q not present; workspace %q left hidden", o.Name, wsName)
			if !handled[wsName] {
				handleWorkspace("-", wsName, false, o.Name)
				handled[wsName] = true
			}
			continue
		}
		handleWorkspace(o.Name, wsName, true, o.Name)
		handled[wsName] = true
	}
	// 2. Any other saved workspace: show it on its output when that output
	// still exists; otherwise preserve layout/params hidden.
	for _, ws := range session.Workspaces {
		if handled[ws.Name] {
			continue
		}
		if ws.Visible && ws.Output != "" {
			if _, exists := curOutputs[ws.Output]; exists {
				handleWorkspace(ws.Output, ws.Name, true, ws.Output)
				handled[ws.Name] = true
				continue
			}
			logf("output %q not present; workspace %q left hidden", ws.Output, ws.Name)
		}
		handleWorkspace("-", ws.Name, ws.Visible, ws.Output)
		handled[ws.Name] = true
	}
	// 4. Focus the saved focused output if it exists.
	if session.FocusedOutput != "" {
		if _, exists := curOutputs[session.FocusedOutput]; exists {
			plan.WorkspaceCmds = append(plan.WorkspaceCmds, []string{"focus-output", session.FocusedOutput})
		} else {
			logf("focused output %q not present; keeping current focus %q", session.FocusedOutput, focusedOutput)
		}
	}

	// Current windows sorted by ID, for existing-window matching.
	curWins := append([]Window(nil), current.Windows...)
	sort.SliceStable(curWins, func(i, j int) bool { return curWins[i].ID < curWins[j].ID })
	usedCurrent := make(map[uint64]bool)

	launchByID := make(map[int]Launch, len(session.Launches))
	for _, l := range session.Launches {
		launchByID[l.ID] = l
	}
	launchIndex := make(map[int]int) // launch id -> index in plan.Launches

	wins := sortedSessionWindows(session)
	for _, w := range wins {
		if isDenied("", w.AppID, deny) {
			logf("skipping denied window app_id=%q", w.AppID)
			continue
		}
		// Try to satisfy this entry with an already-open window.
		var matched *Window
		for i := range curWins {
			c := &curWins[i]
			if usedCurrent[c.ID] {
				continue
			}
			if c.AppID != w.AppID {
				continue
			}
			if w.Title != "" && c.Title != w.Title {
				continue
			}
			if w.Workspace != "" && c.Workspace != w.Workspace {
				continue
			}
			matched = c
			break
		}
		if matched != nil {
			usedCurrent[matched.ID] = true
			plan.ExistingCmds = append(plan.ExistingCmds, restoreWindowArgs(matched.ID, w))
			if w.Focused {
				plan.ExistingFocus = append(plan.ExistingFocus, matched.ID)
			}
			logf("existing window %d satisfies %q (%s) on workspace %q",
				matched.ID, w.Title, w.AppID, w.Workspace)
			continue
		}
		if w.LaunchID < 0 {
			logf("no launch available for window %q (%s); skipping", w.Title, w.AppID)
			continue
		}
		l, ok := launchByID[w.LaunchID]
		if !ok {
			logf("window %q references missing launch %d; skipping", w.Title, w.LaunchID)
			continue
		}
		if l.Exe != "" {
			base := l.Exe
			if i := strings.LastIndexByte(base, '/'); i >= 0 {
				base = base[i+1:]
			}
			if isDenied(base, "", deny) {
				logf("skipping denied launch %q", l.Exe)
				continue
			}
		}
		idx, ok := launchIndex[w.LaunchID]
		if !ok {
			idx = len(plan.Launches)
			launchIndex[w.LaunchID] = idx
			plan.Launches = append(plan.Launches, PlanLaunch{Launch: l})
		}
		expIdx := len(plan.Expectations)
		plan.Expectations = append(plan.Expectations, w)
		plan.Launches[idx].Expects = append(plan.Launches[idx].Expects, expIdx)
	}
	return plan
}

// FormatPlan renders a human-readable representation of a restore plan for
// --dry-run and logs.
func FormatPlan(plan Plan) string {
	var b strings.Builder
	b.WriteString("session restore plan:\n")
	for _, c := range plan.WorkspaceCmds {
		b.WriteString("  cmd: " + strings.Join(c, " ") + "\n")
	}
	for _, c := range plan.ExistingCmds {
		b.WriteString("  existing: " + strings.Join(c, " ") + "\n")
	}
	for _, id := range plan.ExistingFocus {
		fmt.Fprintf(&b, "  existing-focus: window %d\n", id)
	}
	for _, l := range plan.Launches {
		fmt.Fprintf(&b, "  launch %d: argv=%v cwd=%q app_id=%q windows=%d\n",
			l.Launch.ID, l.Launch.Argv, l.Launch.Cwd, l.Launch.AppID, len(l.Expects))
	}
	for i, e := range plan.Expectations {
		fmt.Fprintf(&b, "  expect %d: app_id=%q title=%q ws=%q out=%q floating=%v fullscreen=%v focused=%v launch=%d\n",
			i, e.AppID, e.Title, e.Workspace, e.Output, e.Floating, e.Fullscreen, e.Focused, e.LaunchID)
	}
	for _, l := range plan.Log {
		b.WriteString("  log: " + l + "\n")
	}
	return b.String()
}

// MatchWindow reports whether a candidate live window matches a saved
// expectation by identity (app_id exact and title equal/prefix when the
// saved title is non-empty).
func MatchWindow(entry SessionWindow, cand Window) bool {
	if entry.AppID == "" || entry.AppID != cand.AppID {
		return false
	}
	if entry.Title == "" {
		return true
	}
	if cand.Title == entry.Title {
		return true
	}
	return titlePrefixMatch(entry.Title, cand.Title)
}

func titlePrefixMatch(saved, live string) bool {
	if saved == "" || live == "" {
		return false
	}
	return strings.HasPrefix(live, saved) || strings.HasPrefix(saved, live)
}
