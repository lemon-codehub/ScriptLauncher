package desktop

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

type confirmation struct {
	message string
	remove  func() error
}

func (a *app) deleteGroup(g launcher.Group) {
	count := 0
	for _, e := range a.state.Peek().Entries {
		if e.GroupID == g.ID {
			count++
		}
	}
	a.confirm.Set(&confirmation{fmt.Sprintf("确定删除分组「%s」和其中的 %d 个入口？不会删除本地文件。", g.Name, count), func() error { return a.service.DeleteGroup(g.ID) }})
}

func (a *app) deleteEntry(e launcher.Entry) {
	a.confirm.Set(&confirmation{"确定删除入口「" + e.Name + "」？不会删除本地文件。", func() error { return a.service.DeleteEntry(e.ID) }})
}

func (a *app) confirmation(c *confirmation, panel ui.Element) {
	panel.Style(s.Width(380), s.Gap(18))
	ui.Text("确认删除").Style(title)
	ui.Text(c.message)
	ui.Row().Style(row, s.Justify(s.End)).Children(func() {
		ui.Button("取消").OnClick(func() { a.confirm.Set(nil) })
		ui.Button("删除").Style(s.TextColor(bad)).OnClick(func() {
			if a.change(c.remove()) {
				a.confirm.Set(nil)
			}
		})
	})
}

func (a *app) createEntry() {
	id := a.group.Peek()
	if id == 0 {
		groups := a.state.Peek().Groups
		if len(groups) == 0 {
			a.ctx.Toast("请先新增一个分组")
			a.editGroup.Set(&launcher.Group{Icon: "Folder"})
			return
		}
		id = groups[0].ID
	}
	a.editEntry.Set(&launcher.Entry{GroupID: id, Icon: "Terminal"})
}

func (a *app) pick(title string, directory, icon bool, selected func(string)) {
	options := mygo.OpenDialogOptions{Title: title, Directory: directory, Parent: a.window}
	if icon {
		options.Filters = []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp"}}}
	}
	c := a.ctx
	go func() {
		paths, err := mygo.Dialog.Open(options)
		path := ""
		if err == nil && len(paths) > 0 {
			path = paths[0]
			if icon {
				path, err = launcher.EncodeIconDataURL(path)
			}
		}
		c.Post(func() {
			if a.report(err) && path != "" {
				selected(path)
			}
		})
	}()
}

func (a *app) nameRow(name, icon *ui.Signal[string], label string, color *ui.Signal[string]) {
	ui.Row().Style(row).Children(func() {
		a.iconSelector(icon, color)
		input := ui.TextInput(name).Placeholder(label).Label(label).Style(flex, s.Height(38))
		input.Focus()
	})
}

func footer(cancel, save func()) {
	ui.Row().Style(row, s.Justify(s.End), s.Padding(6, 0, 0)).Children(func() {
		ui.Button("取消").OnClick(cancel)
		ui.PrimaryButton("保存").OnClick(save)
	})
}

func (a *app) groupEditor(g *launcher.Group, panel ui.Element) {
	panel.Style(s.Width(396), s.Gap(17))
	if g.ID == 0 {
		ui.Text("新增分组").Style(title)
	} else {
		ui.Text("编辑分组").Style(title)
	}
	name, icon := ui.NewSignal(g.Name), ui.NewSignal(g.Icon)
	a.nameRow(name, icon, "分组名称", nil)
	cancel := func() { a.editGroup.Set(nil) }
	footer(cancel, func() {
		input := launcher.GroupInput{Name: name.Peek(), Icon: icon.Peek()}
		var saved launcher.Group
		var err error
		if g.ID == 0 {
			saved, err = a.service.CreateGroup(input)
		} else {
			saved, err = a.service.UpdateGroup(g.ID, input)
		}
		if a.change(err) {
			cancel()
			a.group.Set(saved.ID)
			a.search.Set("")
		}
	})
}

func (a *app) field(label, placeholder string, value *ui.Signal[string], browse bool) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontWeight(s.Semibold))
		ui.Row().Style(row).Children(func() {
			ui.TextInput(value).Placeholder(placeholder).Label("输入"+label).Style(flex, s.Height(34))
			if browse {
				action("FolderOpen", "选择"+label).OnClick(func() { a.pick("选择"+label, label == "工作目录", false, func(path string) { value.Set(path) }) })
			}
		})
	})
}

func (a *app) entryEditor(e *launcher.Entry, panel ui.Element) {
	panel.Style(s.Width(536), s.Gap(12), s.Radius(18))
	if e.ID == 0 {
		ui.Text("新增入口").Style(title)
	} else {
		ui.Text("编辑入口").Style(title)
	}
	name, icon := ui.NewSignal(e.Name), ui.NewSignal(e.Icon)
	path, cwd, args := ui.NewSignal(e.ScriptPath), ui.NewSignal(e.WorkingDirectory), ui.NewSignal(e.Arguments)
	terminal, remote := ui.NewSignal(e.ShowTerminal), ui.NewSignal(e.AllowRemote)
	group := ui.NewSignal(strconv.FormatInt(e.GroupID, 10))
	groups := a.state.Peek().Groups
	var ids []string
	for _, g := range groups {
		ids = append(ids, strconv.FormatInt(g.ID, 10))
	}
	seed := e.ID
	if seed == 0 {
		seed = int64(len(a.state.Peek().Entries) + 1)
	}
	color := ui.NewSignal(entryColor(e.Color, seed).name)
	a.nameRow(name, icon, "入口名称", color)
	palette(color)
	a.field("脚本路径或命令", "选择脚本文件，或输入可执行命令", path, true)
	a.field("工作目录", "可选 · 默认使用脚本所在目录", cwd, true)
	a.field("启动参数", "可选 · 例如 build --mode production", args, false)
	ui.Row().Style(row).Children(func() {
		ui.Text("所属分组")
		ui.SelectNamed(group, ids, func(key string) string { id, _ := strconv.ParseInt(key, 10, 64); return groupName(groups, id) }).Label("所属分组").Style(flex)
	})
	supported := func() bool { return launcher.SupportsRemoteExecution(path.Get(), terminal.Get()) }
	ui.Watch(supported, func(ok, _ bool) {
		if !ok {
			remote.Set(false)
		}
	})
	ui.Row().Style(row, s.Gap(24)).Children(func() {
		ui.Checkbox(terminal, "显示系统终端")
		ui.Checkbox(remote, "允许远程执行").Disabled(func() bool { return !supported() })
	})
	ui.Text("远程控制台仅能运行已授权的入口，不支持系统终端和 macOS App。").Style(small)
	cancel := func() { a.editEntry.Set(nil) }
	footer(cancel, func() {
		id, _ := strconv.ParseInt(group.Peek(), 10, 64)
		input := launcher.EntryInput{Color: color.Peek(), Name: name.Peek(), Icon: icon.Peek(), GroupID: id, ScriptPath: path.Peek(), WorkingDirectory: cwd.Peek(), Arguments: args.Peek(), ShowTerminal: terminal.Peek(), AllowRemote: remote.Peek()}
		var err error
		if e.ID == 0 {
			_, err = a.service.CreateEntry(input)
		} else {
			_, err = a.service.UpdateEntry(e.ID, input)
		}
		if a.change(err) {
			cancel()
			if a.group.Peek() != 0 {
				a.group.Set(id)
			}
			a.search.Set("")
		}
	})
}
