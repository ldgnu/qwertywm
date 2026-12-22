package core

import "testing"

func bindingChords(snap Snapshot) map[string]BindingSnapshot {
	out := make(map[string]BindingSnapshot, len(snap.Bindings))
	for _, b := range snap.Bindings {
		out[b.Chord] = b
	}
	return out
}

func TestResetConfigStateInvalidatesBindingSnapshotCache(t *testing.T) {
	m := twoOutputs()
	run(t, m, "bind", "Super+a", "close")
	run(t, m, "bind-pointer", "Super+Left", "move")
	if got := len(m.Snapshot().Bindings); got != 2 {
		t.Fatalf("initial Snapshot.Bindings = %d, want 2", got)
	}

	m.ResetConfigState()
	if got := m.Snapshot().Bindings; len(got) != 0 {
		t.Errorf("Snapshot.Bindings after reset = %+v, want empty", got)
	}
}

func TestRestoreConfigStateInvalidatesBindingSnapshotCache(t *testing.T) {
	m := twoOutputs()
	run(t, m, "bind", "Super+a", "close")
	run(t, m, "bind-pointer", "Super+Left", "move")
	prev := m.SnapshotConfigState()
	if len(m.Snapshot().Bindings) != 2 {
		t.Fatal("Snapshot.Bindings did not cache initial bindings")
	}

	m.ResetConfigState()
	run(t, m, "bind", "Super+b", "spawn", "foot")
	if got := bindingChords(m.Snapshot()); len(got) != 1 {
		t.Fatalf("Snapshot.Bindings after bind B = %+v, want only B", got)
	}

	m.RestoreConfigState(prev)
	got := bindingChords(m.Snapshot())
	if _, ok := got["Super+a"]; !ok {
		t.Errorf("Snapshot.Bindings after restore missing Super+a: %+v", got)
	}
	if _, ok := got["Super+b"]; ok {
		t.Errorf("Snapshot.Bindings after restore still has Super+b: %+v", got)
	}
	var pointerFound bool
	for _, b := range m.Snapshot().Bindings {
		if b.Pointer && b.Chord == "Super+Left" && b.Action == "move" {
			pointerFound = true
		}
	}
	if !pointerFound {
		t.Errorf("pointer binding missing after restore: %+v", m.Snapshot().Bindings)
	}
}
