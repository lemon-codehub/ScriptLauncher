package desktop

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) console() {
	current := ui.NewMemo(func() task { return a.runs.Get().find(a.current.Get()) })
	ui.Column().Style(fill, s.Background(paper)).Children(func() {
		ui.Row().Style(row, s.PaddingX(22), s.Height(47), s.BorderWidth(0, 0, 1, 0), s.BorderColor(line)).Children(func() {
			glyph("Terminal", 17)
			ui.Text("执行日志").Style(s.FontWeight(s.Semibold))
			ui.Show(func() bool { return len(a.runs.Get()) > 0 }, func() {
				ui.Button(func() string {
					if current.Get().id == 0 {
						return "选择任务"
					}
					return current.Get().name + "  ⌄"
				}).Label("切换日志").Style(s.MaxWidth(246)).Menu(func(m *ui.Menu) {
					for _, t := range a.runs.Peek() {
						m.Item(t.name + " · " + statusName(t.status)).Checked(t.id == a.current.Peek()).OnClick(func() { a.current.Set(t.id) })
					}
				})
				ui.Text(func() string { return statusName(current.Get().status) }).Style(small, s.TextColor(func() s.Color { return statusColor(current.Get().status) }))
			})
			ui.Spacer()
			ui.Show(func() bool { return current.Get().status == "running" }, func() {
				ui.Button("停止运行").Style(s.TextColor(bad)).OnClick(func() { a.stop(a.current.Peek()) })
			})
			action("Copy", "复制日志").OnClick(func() { a.ctx.WriteClipboard(readable(current.Peek().log)); a.ctx.Toast("日志已复制") })
			action("Trash2", "清空日志").OnClick(func() {
				h := slices.Clone(a.runs.Peek())
				for i, t := range h {
					if t.id == a.current.Peek() {
						h[i].log = ""
					}
				}
				a.runs.Set(h)
			})
		})
		ui.ScrollView().FollowEnd().Style(flex, s.Padding(14, 23)).Children(func() {
			ui.Show(func() bool { return current.Get().log == "" }, func() {
				ui.Text(func() string {
					if current.Get().status == "running" {
						return "等待输出…"
					}
					return "运行入口后，标准输出和错误信息会实时显示在这里。"
				}).Style(small)
			}, func() {
				ui.Text(func() string { return readable(current.Get().log) }).Selectable().Style(s.Font("monospace"), s.FontSize(13), s.LineHeight(1.45))
			})
		})
	})
}
