package helper

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type fakeWSBackend struct {
	mu       sync.Mutex
	outputs  []Output
	commands [][]string
	fail     map[string]error
	onRun    func(args []string)
}

func newFakeWS(outputs ...Output) *fakeWSBackend {
	return &fakeWSBackend{outputs: cloneOutputs(outputs), fail: map[string]error{}}
}

func cloneOutputs(in []Output) []Output {
	out := make([]Output, len(in))
	copy(out, in)
	return out
}

func (b *fakeWSBackend) Outputs() ([]Output, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cloneOutputs(b.outputs), nil
}

func (b *fakeWSBackend) Run(args ...string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := append([]string(nil), args...)
	b.commands = append(b.commands, cp)
	if len(args) > 0 {
		if err, ok := b.fail[args[0]]; ok {
			return err
		}
	}
	if b.onRun != nil {
		b.onRun(args)
	}
	return nil
}

func (b *fakeWSBackend) commandStrings() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.commands))
	for i, c := range b.commands {
		out[i] = strings.Join(c, " ")
	}
	return out
}

func simpleRunSimulator(b *fakeWSBackend) func(args []string) {
	return func(args []string) {
		if len(args) != 2 {
			return
		}
		switch args[0] {
		case "focus-output":
			for i := range b.outputs {
				b.outputs[i].Focused = b.outputs[i].Name == args[1]
			}
		case "view":
			n, _ := strconv.Atoi(args[1])
			if n < 1 || n > 20 {
				return
			}
			target := ""
			for _, o := range b.outputs {
				if o.Focused {
					target = o.Name
				}
			}
			if target == "" {
				return
			}
			// If visible elsewhere, focus that output (simplified independent mode).
			ns := strconv.Itoa(n)
			for i := range b.outputs {
				if b.outputs[i].Workspace == ns && b.outputs[i].Name != target {
					for j := range b.outputs {
						b.outputs[j].Focused = b.outputs[j].Name == b.outputs[i].Name
					}
					return
				}
			}
			for i := range b.outputs {
				if b.outputs[i].Name == target {
					b.outputs[i].Workspace = ns
				}
			}
		}
	}
}

func TestWSSend(t *testing.T) {
	b := newFakeWS()
	if err := WSSend(b, 5); err != nil {
		t.Fatal(err)
	}
	got := b.commandStrings()
	if len(got) != 1 || got[0] != "send 5" {
		t.Errorf("commands = %v", got)
	}
}

func TestWSViewPrimary(t *testing.T) {
	b := newFakeWS(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "11"},
	)
	b.onRun = simpleRunSimulator(b)
	if err := WSView(b, 3, cloneOutputs(b.outputs)); err != nil {
		t.Fatal(err)
	}
	got := b.commandStrings()
	want := []string{"focus-output HDMI-A-1", "view 3"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

func TestWSViewSecondary(t *testing.T) {
	b := newFakeWS(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "11"},
	)
	b.onRun = simpleRunSimulator(b)
	if err := WSView(b, 12, cloneOutputs(b.outputs)); err != nil {
		t.Fatal(err)
	}
	got := b.commandStrings()
	want := []string{"focus-output DP-3", "view 12"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

func TestWSViewDetachesFromWrongOutput(t *testing.T) {
	b := newFakeWS(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "3"},
	)
	b.onRun = simpleRunSimulator(b)
	if err := WSView(b, 3, cloneOutputs(b.outputs)); err != nil {
		t.Fatal(err)
	}
	got := b.commandStrings()
	want := []string{
		"focus-output DP-3",
		"view 11",
		"focus-output HDMI-A-1",
		"view 3",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

func TestWSViewNoOutputsIsUsage(t *testing.T) {
	b := newFakeWS()
	err := WSView(b, 1, []Output{})
	if !errors.Is(err, ErrUsage) {
		t.Errorf("err = %v, want ErrUsage", err)
	}
}

func TestWSViewPropagatesViewError(t *testing.T) {
	b := newFakeWS(Output{Name: "HDMI-A-1", Workspace: "1", Focused: true})
	b.fail["view"] = errors.New("boom")
	if err := WSView(b, 2, cloneOutputs(b.outputs)); err == nil {
		t.Fatal("expected error")
	}
}

func TestWSCycle(t *testing.T) {
	cases := []struct {
		name    string
		outs    []Output
		dir     string
		want    string
		wantErr bool
	}{
		{
			name: "primary next wraps",
			outs: []Output{
				{Name: "HDMI-A-1", Workspace: "10", Focused: true},
				{Name: "DP-3", Workspace: "11"},
			},
			dir:  "next",
			want: "view 1",
		},
		{
			name: "primary next increments",
			outs: []Output{
				{Name: "HDMI-A-1", Workspace: "4", Focused: true},
				{Name: "DP-3", Workspace: "11"},
			},
			dir:  "next",
			want: "view 5",
		},
		{
			name: "primary prev wraps",
			outs: []Output{
				{Name: "HDMI-A-1", Workspace: "1", Focused: true},
				{Name: "DP-3", Workspace: "11"},
			},
			dir:  "prev",
			want: "view 10",
		},
		{
			name: "secondary prev wraps to 20",
			outs: []Output{
				{Name: "HDMI-A-1", Workspace: "1"},
				{Name: "DP-3", Workspace: "11", Focused: true},
			},
			dir:  "prev",
			want: "view 20",
		},
		{
			name: "secondary next increments",
			outs: []Output{
				{Name: "HDMI-A-1", Workspace: "1"},
				{Name: "DP-3", Workspace: "15", Focused: true},
			},
			dir:  "next",
			want: "view 16",
		},
		{
			name: "out of range starts at lo",
			outs: []Output{
				{Name: "HDMI-A-1", Workspace: "17", Focused: true},
				{Name: "DP-3", Workspace: "11"},
			},
			dir:  "next",
			want: "view 2",
		},
		{
			name:    "empty outputs usage",
			outs:    []Output{},
			dir:     "next",
			wantErr: true,
		},
		{
			name:    "bad direction",
			outs:    []Output{{Name: "HDMI-A-1", Workspace: "1", Focused: true}},
			dir:     "sideways",
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newFakeWS(tc.outs...)
			b.onRun = simpleRunSimulator(b)
			err := WSCycle(b, tc.dir, cloneOutputs(tc.outs))
			if tc.wantErr {
				if !errors.Is(err, ErrUsage) {
					t.Errorf("err = %v, want ErrUsage", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := b.commandStrings()
			found := false
			for _, c := range got {
				if c == tc.want {
					found = true
				}
			}
			if !found {
				t.Errorf("commands = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestWSMove(t *testing.T) {
	b := newFakeWS(
		Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
		Output{Name: "DP-3", Workspace: "11"},
	)
	b.onRun = simpleRunSimulator(b)
	if err := WSMove(b, 7); err != nil {
		t.Fatal(err)
	}
	got := b.commandStrings()
	want := []string{"send 7", "focus-output HDMI-A-1", "view 7"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("commands = %v, want %v", got, want)
	}
}

func TestFocusedName(t *testing.T) {
	outs := []Output{{Name: "A"}, {Name: "B", Focused: true}}
	if got := FocusedName(outs); got != "B" {
		t.Errorf("FocusedName = %q", got)
	}
	if got := FocusedName([]Output{{Name: "A"}}); got != "A" {
		t.Errorf("FocusedName fallback = %q", got)
	}
	if got := FocusedName(nil); got != "" {
		t.Errorf("FocusedName empty = %q", got)
	}
}
