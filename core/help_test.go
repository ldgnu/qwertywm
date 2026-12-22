package core

import (
	"strings"
	"testing"
)

// TestHelpListsEveryCommandInAKnownGroup ensures no command silently
// disappears from the help output because of a missing or misspelled group.
func TestHelpListsEveryCommandInAKnownGroup(t *testing.T) {
	known := make(map[string]bool, len(helpGroups))
	for _, g := range helpGroups {
		known[g] = true
	}
	out := run(t, NewModel(), "help")
	for i := range commands {
		if !known[commands[i].group] {
			t.Errorf("command %q has unknown group %q", commands[i].name, commands[i].group)
		}
		if !strings.Contains(out, commands[i].usage) && !strings.Contains(out, commands[i].name) {
			t.Errorf("help output does not mention %q", commands[i].name)
		}
	}
	for _, g := range helpGroups {
		if !strings.Contains(out, g+":") {
			t.Errorf("help output missing the %q section", g)
		}
	}
}

// TestHelpLayoutsExposeExtendedLayouts ensures the new floating/fibonacci/
// columns layouts are discoverable from the layout command's help.
func TestHelpBindPointerDocumentsFloatMove(t *testing.T) {
	m := twoOutputs()
	out := run(t, m, "help", "bind-pointer")
	for _, want := range []string{"move", "float-move", "resize"} {
		if !strings.Contains(out, want) {
			t.Errorf("help bind-pointer does not mention %q:\n%s", want, out)
		}
	}
}

func TestHelpLayoutsExposeExtendedLayouts(t *testing.T) {
	m := twoOutputs()
	for _, layout := range []string{"fibonacci", "columns", "floating"} {
		out := run(t, m, "help", "layout")
		if !strings.Contains(out, layout) {
			t.Errorf("help layout does not mention %q:\n%s", layout, out)
		}
		if !strings.Contains(run(t, m, "help", "cycle-layout"), layout) {
			t.Errorf("help cycle-layout does not mention %q", layout)
		}
	}
}
