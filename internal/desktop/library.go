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
	ui.Column().Style(
		s.Width(215), s.Height(s.Fill), s.Background(rail), s.Padding(0, 9, 10), s.Gap(4),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(separator),
	).Children(func() {
		ui.Box().DragWindow().Style(s.Height(42))
		ui.Text("资料库").Style(small, s.FontWeight(s.Semibold), s.Padding(4, 10))
		a.nav(launcher.Group{Name: "全部入口", Icon: "Layers"})
		ui.Row().Style(row, s.Padding(10, 4, 0, 10)).Children(func() {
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
		ui.Row().Style(row, clickable, s.Height(36), s.Radius(13), s.PaddingX(10)).Label("设置").OnClick(a.openSettings).Children(func() {
			ui.Box().Style(s.TextColor(accent)).Children(func() { glyph("Settings", 17) })
			ui.Text("设置").Style(s.FontSize(14))
			ui.Spacer()
			ui.Show(a.online, func() {
				ui.Box().Style(
					s.Width(24), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
					s.Background(pair("#1080611f", "#56dcb326")), s.TextColor(good),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(pair("#10806133", "#56dcb33d"))),
				).Label("远程已开启").Tooltip("远程已开启").OnClick(a.openRemote).Children(func() {
					glyph("Radio", 14)
				})
			})
		})
	})
}

func (a *app) nav(g launcher.Group) {
	active := func() bool { return a.group.Get() == g.ID }
	item := ui.Row().Group().Style(row, clickable, s.Width(s.Fill), s.Height(33), s.Radius(12), s.Padding(0, 8, 0, 10), s.TextColor(ink),
		s.When(active, s.Background(glassActive), pillActiveShadow)).Label("切换到" + g.Name).OnClick(func() {
		a.group.Set(g.ID)
		a.search.Set("")
	})
	if g.ID != 0 {
		item.ContextMenu(func(m *ui.Menu) { a.groupMenu(m, g) })
	}
	item.Children(func() {
		ui.Box().Style(s.TextColor(accent)).Children(func() { a.icon(g.Icon, 17) })
		ui.Text(g.Name).Style(flex, s.FontWeight(500), s.FontSize(14), s.NoWrap(true))
		ui.Show(a.showCounts, func() {
			ui.Text(func() string {
				n := 0
				for _, e := range a.state.Get().Entries {
					if g.ID == 0 || e.GroupID == g.ID {
						n++
					}
				}
				return fmt.Sprint(n)
			}).Style(small)
		})
		if g.ID != 0 {
			action("Ellipsis", "管理分组 "+g.Name).Style(s.Width(22), s.Height(22), s.Radius(11), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Menu(func(m *ui.Menu) { a.groupMenu(m, g) })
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
	ui.Row().DragWindow().Style(row, s.Height(62), s.PaddingX(24), s.Gap(10),
		s.Background(pair("#f0f1f5", "#202024")), s.BorderWidth(0, 0, 1, 0), s.BorderColor(separator)).Children(func() {
		ui.Row().Style(row, flex, s.Gap(8)).Children(func() {
			ui.Text(func() string {
				if a.group.Get() == 0 {
					return "全部入口"
				}
				return groupName(a.state.Get().Groups, a.group.Get())
			}).Style(title, s.FontSize(21))
			ui.Show(func() bool { return a.group.Get() != 0 }, func() {
				ui.Box().Style(s.Radius(10), s.Background(wash), s.Padding(2, 8)).Children(func() {
					ui.Text(func() string {
						secs := sections(a.state.Get(), a.group.Get(), a.search.Get(), false)
						n := 0
						for _, sec := range secs {
							n += len(sec.entries)
						}
						return fmt.Sprintf("%d 个入口", n)
					}).Style(small, s.FontWeight(500))
				})
			})
		})
		// Primary capsule CTA for adding a new entry
		ui.PrimaryButton("").Label("新增入口").Tooltip("新增入口 (⌘N)").Style(
			compactButton, s.Height(32), s.Radius(16), s.Gap(5), primaryShadow,
		).OnClick(a.createEntry).Children(func() {
			glyph("Plus", 15)
			ui.Text("新增入口").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
		})
		// Card / List view switcher placed immediately to the right of "+ 新增入口"
		ui.Row().Style(
			row, s.Height(32), s.Radius(16), s.Padding(2), s.Gap(2), s.Background(trackFill),
		).Children(func() {
			for _, opt := range []struct {
				mode, icon, label string
			}{
				{"card", "LayoutGrid", "卡片视图"},
				{"list", "List", "列表视图"},
			} {
				item := opt
				active := func() bool { return a.viewMode.Get() == item.mode }
				ui.Button("").Label(item.label).Tooltip(item.label).Style(
					s.Width(32), s.Height(28), s.Padding(0), s.BorderWidth(0), s.Radius(14),
					s.Background(s.Transparent), s.TextColor(muted), s.Shadow(s.BoxShadow{}),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(wash)),
					s.When(active, s.Background(glassActive), s.TextColor(accent), pillActiveShadow),
				).OnClick(func() { a.viewMode.Set(item.mode) }).Children(func() {
					glyph(item.icon, 14)
				})
			}
		})
		// Grouped Liquid Glass utility capsule
		toggleLog := func() { a.logHidden.Set(!a.logHidden.Peek()) }
		ui.Row().Style(
			row, s.Height(32), s.Radius(16), s.Padding(1, 3), s.Gap(2),
			s.Background(glassPill), s.BorderWidth(1), s.BorderColor(glassEdge), glassShadow,
		).Children(func() {
			action("RefreshCw", "刷新入口").OnClick(a.refresh)
			action("PanelBottom", "显示或隐藏日志").Style(s.When(func() bool { return !a.logHidden.Get() }, s.TextColor(accent))).OnClick(toggleLog)
			ui.Show(func() bool { return a.group.Get() == 0 }, func() {
				action("ArrowDownWideNarrow", "排序").Style(s.When(func() bool { return a.order.Get() == 1 }, s.TextColor(accent))).Menu(func(m *ui.Menu) {
					for i, label := range []string{"按分组排列", "按使用频率"} {
						m.Item(label).Checked(a.order.Peek() == i).OnClick(func() { a.order.Set(i) })
					}
				})
			})
		})
		ui.Shortcut(ui.Cmd, ui.KeyJ, toggleLog)
		ui.Shortcut(ui.Cmd, ui.KeyR, a.refresh)
		input := ui.SearchField(a.search).Placeholder("搜索").Label("搜索入口")
		input.Style(s.Width(180), s.Height(32), s.Radius(16), s.Background(paper), s.BorderColor(glassEdge))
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
		if q != "" {
			haystack := e.Name + " " + e.ScriptPath + " " + e.Arguments + " " + e.Shortcut
			if e.IsWorkflow() {
				haystack += " 工作流 workflow"
			}
			if !strings.Contains(strings.ToLower(haystack), q) {
				continue
			}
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

var cardSizes = [...]struct {
	key           string
	width, height float32
	icon, font    int
	pad           float32
}{
	{"small", 158, 105, 26, 15, 10},
	{"medium", 189, 126, 32, 17, 14},
	{"large", 243, 153, 40, 19, 18},
}

func (a *app) library() {
	ui.ScrollView().Style(fill, s.Padding(16, 24, 24), s.Gap(22)).Children(func() {
		ui.Show(a.fileDragOver, func() {
			ui.Row().Style(row, s.Padding(12, 16), s.Radius(12), s.Background(wash), s.BorderWidth(1.5), s.BorderColor(accent)).Children(func() {
				ui.Box().Style(s.TextColor(accent)).Children(func() { glyph("Upload", 18) })
				ui.Text("松开文件即可快速创建入口（支持脚本、可执行文件或 macOS App）").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(ink))
			})
		})
		ui.Dynamic(func() {
			size := cardSizes[a.cardSize.Get()]
			mode := a.viewMode.Get()
			selectedGroup := a.group.Get()
			query := a.search.Get()
			groups := sections(a.state.Get(), selectedGroup, query, a.order.Get() == 1)
			if len(groups) == 0 {
				ui.Column().Style(s.Padding(60, 0), s.Gap(12), s.Align(s.Center), s.TextColor(muted)).Children(func() {
					glyph("SquareTerminal", 38)
					if query != "" {
						ui.Text("没有匹配的入口")
						button("清除搜索").OnClick(func() { a.search.Set("") })
					} else {
						ui.Text("还没有入口").Style(title)
						ui.Text("添加一个脚本、程序或常用命令，就可以在这里一键运行。")
						primary("Plus", "添加第一个入口", a.createEntry)
					}
				})
			}
			for _, group := range groups {
				grp := group
				ui.Column().Style(s.Gap(12)).Children(func() {
					// Show section heading only in "全部入口" view; when a specific group is selected,
					// the top header already displays the group title and entry count.
					if selectedGroup == 0 {
						ui.Row().Style(row).Children(func() {
							ui.Text(grp.name).Style(s.TextColor(ink), s.FontWeight(s.Bold), s.FontSize(17))
							ui.Text(fmt.Sprint(len(grp.entries))).Style(small)
							if grp.id != 0 {
								ui.Box().Style(s.Padding(0, 0, 0, 2)).Children(func() {
									action("Plus", "在 "+grp.name+" 新增入口").OnClick(func() { a.createEntryInGroup(grp.id) })
								})
							}
						})
					}
					if mode == "list" {
						// Clean macOS inset-grouped list container (concentric 16px outer radius)
						ui.Column().Style(
							s.Width(s.Fill), s.Background(paper), s.Radius(16),
							s.BorderWidth(1), s.BorderColor(line), s.Padding(4),
						).Children(func() {
							list := ui.List(grp.entries, func(e launcher.Entry) int64 { return e.ID }, a.listRow).RowHeight(56)
							if query == "" && grp.id != 0 {
								list.Reorder(func(items []int, to int) {
									var ids []int64
									for _, e := range ui.MoveItems(grp.entries, items, to) {
										ids = append(ids, e.ID)
									}
									a.change(a.service.ReorderEntries(grp.id, ids))
								})
							}
							list.Style(s.Width(s.Fill), s.Height(float32(len(grp.entries)*56)))
						})
					} else {
						grid := ui.GridView(grp.entries, func(e launcher.Entry) int64 { return e.ID }, a.card).CellSize(size.width, size.height)
						if query == "" && grp.id != 0 {
							grid.Reorder(func(items []int, to int) {
								var ids []int64
								for _, e := range ui.MoveItems(grp.entries, items, to) {
									ids = append(ids, e.ID)
								}
								a.change(a.service.ReorderEntries(grp.id, ids))
							})
						}
						grid.Style(s.Gap(16), s.Padding(0))
					}
					if selectedGroup != 0 && query == "" {
						addStyle := s.Of(
							row, clickable, s.Height(46), s.Justify(s.Center), s.Gap(6),
							s.Radius(16), s.BorderWidth(1.5), s.BorderStyle(s.Dashed), s.BorderColor(line),
							s.TextColor(accent), s.Background(paper), s.Hover(s.Background(wash)),
						)
						addBtn := ui.Row().Style(addStyle)
						if mode == "list" {
							addBtn.Style(s.Width(s.Fill))
						} else {
							addBtn.Style(s.Width(size.width))
						}
						addBtn.Label("新增入口到 " + grp.name).OnClick(func() {
							a.createEntryInGroup(grp.id)
						}).Children(func() {
							glyph("Plus", 16)
							ui.Text(func() string {
								if mode == "list" {
									return "新增入口到 " + grp.name
								}
								return "新增卡片"
							}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
						})
					}
				})
			}
		})
	})
}

func (a *app) card(e launcher.Entry, r ui.ListRow) {
	size := cardSizes[a.cardSize.Peek()]
	status := ui.NewMemo(func() string { return a.runs.Get().find(e.ID).status })
	white := s.Hex("#ffffff")
	card := r.Element().Group().Style(
		s.Cursor(s.CursorPointer), s.Align(s.Stretch), s.Gap(0), s.Padding(size.pad, size.pad+2), s.Radius(size.pad+6),
		entryColor(e.Color, e.ID).fill, s.TextColor(white), cardShadow,
		s.Hover(s.Opacity(.94)), s.Pressed(s.Opacity(.84)),
	).Label("运行 " + e.Name).OnClick(func() { a.start(e.ID) })
	card.ContextMenu(func(m *ui.Menu) { a.entryMenu(m, e) })
	if a.group.Peek() == 0 && a.order.Peek() == 1 {
		card.Tooltip("所属分组：" + groupName(a.state.Peek().Groups, e.GroupID))
	}
	// Reserve room for both status icons and the two actions on small cards.
	topGap := float32(7)
	if e.Shortcut != "" && e.AllowRemote {
		topGap = 4
	}
	ui.Row().Style(row, s.Gap(topGap)).Children(func() {
		a.icon(e.Icon, size.icon)
		ui.Spacer()
		if e.Shortcut != "" {
			ui.Box().Tooltip("全局快捷键：" + e.Shortcut).Children(func() { glyph("Keyboard", 14) })
		}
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
	if e.IsWorkflow() {
		wfModeLabel := "串行"
		if e.WorkflowMode == launcher.WorkflowModeParallel {
			wfModeLabel = "并行"
		}
		wfBadge := fmt.Sprintf("工作流 · %s %d步", wfModeLabel, len(e.WorkflowSteps))
		ui.Row().Style(row, s.Gap(4), s.Padding(0, 0, 3)).Children(func() {
			ui.Row().Style(row, s.Gap(4), s.Radius(9), s.Padding(2, 6), s.Background(s.RGBA(0, 0, 0, .25))).Children(func() {
				glyph("Workflow", 11)
				ui.Text(wfBadge).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.NoWrap(true), s.TextColor(white))
			})
		})
	}
	badge := func() {
		ui.Show(func() bool { return status.Get() != "" }, func() {
			ui.Row().Style(row, s.Shrink(0), s.Radius(9), s.Padding(2, 7), s.Background(s.RGBA(0, 0, 0, .19))).Label("日志 " + e.Name).OnClick(func() { a.showLog(e.ID) }).Children(func() {
				ui.Text(func() string { return statusName(status.Get()) }).Style(s.FontWeight(s.Semibold), s.FontSize(11))
			})
		})
	}
	ui.Row().Style(row, s.Gap(6)).Children(func() {
		ui.Text(e.Name).Style(flex, s.FontSize(size.font), s.FontWeight(s.Bold), s.NoWrap(true), s.TextColor(white))
		ui.Show(func() bool { return !a.showUsage.Get() }, badge)
	})
	ui.Show(a.showUsage, func() {
		ui.Row().Style(row, s.Height(22), s.Gap(6)).Children(func() {
			ui.Text(fmt.Sprintf("使用 %d 次", e.ClickCount)).Style(flex, s.FontSize(12), s.NoWrap(true), s.TextColor(white))
			badge()
		})
	})
}

func entrySubtitle(e launcher.Entry) string {
	if e.IsWorkflow() {
		mode := "串行"
		if e.WorkflowMode == launcher.WorkflowModeParallel {
			mode = "并行"
		}
		return fmt.Sprintf("工作流 · %s %d 步", mode, len(e.WorkflowSteps))
	}
	if e.InlineScript {
		firstLine, _, _ := strings.Cut(strings.TrimSpace(e.ScriptPath), "\n")
		if firstLine == "" {
			return "内联脚本"
		}
		return "内联脚本 · " + firstLine
	}
	if e.Arguments != "" {
		return e.ScriptPath + " " + e.Arguments
	}
	return e.ScriptPath
}

func (a *app) listRow(e launcher.Entry, r ui.ListRow) {
	status := ui.NewMemo(func() string { return a.runs.Get().find(e.ID).status })
	white := s.Hex("#ffffff")
	item := ui.Row().Group().Style(
		row, s.Width(s.Fill), s.Height(52), s.Padding(0, 12), s.Gap(12),
		s.Radius(12), s.Cursor(s.CursorPointer), s.Hover(s.Background(wash)),
	).Label("运行 " + e.Name).OnClick(func() { a.start(e.ID) })
	item.ContextMenu(func(m *ui.Menu) { a.entryMenu(m, e) })
	if a.group.Peek() == 0 && a.order.Peek() == 1 {
		item.Tooltip("所属分组：" + groupName(a.state.Peek().Groups, e.GroupID))
	}
	item.Children(func() {
		// Concentric color-coded icon badge preserving quick visual recognition from card mode
		ui.Box().Style(
			s.Width(36), s.Height(36), s.Radius(10), s.Shrink(0),
			s.Align(s.Center), s.Justify(s.Center), entryColor(e.Color, e.ID).fill, s.TextColor(white),
		).Children(func() { a.icon(e.Icon, 19) })
		// Primary name + command/workflow subtitle
		ui.Column().Style(flex, s.Gap(2)).Children(func() {
			ui.Row().Style(row, s.Gap(6)).Children(func() {
				ui.Text(e.Name).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(ink), s.NoWrap(true))
				if e.IsWorkflow() {
					wfMode := "串行"
					if e.WorkflowMode == launcher.WorkflowModeParallel {
						wfMode = "并行"
					}
					ui.Row().Style(row, s.Gap(3), s.Radius(7), s.Padding(1, 6), s.Background(wash), s.TextColor(muted)).Children(func() {
						glyph("Workflow", 11)
						ui.Text(fmt.Sprintf("%s %d步", wfMode, len(e.WorkflowSteps))).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.NoWrap(true))
					})
				}
				if e.Shortcut != "" {
					ui.Box().Tooltip("全局快捷键：" + e.Shortcut).Style(s.TextColor(muted)).Children(func() { glyph("Keyboard", 13) })
				}
				if e.AllowRemote {
					ui.Box().Tooltip("已允许远程执行").Style(s.TextColor(accent)).Children(func() { glyph("Network", 13) })
				}
			})
			if sub := entrySubtitle(e); sub != "" {
				ui.Text(sub).Style(s.FontSize(12), s.TextColor(muted), s.NoWrap(true))
			}
		})
		// Usage counter (honors global showUsage setting)
		ui.Show(a.showUsage, func() {
			ui.Text(fmt.Sprintf("使用 %d 次", e.ClickCount)).Style(small, s.PaddingX(4))
		})
		// Live execution status pill (clickable to open log)
		ui.Show(func() bool { return status.Get() != "" }, func() {
			ui.Row().Style(
				row, s.Shrink(0), s.Radius(10), s.Padding(3, 9), s.Background(wash),
				s.Cursor(s.CursorPointer),
			).Label("日志 " + e.Name).OnClick(func() { a.showLog(e.ID) }).Children(func() {
				ui.Text(func() string { return statusName(status.Get()) }).Style(
					s.FontSize(11), s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr { return s.TextColor(statusColor(status.Get())) }),
				)
			})
		})
		// Quick play / stop + more menu
		ui.Show(func() bool { return status.Get() == "running" }, func() {
			action("Square", "停止 "+e.Name).Style(s.TextColor(bad)).OnClick(func() { a.stop(e.ID) })
		}, func() {
			ui.Box().Style(
				s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center),
				s.TextColor(accent), s.Opacity(0), s.GroupHover(s.Opacity(1)),
			).Children(func() { glyph("Play", 14) })
		})
		action("Ellipsis", "管理入口 "+e.Name).Menu(func(m *ui.Menu) { a.entryMenu(m, e) })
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
	m.Item("复制入口").OnClick(func() { a.duplicateEntry(e) })
	if !e.IsWorkflow() {
		if !e.InlineScript {
			m.Item("在文件管理器中打开").OnClick(func() { a.report(a.service.RevealEntry(e.ID)) })
		} else if e.WorkingDirectory != "" {
			m.Item("打开工作目录").OnClick(func() { a.report(a.service.RevealEntry(e.ID)) })
		}
	}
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
