package core

import (
	"fmt"
	"testing"
)

func benchModel(b *testing.B) *Model {
	m := NewModel()
	m.Borders.Width = 2
	m.OutputAdded(1, "DP-1", Rect{X: 0, Y: 0, W: 1920, H: 1080})
	m.OutputAdded(2, "HDMI-A-1", Rect{X: 1920, Y: 0, W: 2560, H: 1440})
	for i := WindowID(10); i < 22; i++ {
		m.WindowAdded(i)
	}
	// Sample config-sized binding table.
	for i := 0; i < 80; i++ {
		_, _ = m.Dispatch([]string{"bind", fmt.Sprintf("Super+%s", string(rune('a'+i%26))), "spawn", "true"})
	}
	return m
}

func BenchmarkArrange(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.Arrange()
	}
}

func BenchmarkSnapshot(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.Snapshot()
	}
}

func BenchmarkSnapshotNoBindings(b *testing.B) {
	m := benchModel(b)
	m.Bindings = make(map[bindingKey]Binding)
	m.PointerBindings = make(map[pointerBindingKey]PointerBinding)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.Snapshot()
	}
}

func BenchmarkTreeFocusCycle(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = m.Dispatch([]string{"focus", "next"})
	}
}

func BenchmarkTreeToggleSplit(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = m.Dispatch([]string{"toggle-split"})
	}
}

func BenchmarkPointerMove(b *testing.B) {
	m := benchModel(b)
	id := WindowID(11)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.StartPointerOp(id, PointerActionMove)
		m.PointerOpDelta(10, 10)
		m.EndPointerOp()
	}
}

func BenchmarkResize(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = m.Dispatch([]string{"resize", "grow", "width", "4"})
	}
}
