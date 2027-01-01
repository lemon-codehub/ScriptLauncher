package desktop

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func selectedLogText(el ui.Element) string {
	if !el.Valid() {
		return ""
	}
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	chunks := make([]string, 0, len(parts))
	for _, part := range parts {
		runes := []rune(part.Text)
		start := max(0, min(part.Start, len(runes)))
		end := max(start, min(part.End, len(runes)))
		chunks = append(chunks, string(runes[start:end]))
	}
	return strings.Join(chunks, "\n")
}

// Keep layout boundaries stable as the 64 KiB log tail slides. Separate text
// nodes copy with a newline between them, so split only at line boundaries.
type logBlock struct {
	offset int64
	text   string
}

func logBlocks(t task) []logBlock {
	const stride = 2048
	text := t.log
	offset := t.written - int64(len(text))
	var blocks []logBlock
	for len(text) > stride {
		// Align to the next stride in the original stream, not the truncated tail.
		n := int((-offset) & (stride - 1))
		if n < stride/2 {
			n += stride
		}
		if n >= len(text) {
			break
		}
		newline := strings.IndexByte(text[n:], '\n')
		if newline < 0 || n+newline+1 == len(text) {
			break
		}
		end := n + newline
		blocks = append(blocks, logBlock{offset, strings.Clone(readable(strings.TrimSuffix(text[:end], "\r")))})
		text = text[end+1:]
		offset += int64(end + 1)
	}
	last := readable(text)
	if len(blocks) > 0 {
		last = strings.Clone(last)
	}
	return append(blocks, logBlock{offset, last})
}

// A log write changes neither the tab labels nor their actions.
func sameTabs(a, b history) bool {
	if len(a) != len(b) {
		return false
	}
	for i, t := range a {
		if t.id != b[i].id || t.name != b[i].name || t.status != b[i].status {
			return false
		}
	}
	return true
}

func (a *app) console() {
	tabs := ui.NewMemoFunc(func() history {
		items := slices.Clone(a.runs.Get())
		for i := range items {
			items[i].log = ""
		}
		return items
	}, sameTabs)
	current := ui.NewMemo(func() task { return a.runs.Get().find(a.current.Get()) })
	var logBox ui.Element

	copyAll := func() {
		text := readable(current.Peek().log)
		if text == "" {
			return
		}
		a.ctx.WriteClipboard(text)
		a.ctx.Toast("日志已复制")
	}

	copyPreferred := func() {
		if selected := selectedLogText(logBox); selected != "" {
			a.ctx.WriteClipboard(selected)
			a.ctx.Toast("已复制选中内容")
			return
		}
		copyAll()
	}

	ui.Column().Style(fill, s.Background(paper)).Children(func() {
		ui.Row().Style(row, s.Background(rail), s.Padding(0, 14, 0, 16), s.Height(44), s.Gap(8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(line)).Children(func() {
			glyph("Terminal", 16)
			ui.Show(func() bool { return len(a.runs.Get()) == 0 }, func() {
				ui.Text("执行日志").Style(s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Spacer()
			}, func() {
				ui.Row().Style(flex, s.Height(s.Fill), s.Align(s.Center), s.Gap(4), s.Overflow(s.ScrollX)).Scrollbars(false).Children(func() {
					ui.Dynamic(func() {
						runs := tabs.Get()
						activeID := a.current.Get()
						for _, t := range runs {
							tab := t
							active := tab.id == activeID
							tabEl := ui.Row().Group().Style(
								row,
								s.Height(30),
								s.Padding(0, 7, 0, 10),
								s.Gap(6),
								s.Radius(15),
								s.Shrink(0),
								s.Cursor(s.CursorPointer),
							)
							if active {
								tabEl.Style(s.Background(glassActive), pillActiveShadow, s.TextColor(ink))
							} else {
								tabEl.Style(s.Background(s.Transparent), s.TextColor(muted), s.Hover(s.Background(wash)))
							}
							tabEl.Label("标签页 " + tab.name).Tooltip(tab.name + " · " + statusName(tab.status)).OnClick(func() {
								a.current.Set(tab.id)
							}).ContextMenu(func(m *ui.Menu) {
								if tab.status == "running" {
									m.Item("停止运行").OnClick(func() { a.stop(tab.id) })
								}
								m.Item("清空日志").OnClick(func() { a.clearLog(tab.id) })
								if tab.status != "running" {
									m.Separator()
									m.Item("关闭标签页").OnClick(func() { a.closeTab(tab.id) })
								}
								m.Item("关闭其他已结束标签页").OnClick(func() { a.closeOtherFinishedTabs(tab.id) })
								m.Item("关闭全部已结束标签页").OnClick(a.closeAllFinishedTabs)
							}).Children(func() {
								ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Shrink(0), s.Background(statusColor(tab.status)))
								ui.Text(tab.name).Style(s.FontSize(12), s.FontWeight(500), s.NoWrap(true), s.MaxWidth(150))
								if tab.status != "running" {
									closeBtn := ui.Box().Style(
										s.Width(18), s.Height(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0),
										s.TextColor(muted), s.Hover(s.Background(wash), s.TextColor(ink)),
									).Label("关闭标签页 " + tab.name).Tooltip("关闭标签页").OnClick(func() {
										a.closeTab(tab.id)
									})
									if !active {
										closeBtn.Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
									}
									closeBtn.Children(func() { glyph("X", 12) })
								}
							})
						}
					})
				})
				ui.Show(func() bool { return len(a.runs.Get()) > 1 }, func() {
					action("ChevronDown", "切换日志").Style(s.Shrink(0)).Menu(func(m *ui.Menu) {
						for _, t := range a.runs.Peek() {
							tab := t
							m.Item(tab.name + " · " + statusName(tab.status)).Checked(tab.id == a.current.Peek()).OnClick(func() { a.current.Set(tab.id) })
						}
						m.Separator()
						m.Item("关闭全部已结束标签页").OnClick(a.closeAllFinishedTabs)
					})
				})
				ui.Text(func() string { return statusName(current.Get().status) }).Style(small, s.Shrink(0), s.TextColor(func() s.Color { return statusColor(current.Get().status) }))
			})
			ui.Show(func() bool { return current.Get().status == "running" }, func() {
				button("停止运行").Style(s.Background(pair("#ff3b3015", "#ff453a26")), s.TextColor(bad), s.Shrink(0)).OnClick(func() { a.stop(a.current.Peek()) })
			})
			action("Copy", "复制日志").Tooltip("复制选中内容或全部日志").Style(s.Shrink(0)).OnClick(copyPreferred)
			action("Trash2", "清空日志").Style(s.Shrink(0)).OnClick(func() { a.clearLog(a.current.Peek()) })
		})

		ui.ScrollView().FollowEnd().Style(flex, s.Padding(14, 22)).Children(func() {
			ui.Show(func() bool { return current.Get().log == "" }, func() {
				ui.Text(func() string {
					if current.Get().status == "running" {
						return "等待输出…"
					}
					return "运行入口后，标准输出和错误信息会实时显示在这里。"
				}).Style(small)
			}, func() {
				ui.Column().Ref(&logBox).Style(s.Width(s.Fill)).ContextMenu(func(m *ui.Menu) {
					m.EditItems()
					m.Separator()
					m.Item("复制全部日志").OnClick(copyAll)
					m.Item("清空日志").OnClick(func() { a.clearLog(a.current.Peek()) })
				}).Selectable().Children(func() {
					ui.For(func() []logBlock { return logBlocks(current.Get()) }, func(block logBlock) int64 { return block.offset }, func(block logBlock) {
						ui.Text(block.text).Label("执行日志输出").Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(13), s.LineHeight(1.45))
					})
				})
			})
		})
	})
}
