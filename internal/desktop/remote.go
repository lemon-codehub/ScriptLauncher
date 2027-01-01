package desktop

import (
	"context"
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

func endpointLabel(ep launcher.RemoteEndpoint) string {
	if strings.HasPrefix(ep.URL, "https://") {
		return networkLabel(ep.Network) + " HTTPS"
	}
	if ep.Network == "tailscale" {
		return "Tailscale HTTP"
	}
	return networkLabel(ep.Network)
}

func formatRemoteEndpointCopy(ep launcher.RemoteEndpoint, includeQuickLink bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Script Launcher 远程控制台（%s）\n", endpointLabel(ep))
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
		button("已授权设备").Style(dialogButton).OnClick(func() { a.devicesOpen.Set(true) })
		closeButton("关闭面板", func() { a.remote.Set(nil) })
	})
	ui.Text("只允许已勾选「允许远程执行」的入口。请仅在可信网络使用 HTTP，不要分享访问码。").Style(s.TextColor(muted))
	if len(state.Endpoints) > 0 {
		includeCode := ui.NewSignal(true)
		ui.Checkbox(includeCode, "二维码包含访问码（手机扫码自动连接）")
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
							ui.Box().Style(s.Background(s.Hex("#ffffff")), s.Padding(6), s.Radius(8), s.Shrink(0)).Label("远程连接二维码 " + endpointLabel(endpoint)).Children(func() {
								ui.Image(bmp).Style(s.Width(124), s.Height(124))
							})
						}
					})
					ui.Column().Style(flex, s.Gap(7)).Children(func() {
						ui.Row().Style(row, s.Gap(8)).Children(func() {
							ui.Text(endpointLabel(endpoint)+" · "+map[string]string{"random": "随机访问码", "fixed": "固定访问码"}[state.AccessCodeMode]).Style(flex, s.FontWeight(s.Bold), s.NoWrap(true))
							button("").Label("复制全部信息 "+endpointLabel(endpoint)).Tooltip("一起复制访问地址、访问码和快捷链接").Style(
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
						if strings.HasPrefix(endpoint.URL, "https://") {
							ui.Text("推荐用于手机，支持安装 PWA。").Style(small)
						} else {
							ui.Text("HTTP 可记住设备，完整 PWA 需要 HTTPS。").Style(small)
						}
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
	confirmReset := ui.NewSignal(false)
	selections := map[string]*ui.Signal[bool]{}
	useHTTP, useHTTPS := ui.NewSignal(false), ui.NewSignal(true)
	busy := ui.NewSignal(false)
	httpPort, httpsPort := ui.NewSignal("8787"), ui.NewSignal("8788")
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	selectedIP := func(network string) string {
		for _, addr := range state.Addresses {
			if addr.Network == network && selections[addr.IP].Get() {
				return addr.IP
			}
		}
		return ""
	}
	hasTS := func() bool { return selectedIP("tailscale") != "" }
	hasHTTP := func() bool { return selectedIP("lan") != "" || hasTS() && useHTTP.Get() }
	if len(state.Addresses) == 0 {
		ui.Text("未检测到可用的 Tailscale 或局域网地址。")
	}
	ui.ScrollView().Style(s.MaxHeight(128), s.Gap(10)).Children(func() {
		for _, addr := range state.Addresses {
			selected := ui.NewSignal(false)
			selections[addr.IP] = selected
			ui.Checkbox(selected, networkLabel(addr.Network)+"    "+addr.IP+"    "+addr.Interface).Disabled(busy)
		}
	})
	ui.Show(hasTS, func() {
		ui.Row().Style(row, s.Gap(18)).Children(func() {
			ui.Checkbox(useHTTPS, "Tailscale HTTPS").Disabled(busy)
			ui.Checkbox(useHTTP, "Tailscale HTTP").Disabled(busy)
		})
		ui.Show(useHTTPS.Get, func() {
			ui.Text("需要 Tailscale CLI。签发证书会在公开日志中记录设备域名。").Style(small)
		})
	})
	ui.Show(busy.Get, func() { ui.Text("正在获取 Tailscale 证书，关闭面板可取消…").Style(small) })
	mode := ui.NewSignal(state.AccessCodeMode)
	ui.Row().Style(row).Children(func() {
		ui.Show(func() bool { return hasTS() && useHTTPS.Get() }, func() {
			ui.Text("HTTPS")
			ui.TextInput(httpsPort).Label("HTTPS 端口").Style(s.Width(72)).Disabled(busy)
		})
		ui.Show(hasHTTP, func() {
			ui.Text("HTTP")
			ui.TextInput(httpPort).Label("HTTP 端口").Style(s.Width(72)).Disabled(busy)
		})
		ui.Spacer()
		ui.Text("访问码")
		ui.SelectNamed(mode, []string{"fixed", "random"}, func(v string) string {
			if v == "random" {
				return "每次随机"
			}
			return "固定"
		}).Label("访问码模式").Disabled(busy)
	})
	ui.Show(confirmReset.Get, func() {
		ui.Text("重置后，所有网络的旧访问码、二维码和已记住的设备都将失效。").Style(s.TextColor(bad))
	}, func() {
		ui.Text("每种网络最多选一个地址。局域网使用 HTTP，退出应用后自动关闭。").Style(small)
	})
	ui.Show(confirmReset.Get, func() {
		ui.Row().Style(row, s.Justify(s.End)).Children(func() {
			button("取消").Style(dialogButton).OnClick(func() { confirmReset.Set(false) })
			button("确认重置").Style(dialogButton, s.TextColor(bad)).OnClick(func() {
				if a.report(a.service.ResetRemoteAccess()) {
					confirmReset.Set(false)
					a.ctx.Toast("访问码和设备授权已重置")
				}
			})
		})
	}, func() {
		ui.Row().Style(row, s.Justify(s.End)).Children(func() {
			button("重置访问码…").Style(dialogButton).Disabled(busy).OnClick(func() { confirmReset.Set(true) })
			ui.Spacer()
			button("刷新地址").Style(dialogButton).Disabled(busy).OnClick(a.openRemote)
			ui.PrimaryButton("开启远程控制台").Style(dialogButton, primaryShadow).Disabled(busy).OnClick(func() {
				var cfg launcher.RemoteConsoleConfig
				cfg.HTTPPort, _ = strconv.Atoi(strings.TrimSpace(httpPort.Peek()))
				cfg.HTTPSPort, _ = strconv.Atoi(strings.TrimSpace(httpsPort.Peek()))
				seen := map[string]bool{}
				for _, addr := range state.Addresses {
					if !selections[addr.IP].Peek() {
						continue
					}
					if seen[addr.Network] {
						a.ctx.Toast("每种网络最多选择一个地址")
						return
					}
					seen[addr.Network] = true
					if addr.Network == "tailscale" {
						if !useHTTP.Peek() && !useHTTPS.Peek() {
							a.ctx.Toast("请至少选择一种 Tailscale 访问协议")
							return
						}
						if useHTTPS.Peek() {
							cfg.HTTPSAddress = addr.IP
						}
						if !useHTTP.Peek() {
							continue
						}
					}
					cfg.HTTPAddresses = append(cfg.HTTPAddresses, addr.IP)
				}
				if !a.report(cfg.Validate()) {
					return
				}
				codeMode := mode.Peek()
				start := func(tls *launcher.TailscaleHTTPS) {
					if !a.report(a.service.SetRemoteAccessCodeMode(codeMode)) {
						return
					}
					endpoints, err := a.service.StartRemoteConsoleWithPorts(cfg, tls)
					if a.report(err) {
						next := *state
						next.Endpoints = endpoints
						next.AccessCodeMode = codeMode
						a.online.Set(true)
						a.remote.Set(&next)
					}
				}
				if cfg.HTTPSAddress == "" {
					start(nil)
					return
				}
				busy.Set(true)
				c := a.ctx
				go func() {
					cert, err := launcher.PrepareTailscaleHTTPS(ctx, cfg.HTTPSAddress)
					c.Post(func() {
						if ctx.Err() != nil || a.remote.Peek() != state {
							return
						}
						busy.Set(false)
						if a.report(err) {
							start(cert)
						}
					})
				}()
			})
		})
	})
}

func (a *app) devicePanel(panel ui.Element) {
	panel.Style(sheet, s.Width(536), s.Gap(12))
	devices := ui.NewSignalFunc([]launcher.RemoteDevice(nil), nil)
	refresh := func() {
		list, err := a.service.RemoteDevices()
		if a.report(err) {
			devices.Set(list)
		}
	}
	refresh()
	ui.Row().Style(row).Children(func() {
		ui.Text("已授权设备").Style(title)
		ui.Spacer()
		button("刷新").Label("刷新设备列表").Style(dialogButton).OnClick(refresh)
		closeButton("关闭设备列表", func() { a.devicesOpen.Set(false) })
	})
	ui.Text("每条记录对应一个浏览器或主屏幕应用。撤销后需重新输入访问码，已启动的任务会继续运行。").Style(small)
	ui.ScrollView().Style(s.MaxHeight(340), s.Gap(10)).Children(func() {
		ui.Dynamic(func() {
			list := devices.Get()
			if len(list) == 0 {
				ui.Text("暂无已授权设备").Style(s.PaddingY(16), s.TextColor(muted))
				return
			}
			for _, d := range list {
				ui.Column().Style(s.Gap(5), s.Background(canvas), s.Padding(12), s.Radius(16)).Children(func() {
					confirm := ui.NewSignal(false)
					ui.Row().Style(row).Children(func() {
						ui.Text(d.Client).Style(s.FontWeight(s.Semibold))
						ui.Spacer()
						ui.Show(confirm.Get, func() {
							button("取消").Style(dialogButton).OnClick(func() { confirm.Set(false) })
							button("确认撤销").Style(dialogButton, s.TextColor(bad)).OnClick(func() {
								if a.report(a.service.RevokeRemoteDevice(d.ID)) {
									refresh()
									a.ctx.Toast("已撤销设备授权")
								}
							})
						}, func() { button("撤销").Style(dialogButton, s.TextColor(bad)).OnClick(func() { confirm.Set(true) }) })
					})
					const format = "2006-01-02 15:04"
					last := "暂无记录"
					if !d.LastUsed.IsZero() {
						last = d.LastUsed.Format(format)
					}
					details := d.Duration + " · " + d.Expires.Format(format) + " 到期"
					if d.Network != "" {
						details = networkLabel(d.Network) + " · " + details
					}
					ui.Text(details).Style(small)
					ui.Text("首次授权 " + d.Created.Format(format) + "    最近使用 " + last).Style(small)
				})
			}
		})
	})
}
