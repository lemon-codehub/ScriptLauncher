package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
	"strconv"
)

func (a *app) openRemote() {
	state, err := a.service.GetRemoteConsoleState()
	if a.report(err) {
		a.online.Set(len(state.Endpoints) > 0)
		a.remote.Set(&state)
	}
}

func networkLabel(key string) string {
	if key == "tailscale" {
		return "Tailscale"
	}
	return "局域网"
}

func (a *app) remoteEditor(state *launcher.RemoteConsoleState, panel ui.Element) {
	panel.Style(s.Width(520), s.Gap(15))
	ui.Row().Style(row).Children(func() {
		ui.Text("远程控制台").Style(title)
		ui.Spacer()
		action("X", "关闭面板").OnClick(func() { a.remote.Set(nil) })
	})
	ui.Text("只允许已勾选「允许远程执行」的入口。HTTP 明文传输，请仅在可信网络使用，不要分享访问码。").Style(s.TextColor(muted))
	if len(state.Endpoints) > 0 {
		for _, ep := range state.Endpoints {
			ui.Column().Style(s.Gap(7), s.Background(canvas), s.Padding(13), s.Radius(10)).Children(func() {
				ui.Text(networkLabel(ep.Network) + " · " + map[string]string{"random": "随机访问码", "fixed": "固定访问码"}[state.AccessCodeMode]).Style(s.FontWeight(s.Bold))
				for _, value := range []string{ep.URL, ep.AccessCode} {
					ui.Row().Style(row).Children(func() {
						ui.Text(value).Selectable().Style(flex)
						action("Copy", "复制").OnClick(func() { a.ctx.WriteClipboard(value); a.ctx.Toast("已复制") })
					})
				}
			})
		}
		ui.Button("停止远程控制台").Style(s.TextColor(bad)).OnClick(func() { a.service.StopRemoteConsole(); a.online.Set(false); a.openRemote() })
		return
	}
	selections := map[string]*ui.Signal[bool]{}
	if len(state.Addresses) == 0 {
		ui.Text("未检测到可用的 Tailscale 或局域网地址。")
	}
	ui.ScrollView().Style(s.MaxHeight(170), s.Gap(12)).Children(func() {
		for _, addr := range state.Addresses {
			selected := ui.NewSignal(false)
			selections[addr.IP] = selected
			ui.Checkbox(selected, networkLabel(addr.Network)+"    "+addr.IP+"    "+addr.Interface)
		}
	})
	port := ui.NewSignal("8787")
	mode := ui.NewSignal(state.AccessCodeMode)
	ui.Row().Style(row).Children(func() {
		ui.Text("端口")
		ui.TextInput(port).Label("端口").Style(s.Width(90))
		ui.Spacer()
		ui.Text("访问码")
		ui.SelectNamed(mode, []string{"fixed", "random"}, func(v string) string {
			if v == "random" {
				return "每次随机"
			}
			return "固定"
		}).Label("访问码模式")
	})
	ui.Text("每种网络最多选择一个地址，退出应用后自动关闭。").Style(small)
	ui.Row().Style(row, s.Justify(s.End)).Children(func() {
		ui.Button("刷新地址").OnClick(a.openRemote)
		ui.PrimaryButton("开启远程控制台").OnClick(func() {
			var ips []string
			for _, addr := range state.Addresses {
				if selections[addr.IP].Peek() {
					ips = append(ips, addr.IP)
				}
			}
			p, _ := strconv.Atoi(port.Peek())
			if !a.report(a.service.SetRemoteAccessCodeMode(mode.Peek())) {
				return
			}
			endpoints, err := a.service.StartRemoteConsole(ips, p)
			if a.report(err) {
				next := *state
				next.Endpoints = endpoints
				next.AccessCodeMode = mode.Peek()
				a.online.Set(true)
				a.remote.Set(&next)
			}
		})
	})
}
