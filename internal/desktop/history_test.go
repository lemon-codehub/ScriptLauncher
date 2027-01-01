package desktop

import (
	"scriptlauncher/internal/launcher"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestOutputBatchKeepsLifecycleAndBounds(t *testing.T) {
	posted := make(chan func(), 1)
	var batch []launcher.ExecutionEvent
	q := eventQueue{post: func(f func()) { posted <- f }, deliver: func(b []launcher.ExecutionEvent) { batch = b }}
	q.push(launcher.ExecutionEvent{Kind: "started", EntryID: 1})
	for range 10000 {
		q.push(launcher.ExecutionEvent{Kind: "output", EntryID: 1, Text: "中文日志输出\n"})
		q.push(launcher.ExecutionEvent{Kind: "output", EntryID: 2, Text: "another\n"})
	}
	q.push(launcher.ExecutionEvent{Kind: "finished", EntryID: 1, Status: "success"})
	select {
	case f := <-posted:
		f()
	case <-time.After(time.Second):
		t.Fatal("no UI wakeup")
	}
	if len(batch) != 4 || batch[0].Kind != "started" || batch[3].Kind != "finished" {
		t.Fatalf("unexpected event count: %d", len(batch))
	}
	if !strings.HasSuffix(batch[1].Text, "中文日志输出\n") || !strings.HasSuffix(batch[2].Text, "another\n") {
		t.Fatal("mixed output")
	}
	for _, e := range batch {
		if len(e.Text) > maxLog+4 || !utf8.ValidString(e.Text) {
			t.Fatal("invalid log tail")
		}
	}
}

func TestFrequencyAndGroupOrder(t *testing.T) {
	state := launcher.AppState{Groups: []launcher.Group{{ID: 2}, {ID: 1}}, Entries: []launcher.Entry{{ID: 1, GroupID: 1, ClickCount: 2}, {ID: 2, GroupID: 2, ClickCount: 1}, {ID: 3, GroupID: 1, ClickCount: 2, LastClickedAt: "2026"}}}
	if rows := sections(state, 0, "", false); len(rows) != 2 || rows[0].id != 2 {
		t.Fatal(rows)
	}
	if rows := sections(state, 0, "", true); len(rows) != 1 || rows[0].entries[0].ID != 3 || rows[0].entries[2].ID != 2 {
		t.Fatal(rows)
	}
	if rows := sections(state, 1, "", true); len(rows) != 1 || rows[0].entries[0].ID != 1 {
		t.Fatal(rows)
	}
}

func TestIconCatalog(t *testing.T) {
	if len(emojis()) < 1800 || len(symbols) < 1500 {
		t.Fatal("incomplete icon data")
	}
	for _, i := range symbols {
		if vector(i.name) == nil {
			t.Errorf("invalid SVG: %s", i.name)
		}
	}
}
