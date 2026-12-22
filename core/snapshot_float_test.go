package core

import "testing"

func TestSnapshotWindowFloatRectPreservedUnderFullscreen(t *testing.T) {
	m := twoOutputs()
	m.WindowAdded(10)
	w := m.Windows[10]
	m.setFloating(w, true)
	w.FloatRect = Rect{X: 50, Y: 60, W: 500, H: 400}

	snap := m.Snapshot()
	if len(snap.Windows) != 1 || snap.Windows[0].FloatRect == nil {
		t.Fatalf("floating snapshot missing float_rect: %+v", snap.Windows)
	}
	if fr := snap.Windows[0].FloatRect; fr.X != 50 || fr.Y != 60 || fr.Width != 500 || fr.Height != 400 {
		t.Errorf("float_rect = %+v, want 50,60 500x400", fr)
	}

	m.WindowFullscreenRequested(w.ID, 0)
	snap = m.Snapshot()
	got := snap.Windows[0]
	if !got.Fullscreen {
		t.Fatal("window not fullscreen in snapshot")
	}
	if got.FloatRect == nil || got.FloatRect.Width != 500 || got.FloatRect.Height != 400 {
		t.Errorf("fullscreen snapshot lost float_rect: %+v", got.FloatRect)
	}
}
