package desktop

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

func (a *app) backupPanel() {
	settingsSection("本地配置", func() {
		settingRow("Download", "导出配置", "保存分组、入口、图标、使用统计和显示设置。", func() {
			button("导出…").Style(s.MinWidth(78)).Disabled(a.backupBusy).OnClick(func() { a.pickBackup(true) })
		})
		settingDivider()
		settingRow("Upload", "导入配置", "合并同名分组，跳过重复入口并应用显示设置。", func() {
			button("导入…").Style(s.MinWidth(78)).Disabled(a.backupBusy).OnClick(func() { a.pickBackup(false) })
		})
	})
	settingsSection("备份说明", func() {
		ui.Column().Style(s.Gap(8), s.PaddingY(14)).Children(func() {
			for _, hint := range []string{"JSON 仅保存配置，不包含脚本文件。换电脑后请检查路径。", "不保存访问码、远程授权或系统设置。导入不会运行脚本。", "内联脚本、参数和环境变量均以明文保存，请妥善保管备份。"} {
				ui.Text(hint).Style(s.FontSize(13), s.TextColor(muted))
			}
		})
	})
}

func (a *app) pickBackup(export bool) {
	if a.backupBusy.Peek() {
		return
	}
	a.backupBusy.Set(true)
	filters := []mygo.FileFilter{{Name: "Script Launcher", Extensions: []string{"json"}}}
	c := a.ctx
	go func() {
		var err error
		var backup *launcher.Backup
		var path string
		if export {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.window, Title: "导出配置", DefaultPath: "ScriptLauncher-" + time.Now().Format("20060102-150405") + ".json", Filters: filters})
			if err == nil && path != "" {
				if filepath.Ext(path) == "" {
					path += ".json"
				}
				err = a.service.ExportBackup(path)
			}
		} else {
			var paths []string
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.window, Title: "导入配置", Filters: filters})
			if err == nil && len(paths) > 0 {
				backup, err = launcher.LoadBackup(paths[0])
			}
		}
		c.Post(func() {
			a.backupBusy.Set(false)
			if !a.report(err) {
				return
			}
			if backup != nil {
				a.pendingBackup.Set(backup)
			} else if path != "" {
				c.Toast("已导出 " + filepath.Base(path))
			}
		})
	}()
}

func (a *app) confirmImport(b *launcher.Backup, panel ui.Element) {
	panel.Style(sheet, s.Width(428), s.Gap(16))
	ui.Text("合并配置？").Style(title)
	ui.Text(fmt.Sprintf("备份包含 %d 个分组和 %d 个入口。将保留已有入口，跳过重复项，并应用备份中的显示设置。", len(b.Groups), len(b.Entries)))
	ui.Text("仅导入可信的备份。新入口默认禁止远程执行。").Style(s.TextColor(muted), s.FontSize(13))
	ui.Row().Style(row, s.Justify(s.End)).Children(func() {
		button("取消").Style(dialogButton).OnClick(func() { a.pendingBackup.Set(nil) })
		primary("Upload", "确认导入", func() {
			a.pendingBackup.Set(nil)
			a.backupBusy.Set(true)
			c := a.ctx
			go func() {
				added, err := a.service.MergeBackup(b)
				c.Post(func() {
					a.backupBusy.Set(false)
					if a.change(err) {
						a.applyDisplay(a.state.Peek().Settings)
						c.Toast(fmt.Sprintf("配置已合并，新增 %d 个入口", added))
					}
				})
			}()
		})
	})
}
