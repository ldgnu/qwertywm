package helper

import (
	"encoding/json"
	"testing"
)

func benchStateBytes(b *testing.B) []byte {
	b.Helper()
	st := sampleTreeState()
	st.Windows = make([]Window, 0, 12)
	for i := 1; i <= 12; i++ {
		st.Windows = append(st.Windows, Window{
			ID: uint64(i), AppID: "foot", Title: "terminal", Workspace: "1",
			X: 0, Y: 0, Width: 800, Height: 600,
		})
	}
	raw, err := json.Marshal(st)
	if err != nil {
		b.Fatal(err)
	}
	return raw
}

func BenchmarkParseState(b *testing.B) {
	raw := benchStateBytes(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ParseState(raw)
	}
}

func BenchmarkBuildTree(b *testing.B) {
	st := sampleTreeState()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildTree(st)
	}
}

func BenchmarkMarshalTreeJSON(b *testing.B) {
	st := sampleTreeState()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = MarshalTreeJSON(st)
	}
}

func BenchmarkBuildTreeMarshal(b *testing.B) {
	st := sampleTreeState()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = MarshalNoEscape(BuildTree(st))
	}
}

func BenchmarkRenderLayout(b *testing.B) {
	st := sampleTreeState()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = RenderLayout(st, "#abcdef")
	}
}

func BenchmarkWSView(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		fb := newFakeWS(
			Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
			Output{Name: "DP-3", Workspace: "11"},
		)
		fb.onRun = simpleRunSimulator(fb)
		b.StartTimer()
		_ = WSView(fb, 3, nil)
	}
}

func BenchmarkWSCycle(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		fb := newFakeWS(
			Output{Name: "HDMI-A-1", Workspace: "1", Focused: true},
			Output{Name: "DP-3", Workspace: "11"},
		)
		fb.onRun = simpleRunSimulator(fb)
		b.StartTimer()
		_ = WSCycle(fb, "next", nil)
	}
}
