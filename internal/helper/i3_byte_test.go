package helper

import (
	"testing"
)

func TestMarshalTreeJSONMatchesBuildTree(t *testing.T) {
	states := []*State{
		{},
		sampleTreeState(),
		{
			FocusedOutput: "eDP-1 & <main>",
			Outputs: []Output{
				{Name: "eDP-1 & <main>", X: 0, Y: 0, Width: 1920, Height: 1080, Workspace: "4", Focused: true},
				{Name: "output-1", X: 1920, Y: 0, Width: 1920, Height: 1080, Workspace: "11"},
			},
			Workspaces: []Workspace{
				{Name: "4", Layout: "splith", Windows: []uint64{1}},
				{Name: "11", Layout: "tabbed"},
				{Name: "12", Layout: "columns", Windows: []uint64{2, 3}},
			},
		},
	}
	for i, st := range states {
		want := MarshalNoEscape(BuildTree(st))
		got := MarshalTreeJSON(st)
		if got != want {
			t.Fatalf("state %d:\ngot:  %s\nwant: %s", i, got, want)
		}
	}
	if got, want := MarshalTreeJSON(nil), MarshalNoEscape(BuildTree(nil)); got != want {
		t.Fatalf("nil state:\ngot:  %s\nwant: %s", got, want)
	}
}
