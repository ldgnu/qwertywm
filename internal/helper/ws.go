package helper

import (
	"errors"
	"strconv"
)

// ErrUsage marks invalid workspace numbers or arguments. Callers map it to
// exit code 2 in the CLI and success=false in i3-ipc.
var ErrUsage = errors.New("usage")

// WSBackend abstracts the qwertywm queries and commands used by workspace
// routing so the same logic runs in the daemon (cached state + commands)
// and in the CLI (direct IPC).
type WSBackend interface {
	Outputs() ([]Output, error)
	Run(args ...string) error
}

// WSSend moves the focused window to workspace n.
func WSSend(b WSBackend, n int) error {
	return b.Run("send", strconv.Itoa(n))
}

// WSMove sends the focused window to workspace n and then shows it.
func WSMove(b WSBackend, n int) error {
	if err := b.Run("send", strconv.Itoa(n)); err != nil {
		return err
	}
	return WSView(b, n, nil)
}

// WSCycle switches to the next/previous workspace within the focused
// output's range.
func WSCycle(b WSBackend, direction string, outs []Output) error {
	if direction != "next" && direction != "prev" {
		return ErrUsage
	}
	if outs == nil {
		var err error
		outs, err = b.Outputs()
		if err != nil {
			return err
		}
	}
	primary, secondary := PickOutputs(outs)
	if len(outs) == 0 || primary == "" {
		return ErrUsage
	}
	fname := FocusedName(outs)
	entry := -1
	for i := range outs {
		if outs[i].Name == fname {
			entry = i
			break
		}
	}
	if entry < 0 {
		entry = 0
		fname = outs[0].Name
	}
	lo, hi := RangeFor(fname, primary, secondary)
	cur, err := strconv.Atoi(outs[entry].Workspace)
	if err != nil || cur < lo || cur > hi {
		cur = lo
	}
	var next int
	if direction == "next" {
		if cur >= hi {
			next = lo
		} else {
			next = cur + 1
		}
	} else {
		if cur <= lo {
			next = hi
		} else {
			next = cur - 1
		}
	}
	return WSView(b, next, nil)
}

func containsOutputName(outs []Output, name string) bool {
	for _, o := range outs {
		if o.Name == name {
			return true
		}
	}
	return false
}

// detachWS tries to move workspace n off any output other than target by
// showing a free workspace from that output's range. initialOuts, when
// non-nil, is the freshly fetched output list for the first attempt so the
// common path avoids a redundant IPC query.
func detachWS(b WSBackend, n int, target string, maxAttempts int, initialOuts []Output) (bool, error) {
	ns := strconv.Itoa(n)
	var outs []Output
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt == 0 && initialOuts != nil {
			outs = initialOuts
		} else {
			var err error
			outs, err = b.Outputs()
			if err != nil {
				return false, nil
			}
		}
		primary, secondary := PickOutputs(outs)
		other := -1
		for i := range outs {
			if outs[i].Name == target {
				continue
			}
			if outs[i].Workspace == ns {
				other = i
				break
			}
		}
		if other < 0 {
			return true, nil
		}
		lo, hi := RangeFor(outs[other].Name, primary, secondary)
		used := make(map[string]bool, len(outs))
		for _, o := range outs {
			used[o.Workspace] = true
		}
		replacement := 0
		for cand := lo; cand <= hi; cand++ {
			if cand == n {
				continue
			}
			if !used[strconv.Itoa(cand)] {
				replacement = cand
				break
			}
		}
		if replacement == 0 {
			return false, nil
		}
		_ = b.Run("focus-output", outs[other].Name)
		if err := b.Run("view", strconv.Itoa(replacement)); err != nil {
			return false, err
		}
	}
	return false, nil
}

// WSView shows workspace n on the output chosen by the monitor distribution
// convention, detaching it from any wrong output first and verifying the
// final placement like the Python helper.
func WSView(b WSBackend, n int, outs []Output) error {
	if outs == nil {
		var err error
		outs, err = b.Outputs()
		if err != nil {
			return err
		}
	}
	primary, secondary := PickOutputs(outs)
	var target string
	if n <= 10 {
		target = primary
	} else {
		target = secondary
	}
	if target == "" {
		return ErrUsage
	}
	if !containsOutputName(outs, target) {
		target = primary
	}
	if target == "" {
		return ErrUsage
	}
	if _, err := detachWS(b, n, target, 4, outs); err != nil {
		return err
	}
	_ = b.Run("focus-output", target)
	if err := b.Run("view", strconv.Itoa(n)); err != nil {
		return err
	}

	cur, err := b.Outputs()
	ok := false
	if err == nil {
		ns := strconv.Itoa(n)
		shows := false
		for _, o := range cur {
			if o.Name == target && o.Workspace == ns {
				shows = true
				break
			}
		}
		ok = shows && FocusedName(cur) == target
	}
	if !ok {
		if _, err := detachWS(b, n, target, 4, cur); err != nil {
			return err
		}
		_ = b.Run("focus-output", target)
		if err := b.Run("view", strconv.Itoa(n)); err != nil {
			return err
		}
	}
	return nil
}
