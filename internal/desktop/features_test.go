package desktop

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

func TestDesktopDuplicateInlineEnvAndDrop(t *testing.T) {
	a, tt := testWindow(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Advance(time.Second)
	}

	// 1. Create an inline script entry with custom environment variables
	click("新增入口")
	if err := tt.Focus("入口名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("内联测试")
	click("内联脚本片段")
	if err := tt.Focus("输入脚本内容"); err != nil {
		t.Fatal(err)
	}
	tt.Type("echo $MY_VAR | tr a-z A-Z")
	if err := tt.Focus("输入环境变量"); err != nil {
		t.Fatal(err)
	}
	tt.Type("MY_VAR=hello")
	click("保存")

	state, err := a.service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	var created *launcher.Entry
	for i := range state.Entries {
		if state.Entries[i].Name == "内联测试" {
			created = &state.Entries[i]
			break
		}
	}
	if created == nil || !created.InlineScript || created.EnvVars != "MY_VAR=hello" {
		t.Fatalf("expected inline entry with env vars, got %+v", created)
	}

	// 2. Duplicate via card menu
	click("管理入口 内联测试")
	if err := tt.ChooseMenuItem("复制入口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	state, _ = a.service.GetState()
	foundCopy := false
	for _, e := range state.Entries {
		if e.Name == "内联测试 副本" && e.InlineScript && e.EnvVars == "MY_VAR=hello" {
			foundCopy = true
		}
	}
	if !foundCopy {
		t.Fatalf("duplicate entry not found in state: %+v", state.Entries)
	}

	// 3. Drag-and-drop single file opens prefilled editor; multiple files batch-create
	dir := t.TempDir()
	single := filepath.Join(dir, "deploy.sh")
	second := filepath.Join(dir, "analyze.py")
	if err := os.WriteFile(single, []byte("#!/bin/sh\necho ok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.handleDroppedFiles([]string{dir}) // plain folder rejected
	if a.editEntry.Peek() != nil {
		t.Fatal("dropping plain folder should not open entry editor")
	}
	a.handleDroppedFiles([]string{single})
	draft := a.editEntry.Peek()
	if draft == nil || draft.Name != "deploy" || draft.ScriptPath != single || draft.WorkingDirectory != dir {
		t.Fatalf("unexpected dropped draft: %+v", draft)
	}
	a.editEntry.Set(nil)

	before := len(a.state.Peek().Entries)
	a.handleDroppedFiles([]string{single, second})
	if got := len(a.state.Peek().Entries); got != before+2 {
		t.Fatalf("expected %d entries after multi-file drop, got %d", before+2, got)
	}
}

func TestTrayMenuQuickLaunchAndRunningControls(t *testing.T) {
	a, _ := testWindow(t)
	a.runs.Set(history{
		{id: 1, name: "构建项目", status: "running"},
		{id: 2, name: "启动开发服务", status: "running"},
	})
	items := a.trayMenuItems()
	var labels []string
	hasGroupSubmenu := false
	for _, it := range items {
		labels = append(labels, it.Label)
		if it.Label == "按分组运行" && len(it.Submenu) > 0 {
			hasGroupSubmenu = true
		}
	}
	joined := strings.Join(labels, " | ")
	for _, want := range []string{"运行中 (2)", "停止 构建项目", "停止 启动开发服务", "停止全部运行中任务", "快速启动", "按分组运行", "显示主窗口"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("tray menu missing %q: %s", want, joined)
		}
	}
	if !hasGroupSubmenu {
		t.Fatal("expected non-empty group submenu in tray")
	}
}

func TestRemoteDialogShowsQRCode(t *testing.T) {
	a, tt := testWindow(t)
	a.remote.Set(&launcher.RemoteConsoleState{
		AccessCodeMode: "fixed",
		Endpoints: []launcher.RemoteEndpoint{
			{URL: "http://192.168.1.20:8787", AccessCode: "demo-secret-code", Network: "lan"},
		},
	})
	tt.Advance(time.Second)
	if _, ok := tt.Find("远程连接二维码 局域网"); !ok {
		t.Fatalf("expected QR code element in remote dialog, texts: %v", tt.Texts())
	}
	if len(a.qrCache) == 0 {
		t.Fatal("expected QR bitmap to be generated and cached")
	}
	a.remote.Set(nil)
	tt.Advance(time.Second)
	if len(a.qrCache) != 0 {
		t.Fatal("retained QR code after closing dialog")
	}
}

func TestConsoleMultiTabAndSelectionCopy(t *testing.T) {
	a, tt := testWindow(t)
	a.runs.Set(history{
		{id: 1, name: "构建项目", status: "success", log: "alpha beta gamma\nline two"},
		{id: 2, name: "启动开发服务", status: "running", log: "listening on :8080"},
		{id: 3, name: "数据库备份", status: "failed", log: "backup failed"},
	})
	a.current.Set(1)
	a.logHidden.Set(false)
	tt.Advance(time.Second)

	// Verify all three tabs appear and switching works
	for _, tabLabel := range []string{"标签页 构建项目", "标签页 启动开发服务", "标签页 数据库备份"} {
		if _, ok := tt.Find(tabLabel); !ok {
			t.Fatalf("missing log tab %q: %v", tabLabel, tt.Texts())
		}
	}
	if err := tt.Click("标签页 启动开发服务"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.current.Peek() != 2 || !tt.HasText("listening on :8080") {
		t.Fatalf("did not switch to tab 2: current=%d texts=%v", a.current.Peek(), tt.Texts())
	}

	// Switch back to tab 1 and test text selection + Cmd+C + toolbar copy
	if err := tt.Click("标签页 构建项目"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	logRect, ok := tt.Find("执行日志输出")
	if !ok {
		t.Fatalf("missing log output element: %v", tt.Texts())
	}
	// Drag-select a partial range on the first line
	from := ui.Point{X: logRect.X + 2, Y: logRect.Y + 8}
	to := ui.Point{X: logRect.X + 70, Y: logRect.Y + 8}
	tt.Drag(from, to)
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Advance(time.Second)
	selected := tt.Clipboard()
	if selected == "" || !strings.Contains("alpha beta gamma", selected) {
		t.Fatalf("expected Cmd+C to copy selected substring from first line, got %q", selected)
	}

	// Toolbar copy button should prefer selected text when selection is active
	tt.SetClipboard("")
	if err := tt.Click("复制日志"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if got := tt.Clipboard(); got != selected {
		t.Fatalf("expected toolbar copy to copy selected text %q, got %q", selected, got)
	}

	// Cmd+A then Cmd+C should copy entire log
	tt.Click("执行日志输出")
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Advance(time.Second)
	if got := tt.Clipboard(); got != "alpha beta gamma\nline two" {
		t.Fatalf("expected Cmd+A/Cmd+C to copy full log, got %q", got)
	}

	// Close finished tab 1; running tab 2 must remain unclosable
	if err := tt.Click("关闭标签页 构建项目"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(a.runs.Peek()) != 2 || a.current.Peek() != 2 {
		t.Fatalf("unexpected tabs after closing tab 1: runs=%+v current=%d", a.runs.Peek(), a.current.Peek())
	}
	a.closeTab(2)
	if len(a.runs.Peek()) != 2 {
		t.Fatal("running tab should not be closed")
	}
	a.closeAllFinishedTabs()
	if len(a.runs.Peek()) != 1 || a.runs.Peek()[0].id != 2 {
		t.Fatalf("expected only running tab 2 to remain: %+v", a.runs.Peek())
	}
}

func TestWorkflowCardBadgeAndEntryGlobalShortcut(t *testing.T) {
	a, tt := testWindow(t)
	f := &fakeSystem{keys: map[string]func(){}}
	a.keys, a.loginItems, a.createTray = f, f, f.createTray
	a.startIntegrations()
	t.Cleanup(a.stopIntegrations)

	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Advance(time.Second)
	}

	// Create a workflow card via the UI and assign a global shortcut
	click("新增入口")
	if err := tt.Focus("入口名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("一键发布")
	click("组合工作流")
	click("添加步骤")
	click("添加步骤")
	snapshot(t, tt, "workflow-editor")
	click("入口全局快捷键")
	tt.Key(ui.Alt|ui.Shift, ui.KeyK)
	tt.Advance(time.Second)
	click("保存")

	snapshot(t, tt, "workflow-cards")
	// Card should display the workflow badge ("工作流 · 串行 2步")
	if !tt.HasText("工作流 · 串行 2步") {
		t.Fatalf("expected workflow badge on card, texts: %v", tt.Texts())
	}

	// Global shortcut should be registered in fakeSystem and trigger the workflow
	var wfID int64
	var registeredAcc string
	for _, entry := range a.state.Peek().Entries {
		if entry.Name == "一键发布" {
			wfID = entry.ID
			registeredAcc = entry.Shortcut
			break
		}
	}
	if wfID == 0 || registeredAcc == "" {
		t.Fatalf("workflow entry or shortcut not saved: %+v", a.state.Peek().Entries)
	}
	triggerFn := f.keys[registeredAcc]
	if triggerFn == nil {
		t.Fatalf("entry shortcut %q was not registered in OS hotkey table: %+v", registeredAcc, f.keys)
	}

	// Pressing the global shortcut executes the workflow
	events := make(chan launcher.ExecutionEvent, 32)
	a.service.OnExecution(func(e launcher.ExecutionEvent) { events <- e })
	triggerFn()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.EntryID == wfID && ev.Kind == "finished" {
				if ev.Status != "success" {
					t.Fatalf("expected workflow triggered by shortcut to succeed, got %+v", ev)
				}
				// Stopping integrations must clean up entry shortcuts too
				a.stopIntegrations()
				if len(f.keys) != 0 {
					t.Fatalf("entry shortcuts leaked after stopIntegrations: %+v", f.keys)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for shortcut-triggered workflow to finish")
		}
	}
}

func TestRemoteCopyAllAndGroupHeaderDeduplication(t *testing.T) {
	// 1. Remote endpoint combined copy text formatting
	lan := launcher.RemoteEndpoint{URL: "http://192.168.1.20:8787", AccessCode: "abc123", Network: "lan"}
	ts := launcher.RemoteEndpoint{URL: "http://100.64.0.2:8787", AccessCode: "xyz789", Network: "tailscale"}

	withLink := formatRemoteEndpointCopy(lan, true)
	for _, want := range []string{"局域网", "http://192.168.1.20:8787", "abc123", "http://192.168.1.20:8787/#code=abc123"} {
		if !strings.Contains(withLink, want) {
			t.Fatalf("missing %q in combined copy text:\n%s", want, withLink)
		}
	}
	noLink := formatRemoteEndpointCopy(lan, false)
	if strings.Contains(noLink, "#code=") || !strings.Contains(noLink, "abc123") {
		t.Fatalf("unexpected no-link copy text:\n%s", noLink)
	}
	all := formatAllRemoteEndpointsCopy([]launcher.RemoteEndpoint{lan, ts}, true)
	if !strings.Contains(all, "局域网") || !strings.Contains(all, "Tailscale") || !strings.Contains(all, "xyz789") {
		t.Fatalf("unexpected all-endpoints copy text:\n%s", all)
	}

	// 2. Desktop UI: remote combined copy buttons, prominent add button, and no duplicate group heading
	a, tt := testWindow(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Advance(time.Second)
	}

	// Prominent header button & per-section quick-add in "全部入口"
	if _, ok := tt.Find("新增入口"); !ok {
		t.Fatal("expected prominent 新增入口 button in header")
	}
	click("在 服务器 新增入口")
	if a.editEntry.Peek() == nil || a.editEntry.Peek().GroupID != a.state.Peek().Groups[1].ID {
		t.Fatalf("expected quick-add to preselect 服务器 group, got %+v", a.editEntry.Peek())
	}
	a.editEntry.Set(nil)
	tt.Advance(time.Second)

	// Switch to specific group "服务器": title should appear only once in content (header) + once in sidebar (2 total, not 3)
	click("切换到服务器")
	snapshot(t, tt, "group-view")
	countServer := 0
	for _, txt := range tt.Texts() {
		if txt == "服务器" {
			countServer++
		}
	}
	if countServer != 2 {
		t.Fatalf("expected 服务器 text twice (sidebar + header), got %d in %v", countServer, tt.Texts())
	}
	if !tt.HasText("4 个入口") {
		t.Fatalf("expected entry count in header, texts: %v", tt.Texts())
	}
	if _, ok := tt.Find("新增入口到 服务器"); !ok {
		t.Fatalf("expected in-group add card button, texts: %v", tt.Texts())
	}

	// Remote dialog shows per-endpoint "复制全部信息" and multi-endpoint "复制全部网络信息"
	a.remote.Set(&launcher.RemoteConsoleState{
		AccessCodeMode: "fixed",
		Endpoints:      []launcher.RemoteEndpoint{lan, ts},
	})
	tt.Advance(time.Second)
	snapshot(t, tt, "remote-multi")
	if _, ok := tt.Find("复制全部信息 局域网"); !ok {
		t.Fatalf("missing per-endpoint copy-all button, texts: %v", tt.Texts())
	}
	if _, ok := tt.Find("复制全部网络信息"); !ok {
		t.Fatalf("missing multi-endpoint copy-all button, texts: %v", tt.Texts())
	}
	click("复制全部信息 局域网")
	click("复制全部网络信息")
}

func TestViewModeTogglePersistenceAndPlacement(t *testing.T) {
	a, tt := testWindow(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Advance(time.Second)
	}

	// Default mode is card
	if a.viewMode.Peek() != "card" {
		t.Fatalf("expected default viewMode=card, got %q", a.viewMode.Peek())
	}

	// View switcher must be immediately to the right of "+ 新增入口"
	addBtn, ok := tt.Find("新增入口")
	if !ok {
		t.Fatal("missing 新增入口 button")
	}
	cardBtn, ok := tt.Find("卡片视图")
	if !ok {
		t.Fatal("missing 卡片视图 button")
	}
	listBtn, ok := tt.Find("列表视图")
	if !ok {
		t.Fatal("missing 列表视图 button")
	}
	if cardBtn.X <= addBtn.X+addBtn.W-2 || listBtn.X <= cardBtn.X {
		t.Fatalf("expected view switcher to the right of 新增入口: add=%+v card=%+v list=%+v", addBtn, cardBtn, listBtn)
	}

	// Switch to list view: command subtitle ("echo demo") becomes visible & preference persists
	click("列表视图")
	if a.viewMode.Peek() != "list" {
		t.Fatalf("expected viewMode=list after clicking 列表视图, got %q", a.viewMode.Peek())
	}
	if !tt.HasText("echo demo") {
		t.Fatalf("expected command subtitle in list view, texts: %v", tt.Texts())
	}
	snapshot(t, tt, "list-light")

	// Also verify single-group list view and dark mode
	click("切换到服务器")
	snapshot(t, tt, "list-group-light")
	tt.SetDark(true)
	tt.Advance(time.Second)
	snapshot(t, tt, "list-group-dark")

	// Persistence across app restart
	reloaded, err := newApp(a.service)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.viewMode.Peek() != "list" {
		t.Fatalf("expected persisted viewMode=list, got %q", reloaded.viewMode.Peek())
	}

	// Switch back to card view
	click("卡片视图")
	snapshot(t, tt, "card-group-dark")
	if a.viewMode.Peek() != "card" {
		t.Fatalf("expected viewMode=card after clicking 卡片视图, got %q", a.viewMode.Peek())
	}

	// Remote online indicator uses a compact 24x24 icon badge with "远程已开启" tooltip/label
	a.online.Set(true)
	tt.Advance(time.Second)
	rect, ok := tt.Find("远程已开启")
	if !ok {
		t.Fatal("expected remote online icon element with label/tooltip 远程已开启")
	}
	if rect.W > 30 || rect.H > 30 {
		t.Fatalf("expected compact icon badge for 远程已开启, got %+v", rect)
	}
	click("远程已开启")
	if a.remote.Peek() == nil {
		t.Fatal("clicking remote online icon should open remote console dialog")
	}
	a.remote.Set(nil)
}

func TestRemoteHTTPSChoice(t *testing.T) {
	a, tt := testWindow(t)
	a.remote.Set(&launcher.RemoteConsoleState{AccessCodeMode: "fixed", Addresses: []launcher.RemoteAddress{{IP: "100.64.0.2", Network: "tailscale", Interface: "demo"}}})
	tt.Advance(time.Second)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v %v", label, err, tt.Texts())
		}
		tt.Advance(time.Second)
	}
	check := func(http, https bool) {
		t.Helper()
		_, plain := tt.Find("HTTP 端口")
		_, secure := tt.Find("HTTPS 端口")
		if plain != http || secure != https {
			t.Fatalf("HTTP=%v HTTPS=%v: %v", plain, secure, tt.Texts())
		}
	}
	click("Tailscale    100.64.0.2    demo")
	check(false, true)
	click("Tailscale HTTP")
	check(true, true)
	snapshot(t, tt, "remote-dual")
	click("Tailscale HTTPS")
	check(true, false)
	click("Tailscale HTTP")
	check(false, false)
	click("重置访问码…")
	click("取消")
	click("关闭面板")
}

func TestRemoteDevicePanel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.db")
	service, err := launcher.NewLauncherServiceAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err = db.Exec("INSERT INTO remote_sessions(id,created_at,last_used_at,expires_at,client,network) VALUES(?,?,?,?,?,?)", []byte("test-device"), now, now, now+365*86400, "Android · Chrome", "tailscale"); err != nil {
		t.Fatal(err)
	}
	a, err := newApp(service)
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	tt.Advance(time.Second)
	a.remote.Set(&launcher.RemoteConsoleState{AccessCodeMode: "fixed"})
	tt.Advance(time.Second)
	for _, label := range []string{"已授权设备", "刷新设备列表", "撤销", "确认撤销", "关闭设备列表", "关闭面板"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v %v", label, err, tt.Texts())
		}
		tt.Advance(time.Second)
		if label == "刷新设备列表" && !tt.HasText("Android · Chrome") {
			t.Fatal(tt.Texts())
		}
		if label == "确认撤销" && !tt.HasText("暂无已授权设备") {
			t.Fatal(tt.Texts())
		}
	}
}

func TestRemoteDualProtocolCards(t *testing.T) {
	a, tt := testWindow(t)
	eps := []launcher.RemoteEndpoint{
		{Network: "tailscale", URL: "https://mac.demo.ts.net:8788", AccessCode: "demo-code"},
		{Network: "tailscale", URL: "http://100.64.0.2:8787", AccessCode: "demo-code"},
		{Network: "lan", URL: "http://192.168.0.2:8787", AccessCode: "lan-code"},
	}
	a.remote.Set(&launcher.RemoteConsoleState{AccessCodeMode: "fixed", Endpoints: eps})
	tt.Advance(time.Second)
	for _, name := range []string{"Tailscale HTTPS", "Tailscale HTTP", "局域网"} {
		if _, ok := tt.Find("远程连接二维码 " + name); !ok {
			t.Fatal("missing QR", name)
		}
		if _, ok := tt.Find("复制全部信息 " + name); !ok {
			t.Fatal("missing copy action", name)
		}
	}
	snapshot(t, tt, "remote-protocol-cards")
	text := formatAllRemoteEndpointsCopy(eps, true)
	for _, ep := range eps {
		if !strings.Contains(text, ep.URL+"/#code="+ep.AccessCode) {
			t.Fatal("missing link", ep.URL)
		}
	}
}
