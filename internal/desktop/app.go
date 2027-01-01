package desktop

import (
	"context"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

type app struct {
	service               *launcher.LauncherService
	window                *mygo.Window
	active                bool
	ctx                   *ui.Context
	state                 *ui.Signal[launcher.AppState]
	group                 *ui.Signal[int64]
	search, theme         *ui.Signal[string]
	settingsOpen          *ui.Signal[bool]
	showUsage, showCounts *ui.Signal[bool]
	cardSize              *ui.Signal[int]
	viewMode              *ui.Signal[string]
	systemSettings
	trimTimer     *time.Timer
	backupBusy    *ui.Signal[bool]
	pendingBackup *ui.Signal[*launcher.Backup]
	order         *ui.Signal[int]
	logHeight     *ui.Signal[float32]
	logHidden     *ui.Signal[bool]
	runs          *ui.Signal[history]
	current       *ui.Signal[int64]
	editEntry     *ui.Signal[*launcher.Entry]
	editGroup     *ui.Signal[*launcher.Group]
	confirm       *ui.Signal[*confirmation]
	remote        *ui.Signal[*launcher.RemoteConsoleState]
	devicesOpen   *ui.Signal[bool]
	online        *ui.Signal[bool]
	fileDragOver  *ui.Signal[bool]
	images        map[[32]byte]*ui.Bitmap
	qrCache       map[string]*ui.Bitmap
}

func entryEqual(x, y launcher.Entry) bool {
	return x.ID == y.ID && x.GroupID == y.GroupID && x.Name == y.Name && x.Icon == y.Icon && x.Color == y.Color &&
		x.EntryKind == y.EntryKind && x.ScriptPath == y.ScriptPath && x.InlineScript == y.InlineScript &&
		x.WorkingDirectory == y.WorkingDirectory && x.Arguments == y.Arguments && x.EnvVars == y.EnvVars &&
		x.WorkflowMode == y.WorkflowMode && slices.Equal(x.WorkflowSteps, y.WorkflowSteps) &&
		x.Shortcut == y.Shortcut && x.ShowTerminal == y.ShowTerminal && x.AllowRemote == y.AllowRemote &&
		x.SortOrder == y.SortOrder && x.ClickCount == y.ClickCount && x.LastClickedAt == y.LastClickedAt &&
		x.CreatedAt == y.CreatedAt && x.UpdatedAt == y.UpdatedAt
}

func newApp(service *launcher.LauncherService) (*app, error) {
	initial, err := service.GetState()
	if err != nil {
		return nil, err
	}
	a := &app{
		systemSettings: newSystemSettings(),
		backupBusy:     ui.NewSignal(false),
		pendingBackup:  ui.NewSignal[*launcher.Backup](nil),
		logHidden:      ui.NewSignal(false),
		service:        service,
		active:         true,
		state: ui.NewSignalFunc(initial, func(x, y launcher.AppState) bool {
			return slices.Equal(x.Groups, y.Groups) && slices.EqualFunc(x.Entries, y.Entries, entryEqual) && slices.Equal(x.Settings, y.Settings)
		}),
		group:        ui.NewSignal[int64](0),
		search:       ui.NewSignal(""),
		theme:        ui.NewSignal("system"),
		settingsOpen: ui.NewSignal(false),
		showUsage:    ui.NewSignal(true),
		showCounts:   ui.NewSignal(true),
		cardSize:     ui.NewSignal(1),
		viewMode:     ui.NewSignal("card"),
		order:        ui.NewSignal(0),
		logHeight:    ui.NewSignal(float32(192)),
		runs:         ui.NewSignalFunc(history{}, nil),
		current:      ui.NewSignal[int64](0),
		editEntry:    ui.NewSignal[*launcher.Entry](nil),
		editGroup:    ui.NewSignal[*launcher.Group](nil),
		confirm:      ui.NewSignal[*confirmation](nil),
		remote:       ui.NewSignal[*launcher.RemoteConsoleState](nil),
		devicesOpen:  ui.NewSignal(false),
		online:       ui.NewSignal(false),
		fileDragOver: ui.NewSignal(false),
		images:       map[[32]byte]*ui.Bitmap{},
		qrCache:      map[string]*ui.Bitmap{},
	}
	a.applyDisplay(initial.Settings)
	for _, p := range initial.Settings {
		switch p.Key {
		case "desktop.resident":
			a.resident.Set(p.Value == "true")
		case "desktop.shortcut":
			k, _ := ui.ParseKeyShortcut(p.Value)
			a.shortcut.Set(k)
		}
	}
	return a, nil
}

func (a *app) applyDisplay(settings []launcher.Setting) {
	for _, v := range settings {
		switch v.Key {
		case "desktop.theme":
			a.theme.Set(v.Value)
		case "desktop.showUsage":
			a.showUsage.Set(v.Value != "false")
		case "desktop.showCounts":
			a.showCounts.Set(v.Value != "false")
		case "desktop.cardSize":
			for i, size := range cardSizes {
				if size.key == v.Value {
					a.cardSize.Set(i)
				}
			}
		case "desktop.viewMode":
			if v.Value == "list" {
				a.viewMode.Set("list")
			} else {
				a.viewMode.Set("card")
			}
		case "desktop.sort":
			if v.Value == "frequency" {
				a.order.Set(1)
			} else {
				a.order.Set(0)
			}
		case "desktop.logHeight":
			if h, err := strconv.Atoi(v.Value); err == nil && h >= 100 && h <= 800 {
				a.logHeight.Set(float32(h))
			}
		}
	}
}

func Run(service *launcher.LauncherService) error {
	a, err := newApp(service)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	host := mygo.App
	host.SetName("Script Launcher")
	if !host.RequestSingleInstanceLock() {
		return nil
	}
	host.OnSecondInstance(func([]string, string) { a.showWindow() })
	host.OnActivate(func(visible bool) {
		if !visible {
			a.showWindow()
		}
	})
	host.OnWillQuit(func(*mygo.QuitEvent) { a.stopIntegrations() })
	host.OnDidBecomeActive(func() { a.active = true })
	host.OnDidResignActive(func() { a.active = false })
	host.OnNotificationClick(func(key string) {
		id := entryFromNotification(key)
		if id == 0 {
			return
		}
		a.showLog(id)
		a.showWindow()
	})
	host.WhenReady(func() {
		options := mygo.WindowOptions{Title: "Script Launcher", Width: 1180, Height: 760, MinWidth: 900, MinHeight: 600, Content: ui.View(a.view)}
		if runtime.GOOS == "darwin" {
			options.TitleBarStyle = mygo.TitleBarHiddenInset
			options.TitleBarHeight = 42
		}
		a.startIntegrations()
		options.Hidden = a.destroyTray != nil && host.WasOpenedAtLogin()
		a.window = mygo.NewWindow(options)
		a.window.OnClose(func(e *mygo.CloseEvent) {
			if !e.Quitting && a.destroyTray != nil {
				e.PreventDefault()
				a.window.Hide()
			}
		})
		a.window.OnClosed(func() { cancel(); a.cancelTrim() })
		a.window.OnHide(func() {
			clear(a.images)
			clear(vectors)
			a.scheduleTrim()
		})
		a.window.OnFocus(func() {
			a.login.Set(a.loginItems.OpenAtLogin())
			if a.ctx != nil {
				a.refresh()
			}
		})
		queue := &eventQueue{
			post: func(fn func()) {
				if ctx.Err() == nil {
					a.window.Update(fn)
				}
			},
			deliver: func(events []launcher.ExecutionEvent) {
				if ctx.Err() != nil {
					return
				}
				a.apply(events)
				for _, e := range events {
					if e.Kind == "started" {
						a.cancelTrim()
					}
					if e.Kind == "finished" {
						a.notify(ctx, e)
						a.scheduleTrim()
					}
				}
			},
		}
		service.OnExecution(queue.push)
	})
	return host.Run()
}

// MyGo releases temporary frame and text resources after two idle seconds.
// After a burst of tasks or hiding the window, return large unused Go heaps
// to the OS once. Don't run a GC loop while the launcher is idle.
func (a *app) cancelTrim() {
	if a.trimTimer != nil {
		a.trimTimer.Stop()
		a.trimTimer = nil
	}
}
func (a *app) scheduleTrim() {
	a.cancelTrim()
	for _, t := range a.runs.Peek() {
		if t.status == "running" {
			return
		}
	}
	a.trimTimer = time.AfterFunc(4*time.Second, func() {
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		if stats.HeapSys-stats.HeapReleased > 20<<20 {
			debug.FreeOSMemory()
		}
	})
}

func (a *app) report(err error) bool {
	if err != nil {
		if a.ctx != nil {
			a.ctx.Toast(err.Error())
		}
		return false
	}
	return true
}

func (a *app) refresh() {
	state, err := a.service.GetState()
	if !a.report(err) {
		return
	}
	if groupName(state.Groups, a.group.Peek()) == "" {
		a.group.Set(0)
	}
	a.state.Set(state)
	a.refreshTrayMenu()
	a.syncEntryShortcuts()
}

func (a *app) change(err error) bool {
	if !a.report(err) {
		return false
	}
	a.refresh()
	return true
}

func (a *app) view() {
	a.ctx = ui.Current()
	// The theme radius also reaches nested controls such as the shortcut recorder.
	light, dark := ui.LightTheme(), ui.DarkTheme()
	light.Radius, dark.Radius = 12, 12
	ui.Watch(a.theme.Get, func(mode, _ string) {
		switch mode {
		case "light":
			a.ctx.SetTheme(light)
		case "dark":
			a.ctx.SetTheme(dark)
		default:
			a.ctx.SetThemes(light, dark)
		}
	})
	ui.Watch(a.order.Get, func(v, prev int) {
		if v != prev {
			a.report(a.service.SetPreference("desktop.sort", []string{"group", "frequency"}[v]))
		}
	})
	ui.Watch(a.viewMode.Get, func(v, prev string) {
		if prev != "" && v != prev {
			a.report(a.service.SetPreference("desktop.viewMode", v))
		}
	})
	ui.Watch(a.logHeight.Get, func(v, prev float32) {
		if prev == 0 {
			return
		}
		cancel := a.ctx.After(300*time.Millisecond, func() { a.report(a.service.SetPreference("desktop.logHeight", strconv.Itoa(int(v)))) })
		ui.OnCleanup(cancel)
	})
	ui.Row().Style(fill, s.Background(canvas), s.TextColor(ink)).
		OnFileDragOver(func(over bool) { a.fileDragOver.Set(over) }).
		OnFileDrop(func(files []string) {
			a.fileDragOver.Set(false)
			a.handleDroppedFiles(files)
		}).Children(func() {
		a.sidebar()
		ui.Column().Style(flex, s.Height(s.Fill)).Children(func() {
			a.header()
			ui.SplitVertical(a.logHeight, a.library, a.console).Second().Collapsed(a.logHidden).Handle(10).Reset(192).Limits(ui.SplitLimits{FirstMin: 190, SecondMin: 100}).Style(flex)
		})
	})
	ui.DialogFor(a.editGroup, a.groupEditor)
	ui.DialogFor(a.editEntry, a.entryEditor)
	ui.DialogFor(a.confirm, a.confirmation)
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.openSettings)
	ui.Dialog(a.settingsOpen, a.settings)
	ui.DialogFor(a.remote, a.remoteEditor)
	ui.Dialog(a.devicesOpen, a.devicePanel)
	ui.DialogFor(a.pendingBackup, a.confirmImport)
}
