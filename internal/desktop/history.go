package desktop

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"scriptlauncher/internal/launcher"
)

const maxLog = 64 << 10

// Coalesce adjacent writes before posting to the UI thread. Never drop
// lifecycle events: a fast task may start and finish within one frame.
type eventQueue struct {
	mu      sync.Mutex
	pending []launcher.ExecutionEvent
	chunks  map[int][]byte
	post    func(func())
	deliver func([]launcher.ExecutionEvent)
}

func (q *eventQueue) push(e launcher.ExecutionEvent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		// Schedule one wakeup, even if the window is busy or minimized.
		time.AfterFunc(40*time.Millisecond, func() { q.post(q.flush) })
	}
	if e.Kind != "output" {
		q.pending = append(q.pending, e)
		return
	}
	if q.chunks == nil {
		q.chunks = make(map[int][]byte)
	}
	i := len(q.pending) - 1
	for i >= 0 && q.pending[i].EntryID != e.EntryID {
		i--
	}
	if i < 0 || q.pending[i].Kind != "output" {
		i = len(q.pending)
		q.pending = append(q.pending, launcher.ExecutionEvent{Kind: "output", EntryID: e.EntryID, EntryName: e.EntryName})
	}
	// Keep a little slack so small writes don't repeatedly copy the entire tail.
	b := q.chunks[i]
	if len(e.Text) > maxLog {
		e.Text = tail(e.Text)
	}
	if len(b) > 2*maxLog {
		copy(b, b[len(b)-maxLog:])
		b = b[:maxLog]
	}
	q.chunks[i] = append(b, e.Text...)
}

func (q *eventQueue) flush() {
	q.mu.Lock()
	events, chunks := q.pending, q.chunks
	q.pending, q.chunks = nil, nil
	q.mu.Unlock()
	for i, b := range chunks {
		events[i].Text = tail(string(b))
	}
	q.deliver(events)
}

type task struct {
	id                int64
	name, status, log string
	written           int64
}

type history []task

func tail(text string) string {
	if len(text) <= maxLog {
		return text
	}
	text = text[len(text)-maxLog:]
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return "…\n" + text
}

func (h history) find(id int64) task {
	for _, t := range h {
		if t.id == id {
			return t
		}
	}
	return task{}
}

func (h history) update(e launcher.ExecutionEvent) history {
	i := slices.IndexFunc(h, func(t task) bool { return t.id == e.EntryID })
	if i < 0 || e.Kind == "started" {
		if i >= 0 {
			h = slices.Delete(h, i, i+1)
		}
		h = slices.Insert(h, 0, task{id: e.EntryID, name: e.EntryName, status: "running"})
		i = 0
	}
	t := &h[i]
	switch e.Kind {
	case "output":
		t.written += int64(len(e.Text))
		t.log = tail(t.log + e.Text)
	case "finished":
		t.status = e.Status
		if e.Error != "" {
			t.log = tail(t.log + "\n" + e.Error)
		}
		if e.External && e.Status == "success" {
			t.status = "external"
		} else {
			t.log = tail(t.log + fmt.Sprintf("\n%s · 退出码 %d · %.2f 秒", statusName(t.status), e.ExitCode, float64(e.DurationMS)/1000))
		}
	}
	if len(h) > 32 {
		for j := len(h) - 1; j >= 32; j-- {
			if h[j].status != "running" {
				h = slices.Delete(h, j, j+1)
			}
		}
	}
	return h
}

func statusName(status string) string {
	switch status {
	case "running":
		return "运行中"
	case "stopped":
		return "已终止"
	case "success":
		return "成功"
	case "failed":
		return "失败"
	case "external":
		return "已打开终端"
	}
	return ""
}

func (a *app) apply(events []launcher.ExecutionEvent) {
	h := slices.Clone(a.runs.Peek())
	refresh := false
	trayChanged := false
	for _, e := range events {
		h = h.update(e)
		if e.Kind == "started" {
			a.showLog(e.EntryID)
			refresh = true
			trayChanged = true
		} else if e.Kind == "finished" {
			trayChanged = true
		}
	}
	a.runs.Set(h)
	if refresh {
		a.refresh()
	} else if trayChanged {
		a.refreshTrayMenu()
	}
}

func (a *app) showLog(id int64) {
	a.logHidden.Set(false)
	a.current.Set(id)
}

func (a *app) clearLog(id int64) {
	if id == 0 {
		return
	}
	h := slices.Clone(a.runs.Peek())
	for i, t := range h {
		if t.id == id {
			h[i].log = ""
			h[i].written = 0
		}
	}
	a.runs.Set(h)
}

func (a *app) closeTab(id int64) {
	h := slices.Clone(a.runs.Peek())
	idx := slices.IndexFunc(h, func(t task) bool { return t.id == id })
	if idx < 0 || h[idx].status == "running" {
		return
	}
	h = slices.Delete(h, idx, idx+1)
	a.runs.Set(h)
	if a.current.Peek() == id {
		if len(h) == 0 {
			a.current.Set(0)
		} else if idx < len(h) {
			a.current.Set(h[idx].id)
		} else {
			a.current.Set(h[len(h)-1].id)
		}
	}
}

func (a *app) closeOtherFinishedTabs(keepID int64) {
	h := slices.Clone(a.runs.Peek())
	kept := make(history, 0, len(h))
	for _, t := range h {
		if t.id == keepID || t.status == "running" {
			kept = append(kept, t)
		}
	}
	a.runs.Set(kept)
	if kept.find(a.current.Peek()).id == 0 {
		if len(kept) > 0 {
			a.current.Set(kept[0].id)
		} else {
			a.current.Set(0)
		}
	}
}

func (a *app) closeAllFinishedTabs() {
	h := slices.Clone(a.runs.Peek())
	kept := make(history, 0, len(h))
	for _, t := range h {
		if t.status == "running" {
			kept = append(kept, t)
		}
	}
	a.runs.Set(kept)
	if kept.find(a.current.Peek()).id == 0 {
		if len(kept) > 0 {
			a.current.Set(kept[0].id)
		} else {
			a.current.Set(0)
		}
	}
}

func (a *app) start(id int64) {
	a.showLog(id)
	if a.runs.Peek().find(id).status == "running" {
		return
	}
	a.report(a.service.StartEntry(id))
}

func (a *app) stop(id int64) {
	c := a.ctx
	go func() {
		if err := a.service.StopEntry(id); err != nil && c != nil {
			c.Post(func() { a.report(err) })
		}
	}()
}

func readable(text string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", "\n"), "�")
}
