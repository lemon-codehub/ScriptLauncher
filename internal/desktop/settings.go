package desktop

import (
	"runtime"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

func (a *app) openSettings() {
	a.settingsOpen.Set(true)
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

func (a *app) settings(panel ui.Element) {
	panel.Label("应用设置").Style(sheet, s.Width(572), s.Height(430), s.Background(sheetFill), s.Padding(18, 20, 0), s.Gap(12))
	tab := ui.NewSignal(0)
	ui.Row().Style(row, s.Gap(20)).Children(func() {
		ui.Text("设置").Style(title)
		tabs := ui.TabsBase(tab)
		tabs.List.Label("设置分类").Style(flex, s.Height(38), s.Radius(19), s.Padding(3), s.Gap(2), s.Background(trackFill)).Children(func() {
			for _, item := range []struct{ name, icon string }{
				{"通用", "SlidersHorizontal"}, {"系统", "Monitor"}, {"配置备份", "Archive"}, {"关于", "Info"},
			} {
				tabs.Tab().Label(item.name).Style(row, flex, s.Justify(s.Center), s.Gap(6), s.Height(32), s.Radius(16),
					s.TextColor(muted), s.Hover(s.Background(glassEdge), s.TextColor(ink)),
					s.Checked(s.Background(glassActive), s.TextColor(accent), pillActiveShadow),
				).Children(func() {
					glyph(item.icon, 15)
					ui.Text(item.name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			}
		})
		closeButton("关闭设置", func() { a.settingsOpen.Set(false) })
	})
	ui.ScrollView().Style(flex, s.Padding(6, 0, 20)).Children(func() {
		ui.TabPanels(tab, a.appearanceSettings, a.systemPanel, a.backupPanel, a.aboutPanel).Style(s.Gap(18))
	})
}

func (a *app) appearanceSettings() {
	settingsSection("外观与布局", func() {
		settingRow("SunMoon", "外观模式", "", func() {
			button("").Label("切换外观").Style(s.Width(126), s.PaddingX(12), s.Gap(6)).Children(func() {
				ui.Text(func() string { return themeName(a.theme.Get()) }).Style(s.NoWrap(true))
				ui.Spacer()
				glyph("ChevronsUpDown", 13)
			}).Menu(func(m *ui.Menu) {
				for _, mode := range []string{"system", "light", "dark"} {
					m.Item(themeName(mode)).Checked(themeName(a.theme.Peek()) == themeName(mode)).OnClick(func() {
						if a.report(a.service.SetPreference("desktop.theme", mode)) {
							a.theme.Set(mode)
						}
					})
				}
			})
		})
		settingDivider()
		settingRow("LayoutGrid", "卡片尺寸", "", func() {
			lastSize := a.cardSize.Peek()
			segments(a.cardSize, "小", "中", "大").FillEqually().Style(s.Width(126)).Label("选择卡片尺寸").OnChange(func() {
				if !a.report(a.service.SetPreference("desktop.cardSize", cardSizes[a.cardSize.Peek()].key)) {
					a.cardSize.Set(lastSize)
				} else {
					lastSize = a.cardSize.Peek()
				}
			})
		})
		settingDivider()
		settingRow("ChartColumn", "显示使用次数", "关闭后仍会统计次数，可按使用频率排序。", func() {
			a.preferenceSwitch(a.showUsage, "显示卡片使用次数", "desktop.showUsage")
		})
		settingDivider()
		settingRow("PanelLeft", "显示侧栏入口数量", "", func() { a.preferenceSwitch(a.showCounts, "显示侧栏入口数量", "desktop.showCounts") })
	})
	a.remoteSettings()
}

func (a *app) preferenceSwitch(value *ui.Signal[bool], label, key string) {
	ui.Switch(value, "").Label(label).OnChange(func() {
		enabled := value.Peek()
		if !a.report(a.service.SetPreference(key, strconv.FormatBool(enabled))) {
			value.Set(!enabled)
		}
	})
}

func (a *app) remoteSettings() {
	settingsSection("远程访问", func() {
		settingRow("Network", "远程控制台", "管理 Tailscale、局域网和访问码。", func() {
			ui.Text(func() string {
				if a.online.Get() {
					return "已开启"
				}
				return "已关闭"
			}).Style(small, s.When(a.online, s.TextColor(good)))
			button("配置…").Style(s.MinWidth(78)).Label("配置远程控制台").OnClick(a.openRemote)
		})
	})
}

func settingsSection(label string, content func()) {
	ui.Column().Style(s.Gap(7)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.TextColor(ink), s.FontWeight(s.Semibold), s.PaddingX(5))
		ui.Column().Style(s.Background(groupFill), s.Radius(16), s.PaddingX(14), s.BorderWidth(1), s.BorderColor(glassEdge)).Children(content)
	})
}

func settingDivider() {
	ui.Divider().Style(s.MarginLeft(36), s.Background(separator))
}

func settingRow(icon, label, hint string, control func()) {
	ui.Row().Style(row, s.MinHeight(50), s.PaddingY(10), s.Gap(11)).Children(func() {
		ui.Box().Style(s.Width(25), s.Height(25), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
			s.Background(pair("#e7f1ff", "#304663")), s.TextColor(accent)).Children(func() { glyph(icon, 16) })
		ui.Column().Style(flex, s.Gap(4)).Children(func() {
			ui.Text(label).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(ink))
			if hint != "" {
				ui.Text(hint).Style(s.FontSize(12), s.TextColor(muted))
			}
		})
		control()
	})
}

func (a *app) systemPanel() {
	trayLabel := "菜单栏驻留"
	if runtime.GOOS == "windows" {
		trayLabel = "系统托盘驻留"
	}
	settingsSection("启动与后台运行", func() {
		settingRow("PanelTop", trayLabel, "关闭窗口后继续运行脚本和远程控制台。", func() {
			ui.Switch(a.resident, "").Label("后台驻留").OnChange(func() { a.setResident(true) })
		})
		settingDivider()
		settingRow("Power", "开机启动", "登录系统时启动，开启驻留后在后台启动。", func() {
			ui.Switch(a.login, "").Label("登录时启动").OnChange(a.changeLogin)
		})
	})
	settingsSection("快速唤起", func() {
		settingRow("Keyboard", "全局快捷键", "在其他应用中也能唤起主窗口。", func() {
			ui.ShortcutRecorder(a.shortcut).Placeholder("录制快捷键").Validate(a.validateMainShortcut).Label("全局快捷键").OnChange(func() { a.updateShortcut(true) })
		})
	})
	ui.Text("录制时按 Esc 取消，按 Delete 清除快捷键。").Style(small, s.MarginTop(-10), s.PaddingX(5))
	for _, problem := range []*ui.Signal[string]{a.trayError, a.keyError} {
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem).Style(s.FontSize(12), s.TextColor(bad), s.PaddingX(5)) })
	}
}

// Set by scripts/package-release.sh.
var version = "dev"

func (a *app) aboutPanel() {
	ui.Column().Style(s.Align(s.Center), s.Gap(6), s.PaddingY(12)).Children(func() {
		if logo := thumbnail(launcher.LogoPNG); logo != nil {
			ui.Image(logo).Label("Script Launcher 图标").Style(s.Width(80), s.Height(80))
		}
		ui.Text("Script Launcher").Style(title)
		platform := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[runtime.GOOS]
		ui.Text("版本 " + version + "   ·   " + platform + " " + runtime.GOARCH + "   ·   MIT").Style(small)
		ui.Text("一键运行本地脚本、程序和常用命令").Style(s.TextColor(muted), s.FontSize(13))
	})
	settingsSection("项目与更新", func() {
		const repo = "https://github.com/lemon-codehub/ScriptLauncher"
		settingRow("Github", "开源项目", "", func() {
			button("访问 GitHub ↗").Style(s.MinWidth(124)).OnClick(func() { a.report(mygo.Shell.OpenExternal(repo)) })
		})
		settingDivider()
		settingRow("Download", "版本更新", "", func() {
			button("查看最新版本 ↗").Style(s.MinWidth(124)).OnClick(func() { a.report(mygo.Shell.OpenExternal(repo + "/releases/latest")) })
		})
	})
}
