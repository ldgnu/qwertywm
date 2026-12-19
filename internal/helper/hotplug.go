package helper

import (
	"regexp"
	"sort"
	"strings"
)

var syntheticOutputRe = regexp.MustCompile(`^output-[0-9]+$`)

// IsSyntheticOutput reports whether name looks like a river synthetic output.
func IsSyntheticOutput(name string) bool {
	return syntheticOutputRe.MatchString(name)
}

// HotplugView describes showing a workspace on an output after hotplug.
type HotplugView struct {
	Output string
	WS     string
}

// HotplugResult is the pure state transition/decision for one state event.
type HotplugResult struct {
	Known       map[string]bool
	PrevFocused string
	Trigger     bool
	Added       []string
	Removed     []string
	Views       []HotplugView
	Restore     string
}

func stringSetEqual(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func sortedSetKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// HotplugStep is the pure port of qwerty-hotplug's handle_state. A nil
// known map marks the first observed state (baseline, no action).
func HotplugStep(st State, known map[string]bool, prevFocused string) HotplugResult {
	names := make(map[string]bool)
	for _, o := range st.Outputs {
		if o.Name != "" {
			names[o.Name] = true
		}
	}
	focused := st.FocusedOutput
	if known == nil {
		return HotplugResult{Known: names, PrevFocused: focused}
	}
	res := HotplugResult{Known: known, PrevFocused: focused}
	if stringSetEqual(names, known) {
		return res
	}
	added := make(map[string]bool)
	removed := make(map[string]bool)
	for n := range names {
		if !known[n] {
			added[n] = true
		}
	}
	for n := range known {
		if !names[n] {
			removed[n] = true
		}
	}
	res.Known = names
	res.Added = sortedSetKeys(added)
	res.Removed = sortedSetKeys(removed)
	if len(added) == 0 {
		return res
	}
	allSynthetic := true
	for n := range added {
		if !IsSyntheticOutput(n) {
			allSynthetic = false
			break
		}
	}
	if allSynthetic {
		return res
	}
	res.Trigger = true

	realOutputs := make([]Output, 0, len(st.Outputs))
	for _, o := range st.Outputs {
		if o.Name != "" && !IsSyntheticOutput(o.Name) {
			realOutputs = append(realOutputs, o)
		}
	}
	primary, secondary := PickOutputs(realOutputs)
	for _, o := range realOutputs {
		if !added[o.Name] {
			continue
		}
		var ws string
		switch o.Name {
		case primary:
			ws = "1"
		case secondary:
			ws = "11"
		default:
			continue
		}
		res.Views = append(res.Views, HotplugView{Output: o.Name, WS: ws})
	}
	restore := primary
	if prevFocused != "" && names[prevFocused] {
		restore = prevFocused
	}
	res.Restore = restore
	return res
}

// FormatHotplugLogLine formats the added/removed hotplug log entry.
func FormatHotplugLogLine(added, removed []string) string {
	return "hotplug added=" + strings.Join(added, ",") + " removed=" + strings.Join(removed, ",")
}
