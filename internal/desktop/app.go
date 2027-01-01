package desktop

import (
	"context"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"scriptlauncher/internal/launcher"
)

type app struct {
	service       *launcher.LauncherService
	window        *mygo.Window
	active        bool
	ctx           *ui.Context
	state         *ui.Signal[launcher.AppState]
	group         *ui.Signal[int64]
	search, theme *ui.Signal[string]
	order         *ui.Signal[int]
	logHeight     *ui.Signal[float32]
	logHidden     *ui.Signal[bool]
	runs          *ui.Signal[history]
	current       *ui.Signal[int64]
	editEntry     *ui.Signal[*launcher.Entry]
	editGroup     *ui.Signal[*launcher.Group]
	confirm       *ui.Signal[*confirmation]
	remote        *ui.Signal[*launcher.RemoteConsoleState]
	online        *ui.Signal[bool]
	images        map[string]*ui.Bitmap
}

func newApp(service *launcher.LauncherService) (*app, error) {
	initial, err := service.GetState()
	if err != nil {
		return nil, err
	}
	prefs := map[string]string{}
	for _, v := range initial.Settings {
		prefs[v.Key] = v.Value
	}
	sort := 0
	if prefs["desktop.sort"] == "frequency" {
		sort = 1
	}
	height, err := strconv.Atoi(prefs["desktop.logHeight"])
	if err != nil || height < 100 || height > 800 {
		height = 192
	}
	return &app{
		logHidden: ui.NewSignal(false),
		service:   service,
		active:    true,
		state:     ui.NewSignalFunc(initial, nil),
		group:     ui.NewSignal[int64](0),
		search:    ui.NewSignal(""),
		theme:     ui.NewSignal(prefs["desktop.theme"]),
		order:     ui.NewSignal(sort),
		logHeight: ui.NewSignal(float32(height)),
		runs:      ui.NewSignalFunc(history{}, nil),
		current:   ui.NewSignal[int64](0),
		editEntry: ui.NewSignal[*launcher.Entry](nil),
		editGroup: ui.NewSignal[*launcher.Group](nil),
		confirm:   ui.NewSignal[*confirmation](nil),
		remote:    ui.NewSignal[*launcher.RemoteConsoleState](nil),
		online:    ui.NewSignal(false),
		images:    map[string]*ui.Bitmap{},
	}, nil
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
	host.OnDidBecomeActive(func() { a.active = true })
	host.OnDidResignActive(func() { a.active = false })
	host.OnNotificationClick(func(key string) {
		id := entryFromNotification(key)
		if id == 0 {
			return
		}
		a.showLog(id)
		if a.window != nil {
			a.window.Show()
			if a.window.IsMinimized() {
				a.window.Restore()
			}
			a.window.Focus()
		}
	})
	host.WhenReady(func() {
		options := mygo.WindowOptions{Title: "Script Launcher", Width: 1180, Height: 760, MinWidth: 900, MinHeight: 600, Content: ui.View(a.view)}
		if runtime.GOOS == "darwin" {
			options.TitleBarStyle = mygo.TitleBarHiddenInset
			options.TitleBarHeight = 42
		}
		a.window = mygo.NewWindow(options)
		a.window.OnClosed(cancel)
		a.window.OnFocus(func() {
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
					if e.Kind == "finished" {
						a.notify(ctx, e)
					}
				}
			},
		}
		service.OnExecution(queue.push)
	})
	return host.Run()
}

func (a *app) report(err error) bool {
	if err != nil {
		a.ctx.Toast(err.Error())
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
	ui.Watch(a.theme.Get, func(mode, _ string) {
		switch mode {
		case "light":
			a.ctx.SetTheme(ui.LightTheme())
		case "dark":
			a.ctx.SetTheme(ui.DarkTheme())
		default:
			a.ctx.SetTheme(nil)
		}
	})
	ui.Watch(a.order.Get, func(v, prev int) {
		if v != prev {
			a.report(a.service.SetPreference("desktop.sort", []string{"group", "frequency"}[v]))
		}
	})
	ui.Watch(a.logHeight.Get, func(v, prev float32) {
		if prev == 0 {
			return
		}
		cancel := a.ctx.After(300*time.Millisecond, func() { a.report(a.service.SetPreference("desktop.logHeight", strconv.Itoa(int(v)))) })
		ui.OnCleanup(cancel)
	})
	ui.Row().Style(fill, s.Background(canvas), s.TextColor(ink)).Children(func() {
		a.sidebar()
		ui.Column().Style(flex, s.Height(s.Fill)).Children(func() {
			a.header()
			ui.SplitVertical(a.logHeight, a.library, a.console).Second().Collapsed(a.logHidden).Handle(10).Reset(192).Limits(ui.SplitLimits{FirstMin: 190, SecondMin: 100}).Style(flex)
		})
	})
	ui.DialogFor(a.editGroup, a.groupEditor)
	ui.DialogFor(a.editEntry, a.entryEditor)
	ui.DialogFor(a.confirm, a.confirmation)
	ui.DialogFor(a.remote, a.remoteEditor)
}
