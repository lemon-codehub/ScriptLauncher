package desktop

import (
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"scriptlauncher/internal/launcher"
	"strings"
	"testing"
	"time"
)

func testWindow(t testing.TB) (*app, *ui.Tester) {
	t.Helper()
	srv, err := launcher.NewLauncherServiceAt(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	state, err := srv.GetState()
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"构建项目", "启动开发服务", "Docker 日志", "数据库备份", "获取 IP 地址", "同步资源", "部署测试环境", "打开工作区"} {
		_, err = srv.CreateEntry(launcher.EntryInput{Name: name, ScriptPath: "echo", Arguments: "demo", GroupID: state.Groups[i/4].ID, Icon: []string{"Terminal", "Rocket", "Container", "Database", "Globe", "Cloud", "emoji:🚀", "Folder"}[i]})
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := newApp(srv)
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1180, 760)
	t.Cleanup(tt.Close)
	tt.Advance(time.Second)
	return a, tt
}

func snapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("LAUNCHER_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestNativeWindow(t *testing.T) {
	a, tt := testWindow(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Advance(time.Second)
	}
	snapshot(t, tt, "home")
	if !tt.HasText("构建项目") {
		t.Fatal(tt.Texts())
	}
	click("切换到服务器")
	if tt.HasText("构建项目") || !tt.HasText("同步资源") {
		t.Fatal(tt.Texts())
	}
	click("切换到全部入口")
	tt.SetDark(true)
	tt.Advance(time.Second)
	snapshot(t, tt, "dark")
	click("新增入口")
	tt.Resize(900, 600)

	if err := tt.Focus("入口名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("构建文档")
	click("红色")
	click("选择图标")
	snapshot(t, tt, "icons")
	click("Activity")
	if err := tt.Focus("输入脚本路径或命令"); err != nil {
		t.Fatal(err)
	}
	tt.Type("echo")
	snapshot(t, tt, "form")
	click("保存")
	state, _ := a.service.GetState()
	if len(state.Entries) != 9 || state.Entries[4].Icon != "Activity" || state.Entries[4].Name != "构建文档" || state.Entries[4].Color != "红色" {
		t.Fatal(state.Entries)
	}
	click("设置")
	click("配置远程控制台")

	if a.remote.Peek() == nil || len(a.remote.Peek().Endpoints) != 0 {
		t.Fatal("remote console enabled")
	}
	click("关闭面板")
	click("关闭设置")
}

func TestNativeDrag(t *testing.T) {
	a, tt := testWindow(t)
	drag := func(from, to string) {
		first, ok := tt.Find(from)
		if !ok {
			t.Fatal(from)
		}
		second, ok := tt.Find(to)
		if !ok {
			t.Fatal(to)
		}
		tt.Drag(first.Center(), ui.Point{X: second.X + second.W - 5, Y: second.Y + second.H - 8})
		tt.Advance(time.Second)
	}
	drag("运行 构建项目", "运行 Docker 日志")
	state, _ := a.service.GetState()
	if state.Entries[2].Name != "构建项目" || a.current.Peek() != 0 {
		t.Fatalf("drag entry: %v, current %d", state.Entries, a.current.Peek())
	}
	drag("切换到开发", "切换到服务器")
	state, _ = a.service.GetState()
	if state.Groups[1].Name != "开发" {
		t.Errorf("drag group: %v", state.Groups)
	}
}

func TestNativeExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a Unix shell fixture")
	}
	a, tt := testWindow(t)
	_, err := a.service.UpdateEntry(1, launcher.EntryInput{Name: "日志测试", ScriptPath: "/bin/sh", Arguments: "-c 'echo first; echo second; sleep 15'", GroupID: 1})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan launcher.ExecutionEvent, 16)
	a.service.OnExecution(func(e launcher.ExecutionEvent) { events <- e })
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	click("刷新入口")
	click("管理入口 日志测试")
	if a.current.Peek() != 0 {
		t.Fatal("menu triggered script")
	}
	if err := tt.ChooseMenuItem("编辑入口"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	click("取消")
	click("显示或隐藏日志")
	if !a.logHidden.Peek() {
		t.Fatal("log pane still open")
	}
	click("运行 日志测试")
	if a.logHidden.Peek() {
		t.Fatal("run did not reopen log pane")
	}
	await := func(ready func(task) bool) {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for !ready(a.runs.Peek().find(1)) {
			select {
			case event := <-events:
				a.apply([]launcher.ExecutionEvent{event})
				tt.Frame()
			case <-timer.C:
				t.Fatalf("timeout %v", tt.Texts())
			}
		}
	}
	await(func(r task) bool { return strings.Contains(r.log, "second") })
	snapshot(t, tt, "logs")
	click("停止运行")
	await(func(r task) bool { return r.status == "stopped" })
	if !tt.HasText("已终止") {
		t.Fatalf("missing status: %v", tt.Texts())
	}
	click("清空日志")
	if a.runs.Peek().find(1).log != "" {
		t.Fatal("not cleared")
	}
}

func TestDesktopPreferences(t *testing.T) {
	a, tt := testWindow(t)
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Advance(time.Second)
	if err := tt.Click("切换外观"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("深色"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("关闭设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("排序"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("按使用频率"); err != nil {
		t.Fatal(err)
	}
	a.logHeight.Set(218)
	tt.Advance(time.Second)
	saved, err := newApp(a.service)
	if err != nil {
		t.Fatal(err)
	}
	if saved.theme.Peek() != "dark" || saved.logHeight.Peek() != 218 || saved.order.Peek() != 1 {
		t.Fatalf("settings: %v", saved.state.Peek().Settings)
	}
	if err := tt.Focus("搜索入口"); err != nil {
		t.Fatal(err)
	}
	tt.Type("docker")
	if tt.HasText("构建项目") || !tt.HasText("Docker 日志") {
		t.Fatal(tt.Texts())
	}
}

func TestUsageVisibility(t *testing.T) {
	a, tt := testWindow(t)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	if !tt.HasText("使用 0 次") || tt.HasText("远程控制台") {
		t.Fatal(tt.Texts())
	}
	click("设置")
	snapshot(t, tt, "settings")
	click("显示卡片使用次数")
	click("关闭设置")
	snapshot(t, tt, "hidden")
	if tt.HasText("使用 0 次") {
		t.Fatal("counts still visible")
	}
	saved, err := newApp(a.service)
	if err != nil || saved.showUsage.Peek() {
		t.Fatal("visibility not persisted", err)
	}
	a.order.Set(1)
	a.apply([]launcher.ExecutionEvent{{Kind: "started", EntryID: 1, EntryName: "构建项目"}})
	tt.Advance(time.Second)
	if _, ok := tt.Find("日志 构建项目"); !ok || tt.HasText("使用 0 次") {
		t.Fatal(tt.Texts())
	}
	snapshot(t, tt, "hidden-running")
	click("切换到服务器")
	if tt.HasText("使用 0 次") {
		t.Fatal("group counts visible")
	}
	tt.SetDark(true)
	tt.Resize(900, 600)
	click("设置")
	snapshot(t, tt, "settings-dark")
	click("显示卡片使用次数")
	click("关闭设置")
	if !tt.HasText("使用 0 次") {
		t.Fatal("counts not restored")
	}
}
