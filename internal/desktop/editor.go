package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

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
	msg := "确定删除入口「" + e.Name + "」？不会删除本地文件。"
	if refs, err := a.service.ReferencingWorkflows(e.ID); err == nil && len(refs) > 0 {
		names := make([]string, len(refs))
		for i, wf := range refs {
			names[i] = "「" + wf.Name + "」"
		}
		msg = fmt.Sprintf("确定删除入口「%s」？以下组合工作流引用了它（删除后将自动移除对应步骤）：%s。不会删除本地文件。", e.Name, strings.Join(names, "、"))
	}
	a.confirm.Set(&confirmation{msg, func() error { return a.service.DeleteEntry(e.ID) }})
}

func (a *app) confirmation(c *confirmation, panel ui.Element) {
	panel.Style(sheet, s.Width(380), s.Gap(18))
	ui.Text("确认删除").Style(title)
	ui.Text(c.message)
	ui.Row().Style(row, s.Justify(s.End)).Children(func() {
		button("取消").Style(dialogButton).OnClick(func() { a.confirm.Set(nil) })
		button("删除").Style(dialogButton, s.TextColor(bad)).OnClick(func() {
			if a.change(c.remove()) {
				a.confirm.Set(nil)
			}
		})
	})
}

func (a *app) createEntry() {
	id := a.resolveTargetGroupID()
	if id == 0 {
		return
	}
	a.createEntryInGroup(id)
}

func (a *app) createEntryInGroup(groupID int64) {
	if groupID == 0 {
		a.createEntry()
		return
	}
	a.editEntry.Set(&launcher.Entry{GroupID: groupID, Icon: "Terminal"})
}

func (a *app) resolveTargetGroupID() int64 {
	id := a.group.Peek()
	if id != 0 {
		return id
	}
	groups := a.state.Peek().Groups
	if len(groups) == 0 {
		if a.ctx != nil {
			a.ctx.Toast("请先新增一个分组")
		}
		a.editGroup.Set(&launcher.Group{Icon: "Folder"})
		return 0
	}
	return groups[0].ID
}

func (a *app) duplicateEntry(e launcher.Entry) {
	copied, err := a.service.DuplicateEntry(e.ID)
	if a.change(err) && a.ctx != nil {
		a.ctx.Toast("已复制入口「" + copied.Name + "」")
	}
}

func entryDraftFromFile(rawPath string, groupID int64) (launcher.Entry, bool) {
	cleaned := strings.TrimSpace(rawPath)
	if cleaned == "" {
		return launcher.Entry{}, false
	}
	absPath, err := filepath.Abs(cleaned)
	if err != nil {
		return launcher.Entry{}, false
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return launcher.Entry{}, false
	}
	ext := strings.ToLower(filepath.Ext(absPath))
	if info.IsDir() && ext != ".app" {
		return launcher.Entry{}, false
	}
	base := filepath.Base(absPath)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.TrimSpace(name) == "" {
		name = base
	}
	icon := "Terminal"
	switch ext {
	case ".py", ".js", ".mjs", ".cjs", ".ts", ".go", ".rb":
		icon = "FileCode"
	case ".app", ".exe":
		icon = "AppWindow"
	}
	cwd := ""
	if ext != ".app" {
		cwd = filepath.Dir(absPath)
	}
	return launcher.Entry{
		GroupID:          groupID,
		Name:             name,
		Icon:             icon,
		ScriptPath:       absPath,
		WorkingDirectory: cwd,
	}, true
}

func (a *app) handleDroppedFiles(files []string) {
	if len(files) == 0 {
		return
	}
	groupID := a.resolveTargetGroupID()
	if groupID == 0 {
		return
	}
	seen := map[string]bool{}
	var drafts []launcher.Entry
	for _, raw := range files {
		draft, ok := entryDraftFromFile(raw, groupID)
		if !ok || seen[draft.ScriptPath] {
			continue
		}
		seen[draft.ScriptPath] = true
		drafts = append(drafts, draft)
	}
	if len(drafts) == 0 {
		if a.ctx != nil {
			a.ctx.Toast("请拖入脚本文件、程序或 macOS App，不支持普通文件夹")
		}
		return
	}
	if len(drafts) == 1 {
		draft := drafts[0]
		a.editEntry.Set(&draft)
		return
	}
	created := 0
	for _, draft := range drafts {
		_, err := a.service.CreateEntry(launcher.EntryInput{
			GroupID:          draft.GroupID,
			Name:             draft.Name,
			Icon:             draft.Icon,
			ScriptPath:       draft.ScriptPath,
			WorkingDirectory: draft.WorkingDirectory,
		})
		if err != nil {
			a.report(err)
			break
		}
		created++
	}
	if created > 0 {
		a.refresh()
		if a.ctx != nil {
			a.ctx.Toast(fmt.Sprintf("已从拖入文件创建 %d 个入口", created))
		}
	}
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
		button("取消").Style(dialogButton).OnClick(cancel)
		ui.PrimaryButton("保存").Style(dialogButton, primaryShadow).OnClick(save)
	})
}

func (a *app) groupEditor(g *launcher.Group, panel ui.Element) {
	panel.Style(sheet, s.Width(396), s.Gap(17))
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
	panel.Style(sheet, s.Width(560), s.Gap(12))
	if e.ID == 0 {
		ui.Text("新增入口").Style(title)
	} else {
		ui.Text("编辑入口").Style(title)
	}
	name, icon := ui.NewSignal(e.Name), ui.NewSignal(e.Icon)
	path, cwd, args := ui.NewSignal(e.ScriptPath), ui.NewSignal(e.WorkingDirectory), ui.NewSignal(e.Arguments)
	envVars := ui.NewSignal(e.EnvVars)
	initialMode := 0
	if e.IsWorkflow() {
		initialMode = 2
	} else if e.InlineScript {
		initialMode = 1
	}
	mode := ui.NewSignal(initialMode)

	wfModeIndex := 0
	if e.WorkflowMode == launcher.WorkflowModeParallel {
		wfModeIndex = 1
	}
	wfMode := ui.NewSignal(wfModeIndex)
	continueOnErr := ui.NewSignal(len(e.WorkflowSteps) > 0 && e.WorkflowSteps[0].ContinueOnError)
	initialSteps := make([]int64, len(e.WorkflowSteps))
	for i, step := range e.WorkflowSteps {
		initialSteps[i] = step.EntryID
	}
	steps := ui.NewSignalFunc(initialSteps, nil)

	parsedShortcut, _ := ui.ParseKeyShortcut(e.Shortcut)
	hotkey := ui.NewSignal(parsedShortcut)
	terminal, remote := ui.NewSignal(e.ShowTerminal), ui.NewSignal(e.AllowRemote)
	group := ui.NewSignal(strconv.FormatInt(e.GroupID, 10))
	state := a.state.Peek()
	groups := state.Groups
	var ids []string
	for _, g := range groups {
		ids = append(ids, strconv.FormatInt(g.ID, 10))
	}

	// Build candidate step entries (exclude self)
	entryByID := map[int64]launcher.Entry{}
	var stepOptionIDs []string
	for _, item := range state.Entries {
		entryByID[item.ID] = item
		if e.ID != 0 && item.ID == e.ID {
			continue
		}
		stepOptionIDs = append(stepOptionIDs, strconv.FormatInt(item.ID, 10))
	}
	defaultPick := ""
	if len(stepOptionIDs) > 0 {
		defaultPick = stepOptionIDs[0]
	}
	selectedStep := ui.NewSignal(defaultPick)

	seed := e.ID
	if seed == 0 {
		seed = int64(len(state.Entries) + 1)
	}
	color := ui.NewSignal(entryColor(e.Color, seed).name)

	if e.ID == 0 {
		ui.Watch(mode.Get, func(next, prev int) {
			if next == 2 && (icon.Peek() == "" || icon.Peek() == "Terminal") {
				icon.Set("Workflow")
			} else if prev == 2 && next != 2 && icon.Peek() == "Workflow" {
				icon.Set("Terminal")
			}
		})
	}

	supported := func() bool {
		if mode.Get() == 2 {
			list := steps.Get()
			if len(list) == 0 {
				return false
			}
			wfSteps := make([]launcher.WorkflowStep, len(list))
			for i, sid := range list {
				wfSteps[i] = launcher.WorkflowStep{EntryID: sid}
			}
			return a.service.EntrySupportsRemote(launcher.Entry{
				ID:            e.ID,
				EntryKind:     launcher.EntryKindWorkflow,
				WorkflowSteps: wfSteps,
			})
		}
		return launcher.SupportsRemoteExecutionFor(path.Get(), terminal.Get(), mode.Get() == 1)
	}
	ui.Watch(supported, func(ok, _ bool) {
		if !ok {
			remote.Set(false)
		}
	})

	// Leave the title and actions visible while the form scrolls. Keep the
	// scrollbar in the dialog inset, clear of the fields and their focus rings.
	window := a.ctx.Size()
	ui.ScrollView().Style(
		s.MaxHeight(func() float32 { return min(620, window.Get().Height-184) }),
		s.Gap(9), s.Padding(3, 12, 3, 3), s.Margin(0, -12, 0, -3),
	).Children(func() {
		a.nameRow(name, icon, "入口名称", color)
		palette(color)
		segments(mode, "脚本文件 / 命令", "内联脚本片段", "组合工作流").FillEqually().Label("入口类型")

		ui.Show(func() bool { return mode.Get() == 2 }, func() {
			ui.Column().Style(s.Gap(9)).Children(func() {
				ui.Row().Style(row).Children(func() {
					ui.Text("执行模式").Style(s.Width(70), s.FontWeight(500), s.NoWrap(true))
					segments(wfMode, "串行执行（依次）", "并行执行（同时）").FillEqually().Label("工作流模式").Style(flex)
				})
				ui.Checkbox(continueOnErr, "某一步失败时继续执行后续步骤")
				ui.Text("工作流步骤").Style(s.FontWeight(s.Semibold))
				ui.Dynamic(func() {
					currentSteps := steps.Get()
					if len(currentSteps) == 0 {
						ui.Text("还没有步骤，请在下方选择已有入口并点击「添加步骤」。").Style(small)
						return
					}
					ui.Column().Style(s.Gap(6)).Children(func() {
						for idx, sid := range currentSteps {
							i := idx
							stepEntry, ok := entryByID[sid]
							stepLabel := fmt.Sprintf("#%d（已删除）", sid)
							if ok {
								stepLabel = stepEntry.Name
								if gName := groupName(groups, stepEntry.GroupID); gName != "" {
									stepLabel += " · " + gName
								}
							}
							ui.Row().Style(row, s.Background(rail), s.Radius(14), s.Padding(5, 8), s.Gap(6)).Children(func() {
								ui.Text(fmt.Sprintf("%d.", i+1)).Style(small, s.FontWeight(s.Bold), s.Width(20))
								ui.Text(stepLabel).Style(flex, s.FontSize(13), s.NoWrap(true))
								if i > 0 {
									action("ArrowUp", fmt.Sprintf("上移步骤 %d", i+1)).OnClick(func() {
										next := append([]int64{}, steps.Peek()...)
										next[i-1], next[i] = next[i], next[i-1]
										steps.Set(next)
									})
								}
								if i < len(currentSteps)-1 {
									action("ArrowDown", fmt.Sprintf("下移步骤 %d", i+1)).OnClick(func() {
										next := append([]int64{}, steps.Peek()...)
										next[i+1], next[i] = next[i], next[i+1]
										steps.Set(next)
									})
								}
								action("X", fmt.Sprintf("移除步骤 %d", i+1)).OnClick(func() {
									next := append([]int64{}, steps.Peek()...)
									next = append(next[:i], next[i+1:]...)
									steps.Set(next)
								})
							})
						}
					})
				})
				if len(stepOptionIDs) == 0 {
					ui.Text("暂无可选入口，请先创建一个普通脚本入口后再编排工作流。").Style(small)
				} else {
					ui.Row().Style(row).Children(func() {
						ui.SelectNamed(selectedStep, stepOptionIDs, func(key string) string {
							id, _ := strconv.ParseInt(key, 10, 64)
							item := entryByID[id]
							prefix := ""
							if item.IsWorkflow() {
								prefix = "[工作流] "
							}
							if gName := groupName(groups, item.GroupID); gName != "" {
								return prefix + item.Name + " · " + gName
							}
							return prefix + item.Name
						}).Label("选择步骤入口").Style(flex)
						button("添加步骤").OnClick(func() {
							id, err := strconv.ParseInt(selectedStep.Peek(), 10, 64)
							if err != nil || id <= 0 {
								return
							}
							next := append([]int64{}, steps.Peek()...)
							next = append(next, id)
							steps.Set(next)
						})
					})
				}
			})
		}, func() {
			ui.Column().Style(s.Gap(11)).Children(func() {
				ui.Show(func() bool { return mode.Get() == 0 }, func() {
					a.field("脚本路径或命令", "选择脚本文件，或输入可执行命令", path, true)
				}, func() {
					ui.Column().Style(s.Gap(6)).Children(func() {
						ui.Text("内联脚本内容").Style(s.FontWeight(s.Semibold))
						ui.TextArea(path).Lines(3, 5).Placeholder("输入多行 Shell 命令，支持管道 |、重定向 > 与 &&（支持 #! shebang）").Label("输入脚本内容").Style(s.Radius(10), s.Font("monospace"), s.FontSize(12), s.MinHeight(76), s.MaxHeight(124))
					})
				})
				a.field("工作目录", "可选 · 默认使用脚本所在目录", cwd, true)
				a.field("启动参数", "可选 · 例如 build --mode production", args, false)
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Text("自定义环境变量").Style(s.FontWeight(s.Semibold))
					ui.TextArea(envVars).Lines(2, 4).Placeholder("可选 · 每行 KEY=VALUE，例如 NODE_ENV=production").Label("输入环境变量").Style(s.Radius(10), s.Font("monospace"), s.FontSize(12), s.MinHeight(54), s.MaxHeight(92))
				})
			})
		})

		ui.Row().Style(row).Children(func() {
			ui.Text("所属分组").Style(s.Width(70), s.FontWeight(500), s.NoWrap(true))
			ui.SelectNamed(group, ids, func(key string) string { id, _ := strconv.ParseInt(key, 10, 64); return groupName(groups, id) }).Label("所属分组").Style(flex)
		})
		ui.Row().Style(row).Children(func() {
			ui.Text("全局快捷键").Style(s.Width(70), s.FontWeight(500), s.NoWrap(true))
			ui.ShortcutRecorder(hotkey).Placeholder("可选 · 录制运行快捷键").Validate(a.validateEntryShortcut(e.ID)).Label("入口全局快捷键").Style(flex)
		})
		ui.Text("在任意应用中按快捷键即可运行。录制时按 Esc 取消，按 Delete 清除。").Style(small)
		ui.Row().Style(row, s.Gap(24)).Children(func() {
			ui.Show(func() bool { return mode.Get() != 2 }, func() {
				ui.Checkbox(terminal, "显示系统终端")
			})
			ui.Checkbox(remote, "允许远程执行").Disabled(func() bool { return !supported() })
		})
		ui.Text("远程控制台仅能运行已授权的入口，不支持系统终端和 macOS App。").Style(small)
	})
	cancel := func() { a.editEntry.Set(nil) }
	footer(cancel, func() {
		id, _ := strconv.ParseInt(group.Peek(), 10, 64)
		input := launcher.EntryInput{
			Color:       color.Peek(),
			Name:        name.Peek(),
			Icon:        icon.Peek(),
			GroupID:     id,
			Shortcut:    hotkey.Peek().Accelerator(),
			AllowRemote: remote.Peek(),
		}
		if mode.Peek() == 2 {
			input.EntryKind = launcher.EntryKindWorkflow
			if wfMode.Peek() == 1 {
				input.WorkflowMode = launcher.WorkflowModeParallel
			} else {
				input.WorkflowMode = launcher.WorkflowModeSequential
			}
			cont := continueOnErr.Peek()
			for _, sid := range steps.Peek() {
				input.WorkflowSteps = append(input.WorkflowSteps, launcher.WorkflowStep{
					EntryID:         sid,
					ContinueOnError: cont,
				})
			}
		} else {
			input.EntryKind = launcher.EntryKindCommand
			input.ScriptPath = path.Peek()
			input.InlineScript = mode.Peek() == 1
			input.WorkingDirectory = cwd.Peek()
			input.Arguments = args.Peek()
			input.EnvVars = envVars.Peek()
			input.ShowTerminal = terminal.Peek()
		}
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
