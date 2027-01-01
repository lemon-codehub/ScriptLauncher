package desktop

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

func groupName(groups []launcher.Group, id int64) string {
	for _, g := range groups {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

func (a *app) sidebar() {
	ui.Column().Style(s.Width(215), s.Height(s.Fill), s.Background(rail), s.Padding(0, 11, 12), s.Gap(5), s.BorderWidth(0, 1, 0, 0), s.BorderColor(line)).Children(func() {
		ui.Box().DragWindow().Style(s.Height(52))
		ui.Text("资料库").Style(small, s.FontWeight(s.Semibold), s.Padding(4, 10))
		a.nav(launcher.Group{Name: "全部入口", Icon: "Layers"})
		ui.Row().Style(row, s.Padding(10, 4, 0, 11)).Children(func() {
			ui.Text("文件夹").Style(small, s.FontWeight(s.Semibold))
			ui.Spacer()
			action("FolderPlus", "新增分组").OnClick(func() { a.editGroup.Set(&launcher.Group{Icon: "Folder"}) })
		})
		groups := func() []launcher.Group { return a.state.Get().Groups }
		ui.List(groups, func(g launcher.Group) int64 { return g.ID }, func(g launcher.Group, r ui.ListRow) {
			a.nav(g)
		}).RowHeight(35).Reorder(func(items []int, to int) {
			var ids []int64
			for _, g := range ui.MoveItems(a.state.Peek().Groups, items, to) {
				ids = append(ids, g.ID)
			}
			a.change(a.service.ReorderGroups(ids))
		}).Label("分组").Style(flex)
		ui.Divider()
		ui.Row().Style(row, clickable, s.Height(34), s.PaddingX(11), s.TextColor(muted)).Label("远程控制台").OnClick(a.openRemote).Children(func() {
			glyph("Network", 17)
			ui.Text("远程控制台").Style(s.FontWeight(s.Semibold))
			ui.Spacer()
			ui.Text(func() string {
				if a.online.Get() {
					return "已开启"
				}
				return "关闭"
			}).Style(small, s.When(a.online, s.TextColor(good)))
		})
		ui.Row().Style(row, s.PaddingX(11), s.TextColor(muted)).Children(func() {
			glyph("SunMoon", 17)
			ui.Text("外观").Style(s.NoWrap(true))
			ui.Spacer()
			ui.Button(func() string { return themeName(a.theme.Get()) + "  ⌄" }).Menu(func(m *ui.Menu) {
				for _, mode := range []string{"system", "light", "dark"} {
					m.Item(themeName(mode)).Checked(themeName(a.theme.Peek()) == themeName(mode)).OnClick(func() {
						if a.report(a.service.SetPreference("desktop.theme", mode)) {
							a.theme.Set(mode)
						}
					})
				}
			}).Label("外观模式")
		})
	})
}

func themeName(mode string) string {
	switch mode {
	case "light":
		return "浅色"
	case "dark":
		return "深色"
	}
	return "跟随系统"
}

func (a *app) nav(g launcher.Group) {
	active := func() bool { return a.group.Get() == g.ID }
	item := ui.Row().Group().Style(row, clickable, s.Width(s.Fill), s.Height(33), s.Padding(0, 8, 0, 10), s.TextColor(ink),
		s.When(active, s.Background(pair("#dedee2", "#444449")))).Label("切换到" + g.Name).OnClick(func() {
		a.group.Set(g.ID)
		a.search.Set("")
	})
	if g.ID != 0 {
		item.ContextMenu(func(m *ui.Menu) { a.groupMenu(m, g) })
	}
	item.Children(func() {
		ui.Box().Style(s.TextColor(accent)).Children(func() { a.icon(g.Icon, 17) })
		ui.Text(g.Name).Style(flex, s.FontWeight(500), s.FontSize(14), s.NoWrap(true))
		ui.Text(func() string {
			n := 0
			for _, e := range a.state.Get().Entries {
				if g.ID == 0 || e.GroupID == g.ID {
					n++
				}
			}
			return fmt.Sprint(n)
		}).Style(small)
		if g.ID != 0 {
			action("Ellipsis", "管理分组 "+g.Name).Style(s.Width(22), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Menu(func(m *ui.Menu) { a.groupMenu(m, g) })
		} else {
			ui.Box().Style(s.Width(22))
		}
	})
}

func (a *app) groupMenu(m *ui.Menu, g launcher.Group) {
	m.Item("编辑分组").OnClick(func() { a.editGroup.Set(&g) })
	m.Item("删除分组").Danger().OnClick(func() { a.deleteGroup(g) })
}

func (a *app) header() {
	ui.Row().DragWindow().Style(row, s.Height(68), s.PaddingX(24), s.Gap(10)).Children(func() {
		ui.Text(func() string {
			if a.group.Get() == 0 {
				return "全部入口"
			}
			return groupName(a.state.Get().Groups, a.group.Get())
		}).Style(title, flex, s.FontSize(20))
		action("Plus", "新增入口").Style(s.TextColor(ink)).OnClick(a.createEntry)
		action("RefreshCw", "刷新入口").OnClick(a.refresh)
		toggleLog := func() { a.logHidden.Set(!a.logHidden.Peek()) }
		action("PanelBottom", "显示或隐藏日志").Style(s.When(func() bool { return !a.logHidden.Get() }, s.TextColor(accent))).OnClick(toggleLog)
		ui.Shortcut(ui.Cmd, ui.KeyJ, toggleLog)
		ui.Shortcut(ui.Cmd, ui.KeyR, a.refresh)
		ui.Show(func() bool { return a.group.Get() == 0 }, func() {
			action("ArrowDownWideNarrow", "排序").Style(s.When(func() bool { return a.order.Get() == 1 }, s.TextColor(accent))).Menu(func(m *ui.Menu) {
				for i, label := range []string{"按分组排列", "按使用频率"} {
					m.Item(label).Checked(a.order.Peek() == i).OnClick(func() { a.order.Set(i) })
				}
			})
		})
		input := ui.SearchField(a.search).Placeholder("搜索").Label("搜索入口")
		input.Style(s.Width(191), s.Height(29), s.Radius(9))
		ui.Shortcut(ui.Cmd, ui.KeyF, func() { input.Focus() })
		ui.Shortcut(ui.Cmd, ui.KeyN, a.createEntry)
	})
}

type section struct {
	name    string
	id      int64
	entries []launcher.Entry
}

func sections(state launcher.AppState, group int64, query string, frequency bool) []section {
	q := strings.ToLower(strings.TrimSpace(query))
	grouped := map[int64][]launcher.Entry{}
	var all []launcher.Entry
	for _, e := range state.Entries {
		if group != 0 && group != e.GroupID {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Name+" "+e.ScriptPath+" "+e.Arguments), q) {
			continue
		}
		if frequency && group == 0 {
			all = append(all, e)
		} else {
			grouped[e.GroupID] = append(grouped[e.GroupID], e)
		}
	}
	if len(all) > 0 {
		slices.SortStableFunc(all, func(a, b launcher.Entry) int {
			if a.ClickCount > b.ClickCount {
				return -1
			}
			if a.ClickCount < b.ClickCount {
				return 1
			}
			return strings.Compare(b.LastClickedAt, a.LastClickedAt)
		})
		return []section{{"按使用频率", 0, all}}
	}
	var out []section
	for _, g := range state.Groups {
		if entries := grouped[g.ID]; len(entries) > 0 {
			out = append(out, section{g.Name, g.ID, entries})
		}
	}
	return out
}

func (a *app) library() {
	ui.ScrollView().Style(fill, s.Padding(6, 24, 24), s.Gap(26)).Children(func() {
		ui.Dynamic(func() {
			query := a.search.Get()
			groups := sections(a.state.Get(), a.group.Get(), query, a.order.Get() == 1)
			if len(groups) == 0 {
				ui.Column().Style(s.Padding(60, 0), s.Gap(12), s.Align(s.Center), s.TextColor(muted)).Children(func() {
					glyph("SquareTerminal", 38)
					if query != "" {
						ui.Text("没有匹配的入口")
						ui.Button("清除搜索").OnClick(func() { a.search.Set("") })
					} else {
						ui.Text("还没有入口").Style(title)
						ui.Text("添加一个脚本、程序或常用命令，就可以在这里一键运行。")
						primary("Plus", "添加第一个入口", a.createEntry)
					}
				})
			}
			for _, group := range groups {
				ui.Column().Style(s.Gap(10)).Children(func() {
					ui.Row().Style(row).Children(func() {
						ui.Text(group.name).Style(s.TextColor(ink), s.FontWeight(s.Bold), s.FontSize(17))
						ui.Text(fmt.Sprint(len(group.entries))).Style(small)
					})
					grid := ui.GridView(group.entries, func(e launcher.Entry) int64 { return e.ID }, a.card).CellSize(189, 126)
					if query == "" && group.id != 0 {
						grid.Reorder(func(items []int, to int) {
							var ids []int64
							for _, e := range ui.MoveItems(group.entries, items, to) {
								ids = append(ids, e.ID)
							}
							a.change(a.service.ReorderEntries(group.id, ids))
						})
					}
					grid.Style(s.Gap(16), s.Padding(0))
				})
			}
		})
	})
}

func (a *app) card(e launcher.Entry, r ui.ListRow) {
	status := ui.NewMemo(func() string { return a.runs.Get().find(e.ID).status })
	white := s.Hex("#ffffff")
	card := r.Element().Group().Style(
		s.Cursor(s.CursorPointer), s.Align(s.Stretch), s.Gap(0), s.Padding(14, 16), s.Radius(17),
		entryColor(e.Color, e.ID).fill, s.TextColor(white),
		s.Hover(s.Opacity(.93)), s.Pressed(s.Opacity(.82)),
	).Label("运行 " + e.Name).OnClick(func() { a.start(e.ID) })
	card.ContextMenu(func(m *ui.Menu) { a.entryMenu(m, e) })
	if a.group.Peek() == 0 && a.order.Peek() == 1 {
		card.Tooltip("所属分组：" + groupName(a.state.Peek().Groups, e.GroupID))
	}
	ui.Row().Style(row, s.Gap(8)).Children(func() {
		a.icon(e.Icon, 32)
		ui.Spacer()
		if e.AllowRemote {
			ui.Box().Tooltip("已允许远程执行").Children(func() { glyph("Network", 15) })
		}
		ui.Show(func() bool { return status.Get() == "running" }, func() {
			ui.Box().Style(circle, s.Background(s.RGBA(0, 0, 0, .29))).Label("停止 " + e.Name).Tooltip("停止运行").OnClick(func() { a.stop(e.ID) }).Children(func() { glyph("Square", 13) })
		}, func() {
			ui.Box().Style(circle, s.Opacity(0), s.GroupHover(s.Opacity(1))).Children(func() { glyph("Play", 13) })
		})
		ui.Box().Label("管理入口 " + e.Name).Tooltip("更多操作").Style(circle).Menu(func(m *ui.Menu) { a.entryMenu(m, e) }).Children(func() { glyph("Ellipsis", 18) })
	})
	ui.Spacer()
	ui.Text(e.Name).Style(s.FontSize(17), s.FontWeight(s.Bold), s.NoWrap(true), s.TextColor(white))
	ui.Row().Style(row, s.Height(22), s.Gap(6), s.TextColor(s.RGBA(255, 255, 255, .92))).Children(func() {
		ui.Text(fmt.Sprintf("使用 %d 次", e.ClickCount)).Style(s.FontSize(12), s.NoWrap(true), s.TextColor(white))
		ui.Spacer()
		ui.Show(func() bool { return status.Get() != "" }, func() {
			ui.Row().Style(row, s.Gap(4), s.Radius(9), s.Padding(2, 7), s.Background(s.RGBA(0, 0, 0, .19))).Label("日志 " + e.Name).OnClick(func() { a.showLog(e.ID) }).Children(func() {
				ui.Text(func() string { return statusName(status.Get()) }).Style(s.FontWeight(s.Semibold), s.FontSize(11))
			})
		})
	})
}

func (a *app) entryMenu(m *ui.Menu, e launcher.Entry) {
	if a.runs.Peek().find(e.ID).status != "" {
		m.Item("查看日志").OnClick(func() { a.showLog(e.ID) })
	}
	if a.runs.Peek().find(e.ID).status == "running" {
		m.Item("停止运行").OnClick(func() { a.stop(e.ID) })
	}
	m.Item("编辑入口").OnClick(func() { a.editEntry.Set(&e) })
	m.Item("在文件管理器中打开").OnClick(func() { a.report(a.service.RevealEntry(e.ID)) })
	if len(a.state.Peek().Groups) > 1 {
		m.Submenu("移动到", func(m *ui.Menu) {
			for _, g := range a.state.Peek().Groups {
				if g.ID != e.GroupID {
					m.Item(g.Name).OnClick(func() { _, err := a.service.MoveEntry(e.ID, g.ID); a.change(err) })
				}
			}
		})
	}
	m.Separator()
	m.Item("删除入口").Danger().OnClick(func() { a.deleteEntry(e) })
}
