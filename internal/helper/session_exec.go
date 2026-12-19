package helper

import (
	"fmt"
	"sort"
	"strconv"
	"time"
)

// RestoreDeps are the injectable side effects of the restore executor.
type RestoreDeps struct {
	Spawn   func(argv []string, cwd string) (int, error)
	State   func() (State, error)
	Command func(args ...string) error
	Proc    ProcReader
	Now     func() time.Time
	Sleep   func(time.Duration)
	Log     func(string)
	Timeout time.Duration
	DryRun  bool
	Initial State
	Deny    []string
}

// RestoreReport summarizes what Execute did.
type RestoreReport struct {
	Launched  []int
	Matched   int
	Existing  int
	Unmatched []SessionWindow
	Errors    []string
}

type launchRuntime struct {
	launch    PlanLaunch
	pid       int
	active    bool
	spawnPoll int
}

const restorePollInterval = 100 * time.Millisecond

// Execute runs a restore plan with bounded polling. It applies workspace and
// existing-window commands, launches each needed app once (no shell, no
// Wait), correlates newly appearing windows to expectations by PID/descendant
// then identity/FIFO, applies restore-window, and finally applies focus.
func Execute(plan Plan, deps RestoreDeps) RestoreReport {
	var report RestoreReport
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Sleep == nil {
		deps.Sleep = time.Sleep
	}
	if deps.Log == nil {
		deps.Log = func(string) {}
	}
	if deps.Proc == nil {
		deps.Proc = ProcFSReader{}
	}
	if deps.Command == nil {
		deps.Command = func(...string) error { return nil }
	}
	if deps.State == nil {
		deps.State = func() (State, error) { return deps.Initial, nil }
	}
	if deps.Spawn == nil {
		deps.Spawn = func([]string, string) (int, error) {
			return 0, fmt.Errorf("spawn unavailable")
		}
	}
	if deps.Timeout <= 0 {
		deps.Timeout = 3 * time.Second
	}
	logf := func(format string, args ...any) {
		deps.Log(fmt.Sprintf(format, args...))
	}
	recordErr := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		report.Errors = append(report.Errors, msg)
		logf("error: %s", msg)
	}

	if deps.DryRun {
		logf("dry-run: no commands executed")
		return report
	}

	// Phase 1: workspaces/outputs/focus commands, then existing windows.
	for _, c := range plan.WorkspaceCmds {
		if err := deps.Command(c...); err != nil {
			recordErr("command %v: %v", c, err)
		}
	}
	for _, c := range plan.ExistingCmds {
		if err := deps.Command(c...); err != nil {
			recordErr("command %v: %v", c, err)
		}
		report.Existing++
	}
	focusIDs := append([]uint64(nil), plan.ExistingFocus...)

	// Phase 2: launch each needed app once.
	initialIDs := make(map[uint64]bool, len(deps.Initial.Windows))
	for _, w := range deps.Initial.Windows {
		initialIDs[w.ID] = true
	}
	pending := make(map[int]bool, len(plan.Expectations))
	for i := range plan.Expectations {
		pending[i] = true
	}
	runtimes := make([]*launchRuntime, len(plan.Launches))
	byLaunchID := make(map[int]*launchRuntime, len(plan.Launches))
	for i, pl := range plan.Launches {
		rt := &launchRuntime{launch: pl, spawnPoll: 0}
		runtimes[i] = rt
		byLaunchID[pl.Launch.ID] = rt
		if len(pl.Launch.Argv) == 0 || pl.Launch.Argv[0] == "" {
			recordErr("launch %d has empty argv; skipping", pl.Launch.ID)
			dropExpectations(pl.Expects, pending, plan.Expectations, &report)
			continue
		}
		pid, err := deps.Spawn(pl.Launch.Argv, pl.Launch.Cwd)
		if err != nil {
			recordErr("spawn launch %d %v: %v", pl.Launch.ID, pl.Launch.Argv, err)
			dropExpectations(pl.Expects, pending, plan.Expectations, &report)
			continue
		}
		rt.pid = pid
		rt.active = true
		report.Launched = append(report.Launched, pid)
		logf("launched %d (%v) pid=%d", pl.Launch.ID, pl.Launch.Argv, pid)
	}

	deny := deps.Deny
	if deny == nil {
		deny = DefaultDeny
	}
	matchedLive := make(map[uint64]bool)
	deadline := deps.Now().Add(deps.Timeout)
	pollIndex := 0
	stateErrLogged := false

	for {
		if len(pending) == 0 {
			break
		}
		if pollIndex > 0 && !deps.Now().Before(deadline) {
			break
		}
		st, err := deps.State()
		pollIndex++
		if err != nil {
			if !stateErrLogged {
				recordErr("get state: %v", err)
				stateErrLogged = true
			}
		} else {
			cands := append([]Window(nil), st.Windows...)
			sort.SliceStable(cands, func(i, j int) bool { return cands[i].ID < cands[j].ID })
			for _, cand := range cands {
				if initialIDs[cand.ID] || matchedLive[cand.ID] {
					continue
				}
				if isDenied("", cand.AppID, deny) {
					continue
				}
				expIdx, ok := pickExpectation(cand, pending, plan.Expectations, runtimes, deps.Proc, pollIndex)
				if !ok {
					continue
				}
				w := plan.Expectations[expIdx]
				args := restoreWindowArgs(cand.ID, w)
				if err := deps.Command(args...); err != nil {
					recordErr("command %v: %v", args, err)
				}
				delete(pending, expIdx)
				matchedLive[cand.ID] = true
				report.Matched++
				if w.Focused {
					focusIDs = append(focusIDs, cand.ID)
				}
				logf("matched window %d (%s %q) to saved %q (%s) launch=%d",
					cand.ID, cand.AppID, cand.Title, w.Title, w.Workspace, w.LaunchID)
			}
		}
		if len(pending) == 0 {
			break
		}
		if !deps.Now().Before(deadline) {
			break
		}
		deps.Sleep(restorePollInterval)
	}

	for i, w := range plan.Expectations {
		if pending[i] {
			report.Unmatched = append(report.Unmatched, w)
			logf("unmatched saved window app_id=%q title=%q workspace=%q launch=%d",
				w.AppID, w.Title, w.Workspace, w.LaunchID)
		}
	}

	// Phase 3: focus at the end only, avoiding focus flicker during restore.
	for _, id := range focusIDs {
		args := []string{"restore-window", strconv.FormatUint(id, 10), "focus"}
		if err := deps.Command(args...); err != nil {
			recordErr("command %v: %v", args, err)
		}
	}
	return report
}

func dropExpectations(expects []int, pending map[int]bool, exp []SessionWindow, report *RestoreReport) {
	for _, idx := range expects {
		if pending[idx] {
			delete(pending, idx)
			report.Unmatched = append(report.Unmatched, exp[idx])
		}
	}
}

// pickExpectation chooses the best pending expectation for a candidate
// window. It returns the expectation index and true when matched.
func pickExpectation(cand Window, pending map[int]bool, exp []SessionWindow,
	runtimes []*launchRuntime, proc ProcReader, pollIndex int) (int, bool) {
	// 1. Processes related to a spawned launch PID.
	var related []*launchRuntime
	for _, rt := range runtimes {
		if !rt.active || rt.pid <= 0 || cand.PID <= 0 {
			continue
		}
		if cand.PID == rt.pid || ProcessDescends(proc, cand.PID, rt.pid, 4) {
			related = append(related, rt)
		}
	}
	if len(related) > 0 {
		bestIdx := -1
		bestRank := 99
		for idx := range exp {
			if !pending[idx] {
				continue
			}
			var rt *launchRuntime
			for _, r := range related {
				if exp[idx].LaunchID == r.launch.Launch.ID {
					rt = r
					break
				}
			}
			if rt == nil {
				continue
			}
			rank := pidMatchRank(exp[idx], cand)
			if rank < bestRank || (rank == bestRank && bestIdx >= 0 && idx < bestIdx) {
				bestRank = rank
				bestIdx = idx
			}
		}
		if bestIdx >= 0 {
			return bestIdx, true
		}
	}

	// 2. Identity/title matching and 3. app_id FIFO fallback, only for
	// launches whose PID is unavailable and only on the first poll after
	// the launch, so unrelated user windows are not adopted.
	bestIdx := -1
	bestRank := 99
	for idx := range exp {
		if !pending[idx] {
			continue
		}
		e := exp[idx]
		if e.AppID == "" || e.AppID != cand.AppID {
			continue
		}
		var rt *launchRuntime
		for _, r := range runtimes {
			if r.launch.Launch.ID == e.LaunchID {
				rt = r
				break
			}
		}
		if rt == nil || !rt.active || rt.pid > 0 {
			continue
		}
		if pollIndex-rt.spawnPoll > 1 {
			continue
		}
		rank := 3
		if e.Title != "" && cand.Title == e.Title {
			rank = 0
		} else if e.Title != "" && titlePrefixMatch(e.Title, cand.Title) {
			rank = 1
		}
		if rank < bestRank || (rank == bestRank && (bestIdx < 0 || idx < bestIdx)) {
			bestRank = rank
			bestIdx = idx
		}
	}
	if bestIdx >= 0 {
		return bestIdx, true
	}
	return 0, false
}

func pidMatchRank(e SessionWindow, cand Window) int {
	if e.Title != "" && cand.Title == e.Title {
		return 0
	}
	if MatchWindow(e, cand) {
		return 1
	}
	return 2
}
