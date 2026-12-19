package helper

import (
	"errors"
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
	// Optional deadline-aware variants. When set, Execute derives the
	// remaining time from its global deadline and passes it so a wedged IPC
	// cannot block past the timeout budget.
	StateTimeout   func(timeout time.Duration) (State, error)
	CommandTimeout func(timeout time.Duration, args ...string) error
	Proc           ProcReader
	Now            func() time.Time
	Sleep          func(time.Duration)
	Log            func(string)
	Timeout        time.Duration
	DryRun         bool
	Initial        State
	Deny           []string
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
	// pidSeen is true once a window process matching the spawned PID (or a
	// descendant) has been observed, or a PID match has been made.
	pidSeen bool
	// pidWindowPresent is computed per poll: the snapshot contains at least
	// one window whose process matches this launch's spawned PID.
	pidWindowPresent bool
}

const restorePollInterval = 100 * time.Millisecond

var errRestoreDeadline = errors.New("restore deadline exceeded")

// Execute runs a restore plan with bounded polling and a global deadline. It
// applies workspace and existing-window commands, launches each needed app
// once (no shell, no Wait), correlates newly appearing windows to
// expectations by PID/descendant first and then identity/title/app_id FIFO,
// applies restore-window, and finally applies focus.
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
	deadline := deps.Now().Add(deps.Timeout)
	remaining := func() (time.Duration, bool) {
		rem := deadline.Sub(deps.Now())
		if rem <= 0 {
			return 0, false
		}
		return rem, true
	}
	callCommand := func(args ...string) error {
		rem, ok := remaining()
		if !ok {
			return errRestoreDeadline
		}
		if deps.CommandTimeout != nil {
			return deps.CommandTimeout(rem, args...)
		}
		return deps.Command(args...)
	}
	callState := func() (State, error) {
		rem, ok := remaining()
		if !ok {
			return State{}, errRestoreDeadline
		}
		if deps.StateTimeout != nil {
			return deps.StateTimeout(rem)
		}
		return deps.State()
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
		if err := callCommand(c...); err != nil {
			recordErr("command %v: %v", c, err)
		}
	}
	for _, c := range plan.ExistingCmds {
		if err := callCommand(c...); err != nil {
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
	for i, pl := range plan.Launches {
		rt := &launchRuntime{launch: pl, spawnPoll: 0}
		runtimes[i] = rt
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
	pollIndex := 0
	stateErrLogged := false

	for {
		if len(pending) == 0 {
			break
		}
		if pollIndex > 0 {
			if _, ok := remaining(); !ok {
				break
			}
		}
		st, err := callState()
		pollIndex++
		if err != nil {
			if !stateErrLogged {
				recordErr("get state: %v", err)
				stateErrLogged = true
			}
		} else {
			cands := append([]Window(nil), st.Windows...)
			sort.SliceStable(cands, func(i, j int) bool { return cands[i].ID < cands[j].ID })

			// Determine which launches already have a PID-matching window in
			// this snapshot. This drives how quickly identity fallback is
			// allowed when the real spawn PID is known.
			for _, rt := range runtimes {
				rt.pidWindowPresent = false
				if !rt.active || rt.pid <= 0 {
					continue
				}
				for _, w := range st.Windows {
					if w.PID > 0 && (w.PID == rt.pid || ProcessDescends(deps.Proc, w.PID, rt.pid, 4)) {
						rt.pidWindowPresent = true
						break
					}
				}
			}

			// Two passes per poll: PID/descendant matches always win over
			// identity/FIFO fallback regardless of window ID order.
			for pass := 0; pass < 2; pass++ {
				for _, cand := range cands {
					if initialIDs[cand.ID] || matchedLive[cand.ID] {
						continue
					}
					if isDenied("", cand.AppID, deny) {
						continue
					}
					var (
						expIdx int
						ok     bool
					)
					if pass == 0 {
						expIdx, ok = pickExpectationPID(cand, pending, plan.Expectations, runtimes, deps.Proc)
					} else {
						expIdx, ok = pickExpectationFallback(cand, pending, plan.Expectations, runtimes, deps.Proc, pollIndex)
					}
					if !ok {
						continue
					}
					w := plan.Expectations[expIdx]
					args := restoreWindowArgs(cand.ID, w)
					if err := callCommand(args...); err != nil {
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
		}
		if len(pending) == 0 {
			break
		}
		if _, ok := remaining(); !ok {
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
		if err := callCommand(args...); err != nil {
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

func relatedRuntimes(cand Window, runtimes []*launchRuntime, proc ProcReader) []*launchRuntime {
	if cand.PID <= 0 {
		return nil
	}
	var related []*launchRuntime
	for _, rt := range runtimes {
		if !rt.active || rt.pid <= 0 {
			continue
		}
		if cand.PID == rt.pid || ProcessDescends(proc, cand.PID, rt.pid, 4) {
			related = append(related, rt)
		}
	}
	return related
}

// pickExpectationPID matches a candidate whose process belongs to a spawned
// launch (direct PID or descendant) against that launch's pending
// expectations, preferring exact/prefix title.
func pickExpectationPID(cand Window, pending map[int]bool, exp []SessionWindow,
	runtimes []*launchRuntime, proc ProcReader) (int, bool) {
	related := relatedRuntimes(cand, runtimes, proc)
	if len(related) == 0 {
		return 0, false
	}
	for _, rt := range related {
		rt.pidSeen = true
	}
	bestIdx := -1
	bestRank := 99
	for idx := range exp {
		if !pending[idx] {
			continue
		}
		matchedRelated := false
		for _, r := range related {
			if exp[idx].LaunchID == r.launch.Launch.ID {
				matchedRelated = true
				break
			}
		}
		if !matchedRelated {
			continue
		}
		rank := pidMatchRank(exp[idx], cand)
		if rank < bestRank || (rank == bestRank && (bestIdx < 0 || idx < bestIdx)) {
			bestRank = rank
			bestIdx = idx
		}
	}
	return bestIdx, bestIdx >= 0
}

// pickExpectationFallback matches by identity (app_id + equal/prefix title)
// and then app_id FIFO when the process correlation does not apply (river did
// not report a PID, the PID belongs to a wrapper/daemon, or the spawn PID
// never shows up as a window process). It never considers a candidate whose
// process belongs to another spawned launch, and never reuses matched windows
// because pending/live tracking lives in Execute.
func pickExpectationFallback(cand Window, pending map[int]bool, exp []SessionWindow,
	runtimes []*launchRuntime, proc ProcReader, pollIndex int) (int, bool) {
	if len(relatedRuntimes(cand, runtimes, proc)) > 0 {
		// The candidate belongs to a spawned process; only PID matching may
		// consume it.
		return 0, false
	}
	if cand.AppID == "" {
		return 0, false
	}
	bestIdx := -1
	bestRank := 99
	for idx := range exp {
		if !pending[idx] {
			continue
		}
		e := exp[idx]
		if e.AppID != cand.AppID {
			continue
		}
		var rt *launchRuntime
		for _, r := range runtimes {
			if r.launch.Launch.ID == e.LaunchID {
				rt = r
				break
			}
		}
		if rt == nil || !rt.active {
			continue
		}
		if rt.pid <= 0 {
			// No PID available from spawn: identity/FIFO fallback only on
			// the first poll after the launch.
			if pollIndex-rt.spawnPoll > 1 {
				continue
			}
		} else if !rt.pidSeen && rt.pidWindowPresent && pollIndex-rt.spawnPoll <= 1 {
			// A PID-matching window is present in the snapshot but has not
			// been matched yet; give PID correlation priority for one poll
			// before allowing identity fallback for other windows.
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
	return bestIdx, bestIdx >= 0
}

// pickExpectation is the combined matcher used by tests: PID/descendant
// first, then identity/FIFO fallback.
func pickExpectation(cand Window, pending map[int]bool, exp []SessionWindow,
	runtimes []*launchRuntime, proc ProcReader, pollIndex int) (int, bool) {
	if idx, ok := pickExpectationPID(cand, pending, exp, runtimes, proc); ok {
		return idx, true
	}
	return pickExpectationFallback(cand, pending, exp, runtimes, proc, pollIndex)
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
