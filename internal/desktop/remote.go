package desktop

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
	"scriptlauncher/internal/qrcode"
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

func formatRemoteEndpointCopy(ep launcher.RemoteEndpoint, includeQuickLink bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Script Launcher 远程控制台（%s）\n", networkLabel(ep.Network))
	fmt.Fprintf(&b, "访问地址：%s\n", ep.URL)
	fmt.Fprintf(&b, "访问码：%s", ep.AccessCode)
	if includeQuickLink && ep.AccessCode != "" {
		fmt.Fprintf(&b, "\n快捷链接：%s/#code=%s", ep.URL, ep.AccessCode)
	}
	return b.String()
}

func formatAllRemoteEndpointsCopy(endpoints []launcher.RemoteEndpoint, includeQuickLink bool) string {
	parts := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		parts = append(parts, formatRemoteEndpointCopy(ep, includeQuickLink))
	}
	return strings.Join(parts, "\n\n")
}

func (a *app) qrBitmap(content string) *ui.Bitmap {
	if bmp, ok := a.qrCache[content]; ok {
		return bmp
	}
	matrix, err := qrcode.Encode(content)
	if err != nil {
		return nil
	}
	bmp := ui.NewBitmap(matrix.Image(180))
	if len(a.qrCache) >= 16 {
		clear(a.qrCache)
	}
	a.qrCache[content] = bmp
	return bmp
}

func (a *app) remoteEditor(state *launcher.RemoteConsoleState, panel ui.Element) {
	// QR payloads can contain an access code. Don't retain them across dialogs.
	ui.OnCleanup(func() { clear(a.qrCache) })
	panel.Style(sheet, s.Width(568), s.Gap(14))
	ui.Row().Style(row).Children(func() {
		ui.Text("远程控制台").Style(title)
		ui.Spacer()
		closeButton("关闭面板", func() { a.remote.Set(nil) })
	})
	ui.Text("只允许已勾选「允许远程执行」的入口。HTTP 明文传输，请仅在可信网络使用，不要分享访问码。").Style(s.TextColor(muted))
	if len(state.Endpoints) > 0 {
		includeCode := ui.NewSignal(true)
		ui.Checkbox(includeCode, "二维码包含访问码（手机扫码自动填入，支持添加到主屏幕 PWA）")
		ui.ScrollView().Style(s.MaxHeight(340), s.Gap(12)).Children(func() {
			for _, ep := range state.Endpoints {
				endpoint := ep
				ui.Row().Style(row, s.Gap(14), s.Background(canvas), s.Padding(12), s.Radius(18), s.Align(s.Center)).Children(func() {
					ui.Dynamic(func() {
						payload := endpoint.URL
						if includeCode.Get() {
							payload = endpoint.URL + "/#code=" + endpoint.AccessCode
						}
						if bmp := a.qrBitmap(payload); bmp != nil {
							ui.Box().Style(s.Background(s.Hex("#ffffff")), s.Padding(6), s.Radius(8), s.Shrink(0)).Label("远程连接二维码 " + networkLabel(endpoint.Network)).Children(func() {
								ui.Image(bmp).Style(s.Width(124), s.Height(124))
							})
						}
					})
					ui.Column().Style(flex, s.Gap(7)).Children(func() {
						ui.Row().Style(row, s.Gap(8)).Children(func() {
							ui.Text(networkLabel(endpoint.Network)+" · "+map[string]string{"random": "随机访问码", "fixed": "固定访问码"}[state.AccessCodeMode]).Style(flex, s.FontWeight(s.Bold), s.NoWrap(true))
							button("").Label("复制全部信息 "+networkLabel(endpoint.Network)).Tooltip("一起复制访问地址、访问码和快捷链接").Style(
								s.Height(26), s.Radius(13), s.Gap(4), s.PaddingX(9), s.FontSize(12),
							).OnClick(func() {
								a.ctx.WriteClipboard(formatRemoteEndpointCopy(endpoint, includeCode.Peek()))
								a.ctx.Toast("已复制全部连接信息")
							}).Children(func() {
								glyph("Copy", 13)
								ui.Text("一起复制").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true))
							})
						})
						for _, pairItem := range []struct{ label, value string }{
							{"复制访问地址", endpoint.URL},
							{"复制访问码", endpoint.AccessCode},
						} {
							item := pairItem
							ui.Row().Style(row).Children(func() {
								ui.Text(item.value).Selectable().Style(flex)
								action("Copy", item.label).OnClick(func() { a.ctx.WriteClipboard(item.value); a.ctx.Toast("已" + item.label) })
							})
						}
						ui.Text("可从手机浏览器的分享菜单添加到主屏幕。").Style(small)
					})
				})
			}
		})
		ui.Row().Style(row, s.Gap(10)).Children(func() {
			button("停止远程控制台").Style(s.TextColor(bad)).OnClick(func() { a.service.StopRemoteConsole(); a.online.Set(false); a.openRemote() })
			ui.Spacer()
			if len(state.Endpoints) > 1 {
				button("").Label("复制全部网络信息").Tooltip("一次复制所有已开启网络的连接信息").Style(
					s.Gap(5), s.PaddingX(11),
				).OnClick(func() {
					a.ctx.WriteClipboard(formatAllRemoteEndpointsCopy(state.Endpoints, includeCode.Peek()))
					a.ctx.Toast("已复制全部网络连接信息")
				}).Children(func() {
					glyph("Copy", 14)
					ui.Text("复制全部网络信息").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true))
				})
			}
		})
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
		button("刷新地址").Style(dialogButton).OnClick(a.openRemote)
		ui.PrimaryButton("开启远程控制台").Style(dialogButton, primaryShadow).OnClick(func() {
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
