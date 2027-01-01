package desktop

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

type fakeSystem struct {
	login, busy, tray bool
	keys              map[string]func()
}

func (f *fakeSystem) Register(k string, fn func()) error {
	if f.busy {
		return errors.New("busy")
	}
	f.keys[k] = fn
	return nil
}
func (f *fakeSystem) Unregister(k string)         { delete(f.keys, k) }
func (f *fakeSystem) OpenAtLogin() bool           { return f.login }
func (f *fakeSystem) SetOpenAtLogin(v bool) error { f.login = v; return nil }
func (f *fakeSystem) createTray(*app) (func(), error) {
	f.tray = true
	return func() { f.tray = false }, nil
}

func TestSettingsTabs(t *testing.T) {
	a, tt := testWindow(t)
	f := &fakeSystem{keys: map[string]func(){}}
	a.keys, a.loginItems, a.createTray = f, f, f.createTray
	a.startIntegrations()
	if f.tray || f.login || len(f.keys) > 0 {
		t.Fatal("unexpected system changes")
	}
	tt.Resize(900, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Advance(time.Second)
	}
	click("设置")
	click("小")
	click("显示侧栏入口数量")
	click("系统")
	snapshot(t, tt, "system")
	click("后台驻留")
	click("登录时启动")
	click("全局快捷键")
	tt.Key(ui.Alt|ui.Shift, ui.KeySpace)
	tt.Advance(time.Second)
	hotkey := a.shortcut.Peek()
	if !f.tray || !f.login || hotkey.Key != ui.KeySpace || len(f.keys) != 1 {
		t.Fatalf("%+v %+v", f, hotkey)
	}
	f.busy = true
	click("全局快捷键")
	tt.Key(ui.Alt|ui.Shift, ui.KeyY)
	tt.Advance(time.Second)
	if a.shortcut.Peek() != hotkey || f.keys[hotkey.Accelerator()] == nil || a.keyError.Peek() == "" {
		t.Fatal("conflict lost the previous shortcut")
	}
	click("配置备份")
	snapshot(t, tt, "backup")
	click("关于")
	snapshot(t, tt, "about")
	click("关闭设置")
	snapshot(t, tt, "compact")
	saved, err := newApp(a.service)
	if err != nil {
		t.Fatal(err)
	}
	if saved.cardSize.Peek() != 0 || saved.showCounts.Peek() || !saved.resident.Peek() || saved.shortcut.Peek() != hotkey || tt.HasText("8") {
		t.Fatal(saved.state.Peek().Settings, tt.Texts())
	}
	a.stopIntegrations()
	if f.tray || len(f.keys) > 0 {
		t.Fatal("leaked OS integrations")
	}
	f.busy = false
	saved.keys, saved.loginItems, saved.createTray = f, f, f.createTray
	saved.startIntegrations()
	if !f.tray || !saved.login.Peek() || len(f.keys) != 1 {
		t.Fatal("failed to restore")
	}
	saved.stopIntegrations()
	click("设置")
	click("大")
	click("关闭设置")
	snapshot(t, tt, "large")
}

func TestImportConfirmation(t *testing.T) {
	a, tt := testWindow(t)
	b := &launcher.Backup{Version: 1, AppState: launcher.AppState{
		Groups:   []launcher.Group{{ID: 1, Name: "测试导入"}},
		Entries:  []launcher.Entry{{ID: 1, GroupID: 1, Name: "导入的命令", ScriptPath: "echo", AllowRemote: true}},
		Settings: []launcher.Setting{{Key: "desktop.showCounts", Value: "false"}, {Key: "desktop.cardSize", Value: "large"}},
	}}
	a.openSettings()
	tt.Advance(time.Second)
	if err := tt.Click("配置备份"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	a.pendingBackup.Set(b)
	tt.Advance(time.Second)
	snapshot(t, tt, "confirm-import")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.pendingBackup.Peek() != nil || len(a.state.Peek().Entries) != 8 || !a.showCounts.Peek() {
		t.Fatal("cancel changed data")
	}
	a.pendingBackup.Set(b)
	tt.Advance(time.Second)
	if err := tt.Click("确认导入"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for a.backupBusy.Peek() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		tt.Advance(20 * time.Millisecond)
	}
	entries := a.state.Peek().Entries
	if len(entries) != 9 || entries[8].AllowRemote || a.showCounts.Peek() || a.cardSize.Peek() != 2 || a.backupBusy.Peek() {
		t.Fatal(entries, tt.Texts())
	}
}

func TestSettingsKeyboardAndCompactLayout(t *testing.T) {
	a, tt := testWindow(t)
	tt.Resize(900, 600)
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Advance(time.Second)
	panel, ok := tt.Find("应用设置")
	if !ok || panel.X < 0 || panel.Y < 0 || panel.X+panel.W > 900 || panel.Y+panel.H > 600 {
		t.Fatalf("settings outside window: %v", panel)
	}
	checkControl := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok || r.X < panel.X || r.Y < panel.Y || r.X+r.W > panel.X+panel.W || r.Y+r.H > panel.Y+panel.H {
			t.Fatalf("%s outside settings: %v", label, r)
		}
		return r
	}
	appearance := checkControl("切换外观")
	size := checkControl("选择卡片尺寸")
	if appearance.X != size.X || appearance.W != size.W || appearance.H != size.H {
		t.Fatalf("misaligned appearance controls: %v and %v", appearance, size)
	}
	checkControl("配置远程控制台")
	if err := tt.Focus("通用"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"后台驻留", "导出…", "查看最新版本 ↗", "切换外观"} {
		tt.Key(0, ui.KeyRight)
		tt.Advance(time.Second)
		checkControl(label)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if a.settingsOpen.Peek() {
		t.Fatal("Escape did not dismiss settings")
	}
}
