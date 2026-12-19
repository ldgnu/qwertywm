package helper

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeClock struct {
	t      time.Time
	sleeps []time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
}
func (c *fakeClock) Now() time.Time { return c.t }
func (c *fakeClock) Sleep(d time.Duration) {
	c.sleeps = append(c.sleeps, d)
	c.t = c.t.Add(d)
}

type fakeRestoreExec struct {
	clock    *fakeClock
	commands [][]string
	spawns   [][]string
	cwds     []string
	stateFn  func() (State, error)
	spawnFn  func(argv []string, cwd string) (int, error)
	cmdFn    func(args []string) error
	logs     []string
}

func (f *fakeRestoreExec) deps(plan Plan) RestoreDeps {
	return RestoreDeps{
		Spawn: func(argv []string, cwd string) (int, error) {
			f.spawns = append(f.spawns, append([]string(nil), argv...))
			f.cwds = append(f.cwds, cwd)
			if f.spawnFn != nil {
				return f.spawnFn(argv, cwd)
			}
			return 100, nil
		},
		State: f.stateFn,
		Command: func(args ...string) error {
			f.commands = append(f.commands, append([]string(nil), args...))
			if f.cmdFn != nil {
				return f.cmdFn(args)
			}
			return nil
		},
		Proc:    newFakeProc(),
		Now:     f.clock.Now,
		Sleep:   f.clock.Sleep,
		Log:     func(s string) { f.logs = append(f.logs, s) },
		Timeout: 300 * time.Millisecond,
		Initial: State{},
	}
}

func cmdStrings(cmds [][]string) []string {
	out := make([]string, len(cmds))
	for i, c := range cmds {
		out[i] = strings.Join(c, " ")
	}
	return out
}

func hasCmdPrefix(cmds []string, prefix string) bool {
	for _, c := range cmds {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func TestExecuteWorkspaceExistingSpawnMatchAndFocus(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		WorkspaceCmds: [][]string{{"restore-workspace", "HDMI-A-1", "2", "fibonacci"}},
		ExistingCmds:  [][]string{{"restore-window", "10", "workspace", "2", "tiled"}},
		ExistingFocus: []uint64{10},
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"kitty"}, Cwd: "/home/u", AppID: "kitty"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{
			Order: 0, AppID: "kitty", Title: "term", Workspace: "2",
			Floating: true, Rect: &Rect{X: 10, Y: 20, W: 300, H: 200},
			LaunchID: 0,
		}},
	}
	fe := &fakeRestoreExec{clock: clock}
	initial := State{Windows: []Window{{ID: 10, AppID: "zen", Workspace: "2"}}}
	polls := 0
	fe.stateFn = func() (State, error) {
		polls++
		if polls == 1 {
			// Initial window plus unrelated new window.
			return State{Windows: []Window{
				{ID: 10, AppID: "zen", Workspace: "2"},
				{ID: 11, AppID: "other", Title: "x"},
			}}, nil
		}
		return State{Windows: []Window{
			{ID: 10, AppID: "zen", Workspace: "2"},
			{ID: 12, AppID: "kitty", Title: "term", Workspace: "2", PID: 100},
		}}, nil
	}
	deps := fe.deps(plan)
	deps.Initial = initial
	report := Execute(plan, deps)
	cmds := cmdStrings(fe.commands)
	if !hasCmdPrefix(cmds, "restore-workspace HDMI-A-1 2 fibonacci") {
		t.Errorf("workspace cmd missing: %v", cmds)
	}
	if !hasCmdPrefix(cmds, "restore-window 10 workspace 2 tiled") {
		t.Errorf("existing cmd missing: %v", cmds)
	}
	if len(fe.spawns) != 1 || strings.Join(fe.spawns[0], " ") != "kitty" || fe.cwds[0] != "/home/u" {
		t.Errorf("spawns = %v cwds=%v", fe.spawns, fe.cwds)
	}
	wantMatch := "restore-window 12 workspace 2 floating 10 20 300 200"
	if !hasCmdPrefix(cmds, wantMatch) {
		t.Errorf("new window restore cmd missing %q: %v", wantMatch, cmds)
	}
	// Focus commands are last, after the window placement commands.
	if len(cmds) < 2 || cmds[len(cmds)-1] != "restore-window 10 focus" {
		t.Errorf("focus not applied last: %v", cmds)
	}
	// Window 11 (unrelated, not matching app_id/title) was ignored.
	if report.Matched != 1 || report.Existing != 1 || len(report.Unmatched) != 0 {
		t.Errorf("report = %+v", report)
	}
	if len(report.Errors) != 0 {
		t.Errorf("errors = %v", report.Errors)
	}
	// Only two polls needed; should not wait for the whole timeout.
	if len(clock.sleeps) != 1 {
		t.Errorf("sleeps = %v, want one 100ms poll interval", clock.sleeps)
	}
}

func TestExecuteMatchesByDescendantPID(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"wrapper"}, AppID: "app"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "child-app", Title: "win", Workspace: "2", LaunchID: 0}},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 200, nil }
	proc := newFakeProc()
	proc.set(201, fakeProcEntry{argv: []string{"child-app"}, cwd: "/", exe: "/usr/bin/child-app", start: 1, ppid: 200})
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{{ID: 20, AppID: "child-app", Title: "win", Workspace: "2", PID: 201}}}, nil
	}
	deps := fe.deps(plan)
	deps.Proc = proc
	report := Execute(plan, deps)
	if report.Matched != 1 {
		t.Fatalf("report = %+v; logs=%v", report, fe.logs)
	}
	if !hasCmdPrefix(cmdStrings(fe.commands), "restore-window 20 workspace 2 tiled") {
		t.Errorf("commands = %v", cmdStrings(fe.commands))
	}
}

func TestExecuteFallbackIdentityTitleAndFIFOWhenNoPID(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"},
			Expects: []int{0, 1, 2},
		}},
		Expectations: []SessionWindow{
			{Order: 0, AppID: "kitty", Title: "first", Workspace: "1", LaunchID: 0},
			{Order: 1, AppID: "kitty", Title: "second", Workspace: "2", LaunchID: 0},
			{Order: 2, AppID: "kitty", Title: "", Workspace: "3", LaunchID: 0},
		},
	}
	fe := &fakeRestoreExec{clock: clock}
	// PID unavailable -> identity/FIFO fallback on the first poll.
	fe.spawnFn = func([]string, string) (int, error) { return 0, nil }
	// Candidate 31 matches title "second"; candidate 30 matches first by FIFO;
	// candidate 32 matches the empty-title saved entry.
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{
			{ID: 32, AppID: "kitty", Title: "whatever"},
			{ID: 31, AppID: "kitty", Title: "second — kitty"},
			{ID: 30, AppID: "kitty", Title: "unrelated title"},
		}}, nil
	}
	report := Execute(plan, fe.deps(plan))
	if report.Matched != 3 {
		t.Fatalf("matched = %d, want 3; logs=%v cmds=%v", report.Matched, fe.logs, cmdStrings(fe.commands))
	}
	cmds := cmdStrings(fe.commands)
	// "second" candidate (31) should be matched to workspace 2 via title.
	if !hasCmdPrefix(cmds, "restore-window 31 workspace 2 tiled") {
		t.Errorf("title match wrong: %v", cmds)
	}
	// Remaining FIFO: saved "first" (ws1) goes to candidate 30, ws3 to 32.
	if !hasCmdPrefix(cmds, "restore-window 30 workspace 1 tiled") {
		t.Errorf("FIFO match wrong: %v", cmds)
	}
	if !hasCmdPrefix(cmds, "restore-window 32 workspace 3 tiled") {
		t.Errorf("empty-title match wrong: %v", cmds)
	}
}

func TestExecuteFallbackRestrictedAfterFirstPollWithNoPID(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "kitty", Title: "saved", Workspace: "1", LaunchID: 0}},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 0, nil }
	polls := 0
	fe.stateFn = func() (State, error) {
		polls++
		if polls == 1 {
			return State{}, nil // window appears only on the second poll
		}
		return State{Windows: []Window{{ID: 5, AppID: "kitty", Title: "saved"}}}, nil
	}
	deps := fe.deps(plan)
	deps.Timeout = 250 * time.Millisecond
	report := Execute(plan, deps)
	if report.Matched != 0 || len(report.Unmatched) != 1 {
		t.Errorf("fallback matched after first poll: %+v", report)
	}
}

func TestExecuteTimeoutNoRetryNoKill(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"missing-app"}, AppID: "missing"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "missing", Title: "never", Workspace: "1", LaunchID: 0}},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 777, nil }
	fe.stateFn = func() (State, error) { return State{}, nil }
	deps := fe.deps(plan)
	deps.Timeout = 300 * time.Millisecond
	report := Execute(plan, deps)
	if len(fe.spawns) != 1 {
		t.Errorf("spawn called %d times, want once (no retries)", len(fe.spawns))
	}
	if len(report.Unmatched) != 1 || report.Unmatched[0].AppID != "missing" {
		t.Errorf("unmatched = %+v", report.Unmatched)
	}
	if len(clock.sleeps) == 0 {
		t.Fatal("executor did not sleep/poll")
	}
	total := time.Duration(0)
	for _, s := range clock.sleeps {
		total += s
	}
	if total > 400*time.Millisecond {
		t.Errorf("total sleep %v exceeds timeout 300ms by too much", total)
	}
	// Only spawn happened; no commands to kill or retry.
	if len(fe.commands) != 0 {
		t.Errorf("unexpected commands on timeout: %v", cmdStrings(fe.commands))
	}
}

func TestExecuteSpawnErrorContinues(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{
			{Launch: Launch{ID: 0, Argv: []string{"/nonexistent"}, AppID: "bad"}, Expects: []int{0}},
			{Launch: Launch{ID: 1, Argv: []string{"kitty"}, AppID: "kitty"}, Expects: []int{1}},
		},
		Expectations: []SessionWindow{
			{Order: 0, AppID: "bad", Workspace: "1", LaunchID: 0},
			{Order: 1, AppID: "kitty", Title: "ok", Workspace: "2", LaunchID: 1},
		},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func(argv []string, _ string) (int, error) {
		if argv[0] == "/nonexistent" {
			return 0, errors.New("exec: not found")
		}
		return 300, nil
	}
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{{ID: 40, AppID: "kitty", Title: "ok", Workspace: "2", PID: 300}}}, nil
	}
	report := Execute(plan, fe.deps(plan))
	if len(report.Errors) != 1 || !strings.Contains(report.Errors[0], "not found") {
		t.Errorf("errors = %v", report.Errors)
	}
	if len(fe.spawns) != 2 {
		t.Errorf("spawns = %v, want both attempted once", fe.spawns)
	}
	if report.Matched != 1 {
		t.Errorf("report = %+v", report)
	}
	if !hasCmdPrefix(cmdStrings(fe.commands), "restore-window 40 workspace 2 tiled") {
		t.Errorf("commands = %v", cmdStrings(fe.commands))
	}
}

func TestExecuteMultipleZenWindowsOneLaunchAndNoRematch(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"zen"}, AppID: "zen"},
			Expects: []int{0, 1},
		}},
		Expectations: []SessionWindow{
			{Order: 0, AppID: "zen", Title: "Inbox", Workspace: "2", Focused: true, LaunchID: 0},
			{Order: 1, AppID: "zen", Title: "Docs", Workspace: "2", LaunchID: 0},
		},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 900, nil }
	initialWindow := Window{ID: 1, AppID: "zen", Title: "Inbox", Workspace: "2", PID: 900}
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{
			initialWindow,
			{ID: 2, AppID: "zen", Title: "Inbox", Workspace: "2", PID: 900},
			{ID: 3, AppID: "zen", Title: "Docs", Workspace: "2", PID: 900},
			{ID: 4, AppID: "zen", Title: "Extra", Workspace: "2", PID: 900},
		}}, nil
	}
	deps := fe.deps(plan)
	// Window 1 was present at restore start and must never be matched as new.
	deps.Initial = State{Windows: []Window{initialWindow}}
	report := Execute(plan, deps)
	if len(fe.spawns) != 1 {
		t.Errorf("spawns = %d, want 1", len(fe.spawns))
	}
	if report.Matched != 2 {
		t.Fatalf("matched = %d, want 2; cmds=%v", report.Matched, cmdStrings(fe.commands))
	}
	cmds := cmdStrings(fe.commands)
	// Windows 2 and 3 match the two saved Zen expectations; window 4 (an
	// extra window from the same launch) and initial window 1 are not matched.
	if !hasCmdPrefix(cmds, "restore-window 2 workspace 2 tiled") ||
		!hasCmdPrefix(cmds, "restore-window 3 workspace 2 tiled") {
		t.Errorf("windows 2/3 not both matched: %v", cmds)
	}
	if hasCmdPrefix(cmds, "restore-window 4 ") || hasCmdPrefix(cmds, "restore-window 1 ") {
		t.Errorf("unexpected match on window 1/4: %v", cmds)
	}
	// Focus applies to the matched window for the focused expectation (ID 2)
	// and happens last.
	if cmds[len(cmds)-1] != "restore-window 2 focus" {
		t.Errorf("focus command = %q, want restore-window 2 focus", cmds[len(cmds)-1])
	}
}

func TestExecuteDeniedCandidateIgnored(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "kitty", Title: "t", Workspace: "1", LaunchID: 0}},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 0, nil }
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{
			{ID: 1, AppID: "swaylock", Title: "t"},
			{ID: 2, AppID: "kitty", Title: "t"},
		}}, nil
	}
	deps := fe.deps(plan)
	deps.Deny = DefaultDeny
	report := Execute(plan, deps)
	if report.Matched != 1 {
		t.Fatalf("matched = %d", report.Matched)
	}
	if !hasCmdPrefix(cmdStrings(fe.commands), "restore-window 2 workspace 1 tiled") {
		t.Errorf("commands = %v", cmdStrings(fe.commands))
	}
}

func TestExecuteDryRunDoesNothing(t *testing.T) {
	fe := &fakeRestoreExec{clock: newFakeClock()}
	plan := Plan{
		WorkspaceCmds: [][]string{{"restore-workspace", "HDMI-A-1", "2", "splith"}},
		Launches:      []PlanLaunch{{Launch: Launch{ID: 0, Argv: []string{"kitty"}}}},
	}
	deps := fe.deps(plan)
	deps.DryRun = true
	report := Execute(plan, deps)
	if len(fe.commands) != 0 || len(fe.spawns) != 0 || report.Matched != 0 {
		t.Errorf("dry-run had effects: cmds=%v spawns=%v report=%+v", fe.commands, fe.spawns, report)
	}
}

func TestPIDMatchPrefersExactTitleWithinLaunch(t *testing.T) {
	proc := newFakeProc()
	proc.set(500, fakeProcEntry{argv: []string{"zen"}, cwd: "/", exe: "/usr/bin/zen", start: 1, ppid: 1})
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"zen"}, AppID: "zen"},
			Expects: []int{0, 1},
		}},
		Expectations: []SessionWindow{
			{Order: 0, AppID: "zen", Title: "Inbox", Workspace: "1", LaunchID: 0},
			{Order: 1, AppID: "zen", Title: "Docs", Workspace: "2", LaunchID: 0},
		},
	}
	rt := &launchRuntime{launch: plan.Launches[0], pid: 500, active: true}
	pending := map[int]bool{0: true, 1: true}
	idx, ok := pickExpectation(Window{ID: 9, AppID: "zen", Title: "Docs", PID: 500}, pending, plan.Expectations,
		[]*launchRuntime{rt}, proc, 1)
	if !ok || idx != 1 {
		t.Errorf("pickExpectation = %d,%v, want 1,true", idx, ok)
	}
	// A descendant PID also maps to the launch.
	proc.set(501, fakeProcEntry{argv: []string{"zen"}, cwd: "/", exe: "/usr/bin/zen", start: 2, ppid: 500})
	idx, ok = pickExpectation(Window{ID: 10, AppID: "zen", Title: "New", PID: 501}, pending, plan.Expectations,
		[]*launchRuntime{rt}, proc, 1)
	if !ok || idx != 0 {
		t.Errorf("descendant pickExpectation = %d,%v, want 0,true", idx, ok)
	}
}

func TestCmdStringsHelperSanity(t *testing.T) {
	cmds := cmdStrings([][]string{{"restore-window", strconv.Itoa(1), "focus"}})
	if !hasCmdPrefix(cmds, "restore-window 1 focus") {
		t.Errorf("helper failed: %v", cmds)
	}
}

func TestExecuteFallbackReachableWithRealSpawnPID(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"wrapper"}, AppID: "kitty"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "kitty", Title: "term", Workspace: "2", LaunchID: 0}},
	}
	fe := &fakeRestoreExec{clock: clock}
	// Real spawn PID, but river reports PID 0 for the window (or a wrapper
	// PID unrelated to the spawned process). Identity fallback must match.
	fe.spawnFn = func([]string, string) (int, error) { return 4242, nil }
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{{ID: 30, AppID: "kitty", Title: "term — kitty", Workspace: "2", PID: 0}}}, nil
	}
	report := Execute(plan, fe.deps(plan))
	if report.Matched != 1 {
		t.Fatalf("matched = %d, want 1 (real PID fallback); logs=%v", report.Matched, fe.logs)
	}
	if !hasCmdPrefix(cmdStrings(fe.commands), "restore-window 30 workspace 2 tiled fullscreen off") {
		t.Errorf("commands = %v", cmdStrings(fe.commands))
	}
	if len(clock.sleeps) != 0 {
		t.Errorf("expected immediate fallback when no PID window exists, sleeps=%v", clock.sleeps)
	}
}

func TestExecuteFallbackRealPIDDifferentProcessAppIDFIFO(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"flatpak-run"}, AppID: "kitty"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "kitty", Title: "saved", Workspace: "3", LaunchID: 0}},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 4242, nil }
	// Window has a different (wrapper/sandbox) PID and a changed title;
	// app_id FIFO fallback must still match.
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{{ID: 31, AppID: "kitty", Title: "renamed", Workspace: "1", PID: 9999}}}, nil
	}
	report := Execute(plan, fe.deps(plan))
	if report.Matched != 1 {
		t.Fatalf("matched = %d, want 1; logs=%v", report.Matched, fe.logs)
	}
	if !hasCmdPrefix(cmdStrings(fe.commands), "restore-window 31 workspace 3 tiled fullscreen off") {
		t.Errorf("commands = %v", cmdStrings(fe.commands))
	}
}

func TestExecutePIDWindowWinsAndSecondWindowFallsBack(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"zen"}, AppID: "zen"},
			Expects: []int{0, 1},
		}},
		Expectations: []SessionWindow{
			{Order: 0, AppID: "zen", Title: "Inbox", Workspace: "1", LaunchID: 0},
			{Order: 1, AppID: "zen", Title: "Docs", Workspace: "2", LaunchID: 0},
		},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 4242, nil }
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{
			// Lower ID with PID 0 and title matching "Docs" comes first;
			// PID match for "Inbox" must still win over identity order.
			{ID: 40, AppID: "zen", Title: "Docs", Workspace: "2", PID: 0},
			{ID: 41, AppID: "zen", Title: "Inbox", Workspace: "1", PID: 4242},
		}}, nil
	}
	report := Execute(plan, fe.deps(plan))
	if report.Matched != 2 {
		t.Fatalf("matched = %d, want 2; cmds=%v logs=%v", report.Matched, cmdStrings(fe.commands), fe.logs)
	}
	cmds := cmdStrings(fe.commands)
	if !hasCmdPrefix(cmds, "restore-window 41 workspace 1 tiled fullscreen off") {
		t.Errorf("PID window 41 not matched to Inbox: %v", cmds)
	}
	if !hasCmdPrefix(cmds, "restore-window 40 workspace 2 tiled fullscreen off") {
		t.Errorf("fallback window 40 not matched to Docs: %v", cmds)
	}
}

func TestExecuteOneWindowCannotSatisfyTwoExpectations(t *testing.T) {
	clock := newFakeClock()
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"},
			Expects: []int{0, 1},
		}},
		Expectations: []SessionWindow{
			{Order: 0, AppID: "kitty", Workspace: "1", LaunchID: 0},
			{Order: 1, AppID: "kitty", Workspace: "2", LaunchID: 0},
		},
	}
	fe := &fakeRestoreExec{clock: clock}
	fe.spawnFn = func([]string, string) (int, error) { return 4242, nil }
	fe.stateFn = func() (State, error) {
		return State{Windows: []Window{{ID: 50, AppID: "kitty", PID: 0}}}, nil
	}
	deps := fe.deps(plan)
	deps.Timeout = 250 * time.Millisecond
	report := Execute(plan, deps)
	if report.Matched != 1 || len(report.Unmatched) != 1 {
		t.Errorf("report = %+v, want 1 match and 1 unmatched", report)
	}
	cmds := cmdStrings(fe.commands)
	count := 0
	for _, c := range cmds {
		if strings.HasPrefix(c, "restore-window 50 ") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("window 50 matched %d times: %v", count, cmds)
	}
}

func TestExecuteUsesDeadlineAwareStateTimeout(t *testing.T) {
	plan := Plan{
		Launches: []PlanLaunch{{
			Launch:  Launch{ID: 0, Argv: []string{"kitty"}, AppID: "kitty"},
			Expects: []int{0},
		}},
		Expectations: []SessionWindow{{Order: 0, AppID: "kitty", Workspace: "1", LaunchID: 0}},
	}
	stateCalls := 0
	var observed time.Duration
	deps := RestoreDeps{
		Spawn:   func([]string, string) (int, error) { return 4242, nil },
		Timeout: 120 * time.Millisecond,
		StateTimeout: func(timeout time.Duration) (State, error) {
			stateCalls++
			observed = timeout
			time.Sleep(timeout)
			return State{}, errors.New("ipc deadline")
		},
		CommandTimeout: func(time.Duration, ...string) error { return nil },
		Log:            func(string) {},
	}
	start := time.Now()
	report := Execute(plan, deps)
	elapsed := time.Since(start)
	if elapsed > 600*time.Millisecond {
		t.Errorf("Execute with blocked IPC took %v, want bounded near timeout", elapsed)
	}
	if stateCalls == 0 || observed <= 0 {
		t.Errorf("StateTimeout not used: calls=%d observed=%v", stateCalls, observed)
	}
	if len(report.Unmatched) != 1 || len(report.Errors) == 0 {
		t.Errorf("report = %+v", report)
	}
}
