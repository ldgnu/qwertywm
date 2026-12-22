package helper

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// RestartSnapshot is the state captured from the old qwertywm before it is
// terminated. It is written to a private temporary file (0600) as a crash
// safety net and kept in memory for the actual restore.
const (
	RestartSnapshotVersion = 1
	MaxRestartSnapshotSize = 4 << 20
)

type RestartSnapshot struct {
	Version int    `json:"version"`
	SavedAt string `json:"saved_at,omitempty"`
	Socket  string `json:"socket,omitempty"`
	State   State  `json:"state"`
}

// DefaultRestartSnapshotPath returns
// $XDG_RUNTIME_DIR/qwertywm-restart-<pid>.json (or the temp dir fallback).
// QWERTYWM_RESTART_SNAPSHOT overrides it (used by tests).
func DefaultRestartSnapshotPath() string {
	if p := os.Getenv("QWERTYWM_RESTART_SNAPSHOT"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, fmt.Sprintf("qwertywm-restart-%d.json", os.Getpid()))
}

func WriteRestartSnapshot(path string, snap RestartSnapshot) error {
	if snap.Version == 0 {
		snap.Version = RestartSnapshotVersion
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > MaxRestartSnapshotSize {
		return fmt.Errorf("restart snapshot too large (%d bytes)", len(data))
	}
	return AtomicWrite(path, data, 0o600)
}

func LoadRestartSnapshot(path string) (RestartSnapshot, error) {
	var snap RestartSnapshot
	fi, err := os.Lstat(path)
	if err != nil {
		return snap, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return snap, fmt.Errorf("restart snapshot is a symlink")
	}
	if !fi.Mode().IsRegular() {
		return snap, fmt.Errorf("restart snapshot is not regular")
	}
	if fi.Size() > MaxRestartSnapshotSize {
		return snap, fmt.Errorf("restart snapshot too large")
	}
	if err := checkOwner(fi); err != nil {
		return snap, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return snap, err
	}
	defer f.Close()
	data, err := readLimited(f, MaxRestartSnapshotSize)
	if err != nil {
		return snap, err
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		return snap, fmt.Errorf("invalid restart snapshot JSON: %w", err)
	}
	if snap.Version != RestartSnapshotVersion {
		return snap, fmt.Errorf("unsupported restart snapshot version %d", snap.Version)
	}
	return snap, nil
}

// RestartMatch records one old window mapped to its new id after hot restart.
type RestartMatch struct {
	OldID uint64
	NewID uint64
	By    string
}

// RestartWindowCmd is a restore-window command tagged with the old/new ids it
// restores so the runner can report how many windows were restored.
type RestartWindowCmd struct {
	OldID uint64
	NewID uint64
	Args  []string
}

// RestartPlan is the deterministic sequence of commands needed to reapply the
// old session state to the fresh qwertywm instance.
type RestartPlan struct {
	WorkspaceCmds [][]string
	WindowCmds    []RestartWindowCmd
	FocusArgs     []string
	Matches       []RestartMatch
	Unmatched     []Window
	Log           []string
}

// matchRestartWindows maps old windows to new windows, preferring the river
// v4 identifier and falling back to app_id + title (and PID as a tie-breaker).
// Both sides are sorted by id so results are deterministic and independent of
// JSON ordering.
func matchRestartWindows(oldWins, newWins []Window) (matches []RestartMatch, unmatched []Window, byOld map[uint64]uint64) {
	oldSorted := append([]Window(nil), oldWins...)
	newSorted := append([]Window(nil), newWins...)
	sort.SliceStable(oldSorted, func(i, j int) bool { return oldSorted[i].ID < oldSorted[j].ID })
	sort.SliceStable(newSorted, func(i, j int) bool { return newSorted[i].ID < newSorted[j].ID })
	byOld = make(map[uint64]uint64, len(oldSorted))
	usedNew := make(map[uint64]bool, len(newSorted))
	add := func(ow, nw Window, by string) {
		if usedNew[nw.ID] {
			return
		}
		usedNew[nw.ID] = true
		byOld[ow.ID] = nw.ID
		matches = append(matches, RestartMatch{OldID: ow.ID, NewID: nw.ID, By: by})
	}

	// Pass 1: exact compositor identifier (river-window-management-v1 v4).
	for _, ow := range oldSorted {
		if ow.Identifier == "" {
			continue
		}
		for _, nw := range newSorted {
			if usedNew[nw.ID] || nw.Identifier == "" {
				continue
			}
			if nw.Identifier == ow.Identifier {
				add(ow, nw, "identifier")
				break
			}
		}
	}

	// Pass 2: identity fallback (app_id + equal/prefix title, with PID and
	// exact title preferred over FIFO).
	for _, ow := range oldSorted {
		if _, ok := byOld[ow.ID]; ok {
			continue
		}
		bestIdx := -1
		bestRank := 99
		bestBy := ""
		for i, nw := range newSorted {
			if usedNew[nw.ID] {
				continue
			}
			rank, by, ok := restartFallbackRank(ow, nw)
			if !ok {
				continue
			}
			if rank < bestRank {
				bestRank = rank
				bestIdx = i
				bestBy = by
			}
		}
		if bestIdx >= 0 {
			add(ow, newSorted[bestIdx], bestBy)
		}
	}

	unmatched = make([]Window, 0)
	for _, ow := range oldSorted {
		if _, ok := byOld[ow.ID]; !ok {
			unmatched = append(unmatched, ow)
		}
	}
	return matches, unmatched, byOld
}

func restartFallbackRank(old, cand Window) (int, string, bool) {
	if old.AppID == "" || old.AppID != cand.AppID {
		return 0, "", false
	}
	pidMatch := old.PID > 0 && cand.PID == old.PID
	titleEq := old.Title != "" && cand.Title == old.Title
	titlePrefix := old.Title != "" && titlePrefixMatch(old.Title, cand.Title)
	if old.Title != "" && !titleEq && !titlePrefix && !pidMatch {
		return 0, "", false
	}
	switch {
	case pidMatch && titleEq:
		return 0, "pid+app_id+title", true
	case pidMatch:
		return 1, "pid+app_id", true
	case titleEq:
		return 2, "app_id+title", true
	case titlePrefix:
		return 3, "app_id+title-prefix", true
	default: // old.Title == "" and same app_id
		return 4, "app_id", true
	}
}

// RestartReady reports whether all old windows are present in current (or old
// had no windows at all). It is used to poll the fresh qwertywm after launch.
func RestartReady(old, current State) bool {
	if len(old.Windows) == 0 {
		return true
	}
	_, unmatched, _ := matchRestartWindows(old.Windows, current.Windows)
	return len(unmatched) == 0 && len(current.Windows) >= len(old.Windows)
}

func restartRectForWindow(w Window) *Rect {
	var r Rect
	if w.FloatRect != nil && w.FloatRect.Width > 0 && w.FloatRect.Height > 0 {
		r = Rect{X: w.FloatRect.X, Y: w.FloatRect.Y, W: w.FloatRect.Width, H: w.FloatRect.Height}
	} else if !w.Fullscreen && w.Width > 0 && w.Height > 0 {
		// For non-fullscreen floating windows the arrangement rect is the
		// float rect. A fullscreen window's placement is the output rect, so
		// without an explicit FloatRect we let restore-window re-center it.
		r = Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
	} else {
		return nil
	}
	if r.W <= 0 || r.H <= 0 || r.W > 16384 || r.H > 16384 ||
		r.X < -32768 || r.X > 32768 || r.Y < -32768 || r.Y > 32768 {
		return nil
	}
	return &r
}

// PlanRestart builds the restore sequence for a hot WM restart. It is pure:
// it only computes commands and never performs I/O or mutations.
func PlanRestart(old, current State) RestartPlan {
	var plan RestartPlan
	logf := func(format string, args ...any) {
		plan.Log = append(plan.Log, fmt.Sprintf(format, args...))
	}

	curOutputs := make(map[string]Output, len(current.Outputs))
	for _, o := range current.Outputs {
		if o.Name != "" {
			curOutputs[o.Name] = o
		}
	}
	wsByName := make(map[string]Workspace, len(old.Workspaces))
	for _, ws := range old.Workspaces {
		if ws.Name != "" {
			wsByName[ws.Name] = ws
		}
	}
	addWorkspace := func(output, name string) {
		if name == "" {
			return
		}
		ws, ok := wsByName[name]
		if !ok {
			ws = Workspace{Name: name, Layout: "splith"}
		}
		plan.WorkspaceCmds = append(plan.WorkspaceCmds,
			restoreWorkspaceArgs(output, name, ws.Layout, ws.Params))
	}

	handled := make(map[string]bool)
	// 1. Visible workspace of every old output that still exists.
	for _, o := range old.Outputs {
		if o.Name == "" {
			continue
		}
		wsName := o.Workspace
		if wsName == "" {
			for _, ws := range old.Workspaces {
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
			logf("output %q no está presente; workspace %q queda oculto", o.Name, wsName)
			if !handled[wsName] {
				addWorkspace("-", wsName)
				handled[wsName] = true
			}
			continue
		}
		addWorkspace(o.Name, wsName)
		handled[wsName] = true
	}
	// 2. Remaining workspaces: preserve layout/params (visible ones on their
	// output if it exists, everything else hidden via "-").
	for _, ws := range old.Workspaces {
		if ws.Name == "" || handled[ws.Name] {
			continue
		}
		if ws.Visible && ws.Output != "" {
			if _, exists := curOutputs[ws.Output]; exists {
				addWorkspace(ws.Output, ws.Name)
				handled[ws.Name] = true
				continue
			}
			logf("output %q no está presente; workspace %q queda oculto", ws.Output, ws.Name)
		}
		addWorkspace("-", ws.Name)
		handled[ws.Name] = true
	}
	// 3. Focus the old focused output if it still exists.
	if old.FocusedOutput != "" {
		if _, exists := curOutputs[old.FocusedOutput]; exists {
			plan.WorkspaceCmds = append(plan.WorkspaceCmds,
				[]string{"focus-output", old.FocusedOutput})
		} else {
			logf("output enfocado %q no está presente; se conserva el foco actual", old.FocusedOutput)
		}
	}

	// 4. Match live windows by identifier/identity and build restore commands.
	matches, unmatched, byOld := matchRestartWindows(old.Windows, current.Windows)
	plan.Matches = matches
	plan.Unmatched = unmatched
	for _, m := range matches {
		logf("ventana vieja %d -> nueva %d (%s)", m.OldID, m.NewID, m.By)
	}
	for _, w := range unmatched {
		logf("ventana vieja %d (%s %q ws=%s) no reapareció", w.ID, w.AppID, w.Title, w.Workspace)
	}

	oldSorted := append([]Window(nil), old.Windows...)
	sort.SliceStable(oldSorted, func(i, j int) bool { return oldSorted[i].ID < oldSorted[j].ID })
	focusedOld := old.FocusedWindow
	if focusedOld == 0 {
		for _, w := range oldSorted {
			if w.Focused {
				focusedOld = w.ID
				break
			}
		}
	}
	for _, ow := range oldSorted {
		nid, ok := byOld[ow.ID]
		if !ok {
			continue
		}
		entry := SessionWindow{
			AppID:      ow.AppID,
			Title:      ow.Title,
			Workspace:  ow.Workspace,
			Floating:   ow.Floating,
			Fullscreen: ow.Fullscreen,
		}
		if ow.Floating {
			entry.Rect = restartRectForWindow(ow)
		}
		plan.WindowCmds = append(plan.WindowCmds, RestartWindowCmd{
			OldID: ow.ID,
			NewID: nid,
			Args:  restoreWindowArgs(nid, entry),
		})
	}
	if focusedOld != 0 {
		if nid, ok := byOld[focusedOld]; ok {
			plan.FocusArgs = []string{"restore-window", strconv.FormatUint(nid, 10), "focus"}
		} else {
			logf("ventana enfocada %d no reapareció; no se reaplica foco", focusedOld)
		}
	}
	return plan
}

// FormatRestartPlan renders the plan for logs/tests.
func FormatRestartPlan(plan RestartPlan) string {
	var b strings.Builder
	b.WriteString("restart plan:\n")
	for _, c := range plan.WorkspaceCmds {
		b.WriteString("  cmd: " + strings.Join(c, " ") + "\n")
	}
	for _, wc := range plan.WindowCmds {
		fmt.Fprintf(&b, "  window %d->%d: %s\n", wc.OldID, wc.NewID, strings.Join(wc.Args, " "))
	}
	if len(plan.FocusArgs) > 0 {
		b.WriteString("  focus: " + strings.Join(plan.FocusArgs, " ") + "\n")
	}
	for _, line := range plan.Log {
		b.WriteString("  log: " + line + "\n")
	}
	return b.String()
}
