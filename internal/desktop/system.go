package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

type shortcuts interface {
	Register(string, func()) error
	Unregister(string)
}

type loginItems interface {
	OpenAtLogin() bool
	SetOpenAtLogin(bool) error
}

type systemSettings struct {
	resident, login      *ui.Signal[bool]
	shortcut             *ui.Signal[ui.KeyShortcut]
	activeShortcut       ui.KeyShortcut
	activeEntryShortcuts map[int64]string
	shortcutsStarted     bool
	trayError, keyError  *ui.Signal[string]
	destroyTray          func()
	updateTray           func()
	createTray           func(*app) (func(), error)
	keys                 shortcuts
	loginItems           loginItems
}

func newSystemSettings() systemSettings {
	return systemSettings{
		resident: ui.NewSignal(false), login: ui.NewSignal(false), shortcut: ui.NewSignal(ui.KeyShortcut{}),
		activeEntryShortcuts: map[int64]string{},
		trayError:            ui.NewSignal(""), keyError: ui.NewSignal(""),
		createTray: newTray, keys: mygo.GlobalShortcut, loginItems: mygo.App,
	}
}

func (a *app) showWindow() {
	w := a.window
	if w == nil || w.IsDestroyed() {
		return
	}
	w.Show()
	if w.IsMinimized() {
		w.Restore()
	}
	w.Focus()
}

// A template terminal prompt, tinted by the OS for the current menu bar.
func trayIcon() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 4; y < 28; y++ {
		for x := 2; x < 30; x++ {
			d := max(y-15, 15-y) + x
			if (x < 18 && d >= 14 && d <= 19) || (x >= 17 && y >= 23 && y <= 26) {
				img.Pix[img.PixOffset(x, y)+3] = 255
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func newTray(a *app) (func(), error) {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "launcher", Icon: trayIcon(), IconIsTemplate: true, ToolTip: "Script Launcher",
		Menu: a.buildTrayMenu(),
	})
	if err != nil {
		return nil, err
	}
	refresh := func() {
		if tray != nil {
			tray.SetMenu(a.buildTrayMenu())
		}
	}
	off := tray.OnMenuWillOpen(refresh)
	a.updateTray = refresh
	return func() {
		off()
		a.updateTray = nil
		tray.Destroy()
		tray = nil
	}, nil
}

func (a *app) refreshTrayMenu() {
	if a.updateTray != nil {
		a.updateTray()
	}
}

func (a *app) buildTrayMenu() *mygo.Menu {
	return mygo.NewMenu(a.trayMenuItems())
}

func (a *app) trayMenuItems() []*mygo.MenuItem {
	const maxQuickEntries = 8

	item := func(id, label string, fn func()) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { fn() }}
	}

	state := a.state.Peek()
	runs := a.runs.Peek()
	runningMap := map[int64]task{}
	var running []task
	for _, r := range runs {
		if r.status == "running" {
			running = append(running, r)
			runningMap[r.id] = r
		}
	}

	var items []*mygo.MenuItem
	if len(running) > 0 {
		items = append(items, &mygo.MenuItem{
			ID:       "header-running",
			Label:    fmt.Sprintf("运行中 (%d)", len(running)),
			Disabled: true,
		})
		for _, r := range running {
			entryID := r.id
			items = append(items, &mygo.MenuItem{
				ID:    fmt.Sprintf("stop-%d", entryID),
				Label: "停止 " + r.name,
				Badge: "运行中",
				Click: func(*mygo.MenuItem, *mygo.Window) { a.stop(entryID) },
			})
		}
		if len(running) > 1 {
			ids := make([]int64, len(running))
			for i, r := range running {
				ids[i] = r.id
			}
			items = append(items, item("stop-all", "停止全部运行中任务", func() {
				for _, id := range ids {
					a.stop(id)
				}
			}))
		}
		items = append(items, mygo.Separator())
	}

	if len(state.Entries) > 0 {
		quick := slices.Clone(state.Entries)
		slices.SortStableFunc(quick, func(x, y launcher.Entry) int {
			if x.ClickCount > y.ClickCount {
				return -1
			}
			if x.ClickCount < y.ClickCount {
				return 1
			}
			return strings.Compare(y.LastClickedAt, x.LastClickedAt)
		})
		if len(quick) > maxQuickEntries {
			quick = quick[:maxQuickEntries]
		}
		items = append(items, &mygo.MenuItem{
			ID:       "header-quick",
			Label:    "快速启动",
			Disabled: true,
		})
		for _, e := range quick {
			entryID := e.ID
			menuItem := &mygo.MenuItem{
				ID:    fmt.Sprintf("quick-%d", entryID),
				Label: e.Name,
			}
			if _, active := runningMap[entryID]; active {
				menuItem.Badge = "运行中"
				menuItem.Click = func(*mygo.MenuItem, *mygo.Window) {
					a.showLog(entryID)
					a.showWindow()
				}
			} else {
				menuItem.Click = func(*mygo.MenuItem, *mygo.Window) { a.start(entryID) }
			}
			items = append(items, menuItem)
		}

		byGroup := map[int64][]launcher.Entry{}
		for _, e := range state.Entries {
			byGroup[e.GroupID] = append(byGroup[e.GroupID], e)
		}
		var groupMenus []*mygo.MenuItem
		for _, g := range state.Groups {
			entries := byGroup[g.ID]
			if len(entries) == 0 {
				continue
			}
			children := make([]*mygo.MenuItem, 0, len(entries))
			for _, e := range entries {
				entryID := e.ID
				child := &mygo.MenuItem{
					ID:    fmt.Sprintf("group-entry-%d", entryID),
					Label: e.Name,
				}
				if _, active := runningMap[entryID]; active {
					child.Badge = "运行中"
					child.Click = func(*mygo.MenuItem, *mygo.Window) {
						a.showLog(entryID)
						a.showWindow()
					}
				} else {
					child.Click = func(*mygo.MenuItem, *mygo.Window) { a.start(entryID) }
				}
				children = append(children, child)
			}
			groupMenus = append(groupMenus, &mygo.MenuItem{
				ID:      fmt.Sprintf("group-%d", g.ID),
				Label:   g.Name,
				Submenu: children,
			})
		}
		if len(groupMenus) > 0 {
			items = append(items, &mygo.MenuItem{
				ID:      "groups-submenu",
				Label:   "按分组运行",
				Submenu: groupMenus,
			})
		}
		items = append(items, mygo.Separator())
	}

	items = append(items,
		item("show-window", "显示主窗口", a.showWindow),
		item("open-settings", "设置…", func() { a.showWindow(); a.openSettings() }),
		mygo.Separator(),
		item("quit-app", "退出 Script Launcher", func() { mygo.App.Quit() }),
	)
	return items
}

func (a *app) startIntegrations() {
	a.shortcutsStarted = true
	a.login.Set(a.loginItems.OpenAtLogin())
	if a.resident.Peek() {
		a.setResident(false)
	}
	a.updateShortcut(false)
	a.syncEntryShortcuts()
}

func (a *app) stopIntegrations() {
	a.shortcutsStarted = false
	if a.destroyTray != nil {
		a.destroyTray()
		a.destroyTray = nil
	}
	if acc := a.activeShortcut.Accelerator(); acc != "" {
		a.keys.Unregister(acc)
		a.activeShortcut = ui.KeyShortcut{}
	}
	for id, acc := range a.activeEntryShortcuts {
		a.keys.Unregister(acc)
		delete(a.activeEntryShortcuts, id)
	}
}

func (a *app) setResident(save bool) {
	enabled := a.resident.Peek()
	a.trayError.Set("")
	if enabled && a.destroyTray == nil {
		destroy, err := a.createTray(a)
		if err != nil {
			a.trayError.Set("无法创建菜单栏图标，请重新开启。")
			a.resident.Set(false)
			return
		}
		a.destroyTray = destroy
	}
	if save && !a.report(a.service.SetPreference("desktop.resident", strconv.FormatBool(enabled))) {
		a.resident.Set(!enabled)
	}
	if !a.resident.Peek() && a.destroyTray != nil {
		a.destroyTray()
		a.destroyTray = nil
	}
}

func (a *app) changeLogin() {
	err := a.loginItems.SetOpenAtLogin(a.login.Peek())
	a.login.Set(a.loginItems.OpenAtLogin())
	a.report(err)
}

func validateShortcut(k ui.KeyShortcut) error {
	if k.Mods == ui.Cmd {
		switch k.Key {
		case ui.KeyComma, ui.KeyF, ui.KeyN, ui.KeyR, ui.KeyJ, ui.KeyQ, ui.KeyW:
			return errors.New("与应用快捷键冲突")
		}
	}
	return nil
}

func (a *app) validateMainShortcut(k ui.KeyShortcut) error {
	if err := validateShortcut(k); err != nil {
		return err
	}
	acc := k.Accelerator()
	if acc == "" {
		return nil
	}
	for _, entry := range a.state.Peek().Entries {
		if entry.Shortcut != "" && strings.EqualFold(entry.Shortcut, acc) {
			return fmt.Errorf("与入口「%s」的全局快捷键冲突", entry.Name)
		}
	}
	return nil
}

func (a *app) validateEntryShortcut(selfID int64) func(ui.KeyShortcut) error {
	return func(k ui.KeyShortcut) error {
		if err := validateShortcut(k); err != nil {
			return err
		}
		acc := k.Accelerator()
		if acc == "" {
			return nil
		}
		if mainAcc := a.shortcut.Peek().Accelerator(); mainAcc != "" && strings.EqualFold(mainAcc, acc) {
			return errors.New("与唤起主窗口的全局快捷键冲突")
		}
		for _, entry := range a.state.Peek().Entries {
			if entry.ID != selfID && entry.Shortcut != "" && strings.EqualFold(entry.Shortcut, acc) {
				return fmt.Errorf("已被入口「%s」占用", entry.Name)
			}
		}
		return nil
	}
}

func (a *app) triggerEntryByShortcut(id int64) {
	run := func() {
		if a.runs.Peek().find(id).status == "running" {
			a.showLog(id)
			a.showWindow()
			return
		}
		a.start(id)
	}
	if a.window != nil && !a.window.IsDestroyed() {
		a.window.Update(run)
		return
	}
	run()
}

func (a *app) syncEntryShortcuts() {
	if !a.shortcutsStarted || a.keys == nil {
		return
	}
	mainAcc := a.activeShortcut.Accelerator()
	desired := map[int64]string{}
	for _, entry := range a.state.Peek().Entries {
		raw := strings.TrimSpace(entry.Shortcut)
		if raw == "" {
			continue
		}
		parsed, err := ui.ParseKeyShortcut(raw)
		if err != nil {
			continue
		}
		acc := parsed.Accelerator()
		if acc == "" || (mainAcc != "" && strings.EqualFold(mainAcc, acc)) {
			continue
		}
		desired[entry.ID] = acc
	}
	// Release removed or changed shortcuts first so re-binding to another entry succeeds.
	for id, oldAcc := range a.activeEntryShortcuts {
		if nextAcc, ok := desired[id]; !ok || !strings.EqualFold(oldAcc, nextAcc) {
			a.keys.Unregister(oldAcc)
			delete(a.activeEntryShortcuts, id)
		}
	}
	for id, acc := range desired {
		if current, ok := a.activeEntryShortcuts[id]; ok && strings.EqualFold(current, acc) {
			continue
		}
		entryID := id
		if err := a.keys.Register(acc, func() { a.triggerEntryByShortcut(entryID) }); err == nil {
			a.activeEntryShortcuts[entryID] = acc
		}
	}
}

// Claim the new shortcut before releasing the old one, including on conflicts.
func (a *app) updateShortcut(save bool) {
	next, old := a.shortcut.Peek(), a.activeShortcut
	acc := next.Accelerator()
	a.keyError.Set("")
	if next != old && acc != "" {
		if err := a.keys.Register(acc, a.showWindow); err != nil {
			a.keyError.Set("快捷键不可用或已被占用，请重新录制。")
			if save {
				a.shortcut.Set(old)
			}
			return
		}
	}
	if save && !a.report(a.service.SetPreference("desktop.shortcut", acc)) {
		if next != old && acc != "" {
			a.keys.Unregister(acc)
		}
		a.shortcut.Set(old)
		return
	}
	if next != old && old.Accelerator() != "" {
		a.keys.Unregister(old.Accelerator())
	}
	a.activeShortcut = next
}
