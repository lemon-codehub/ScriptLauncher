package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

func BenchmarkConsoleUpdates(b *testing.B) {
	a, tt := testWindow(b)
	for i := 1; i <= 12; i++ {
		a.apply([]launcher.ExecutionEvent{{Kind: "started", EntryID: int64(i), EntryName: fmt.Sprint("Task", i)}})
	}
	a.apply([]launcher.ExecutionEvent{{Kind: "output", EntryID: 12, Text: strings.Repeat("building project: processing file.ts ...\n", 1600)}})
	tt.Advance(time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.apply([]launcher.ExecutionEvent{{Kind: "output", EntryID: 12, Text: fmt.Sprintf("updated module %08d\n", i)}})
		tt.Advance(40 * time.Millisecond)
	}
}

func BenchmarkRefreshUnchanged(b *testing.B) {
	a, tt := testWindow(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.refresh()
		tt.Frame()
	}
}

func TestLogBlocksCopy(t *testing.T) {
	a, tt := testWindow(t)
	raw := strings.Repeat("日志 test line\r\n\n", 480) + "last"
	a.current.Set(1)
	a.runs.Set(history{{id: 1, name: "构建项目", status: "success", log: raw}})
	tt.Advance(time.Second)
	// The scroll view follows the output, leaving the first block offscreen.
	tt.ClickAt(ui.Point{X: 245, Y: 735})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Advance(time.Second)
	if got := tt.Clipboard(); got != readable(raw) {
		t.Fatalf("copy mismatch: got %d bytes, want %d", len(got), len(readable(raw)))
	}
}

func TestLogBlocksRoundTrip(t *testing.T) {
	short := strings.Repeat("a", 2049)
	if got := logBlocks(task{log: short, written: 4000}); len(got) != 1 || got[0].text != short {
		t.Fatal("partial tail changed")
	}
	for _, line := range []string{"日志中文测试\r\n", "\n", "a", "a\r\r\n", "123456\n\n"} {
		raw := strings.Repeat(line, 10000)
		h := history{}.update(launcher.ExecutionEvent{Kind: "output", EntryID: 1, Text: raw})
		var text []string
		for _, b := range logBlocks(h[0]) {
			text = append(text, b.text)
		}
		if strings.Join(text, "\n") != readable(tail(raw)) {
			t.Fatal("log changed for", line)
		}
	}
}
