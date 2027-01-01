package desktop

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"scriptlauncher/internal/launcher"
)

func completion(e launcher.ExecutionEvent, foreground bool) (mygo.NotificationOptions, bool) {
	if foreground || e.Kind != "finished" || (e.Status != "success" && e.Status != "failed") || (e.External && e.Status == "success") {
		return mygo.NotificationOptions{}, false
	}
	name := strings.Join(strings.Fields(e.EntryName), " ")
	if name == "" {
		name = fmt.Sprintf("入口 %d", e.EntryID)
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80]) + "…"
	}
	group := "entry/" + strconv.FormatInt(e.EntryID, 10)
	n := mygo.NotificationOptions{ID: group + "/" + e.Timestamp, Group: group, Title: "任务执行成功", Body: fmt.Sprintf("%s · 用时 %.1f 秒。点击查看执行日志。", name, float64(e.DurationMS)/1000)}
	if e.Status == "failed" {
		n.Title = "任务执行失败"
		n.Body = fmt.Sprintf("%s · 退出码 %d。点击查看执行日志。", name, e.ExitCode)
	}
	return n, true
}

func entryFromNotification(id string) int64 {
	prefix, rest, ok := strings.Cut(id, "/")
	if !ok || prefix != "entry" {
		return 0
	}
	value, _, _ := strings.Cut(rest, "/")
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func (a *app) notify(ctx context.Context, e launcher.ExecutionEvent) {
	if a.window == nil || a.window.IsDestroyed() || ctx.Err() != nil {
		return
	}
	n, ok := completion(e, a.active && a.window.IsFocused() && !a.window.IsMinimized() && a.window.IsVisible())
	if !ok || !mygo.NotificationsSupported() {
		return
	}
	go func() {
		if err := mygo.NewNotification(n).ShowContext(ctx); err != nil && ctx.Err() == nil {
			log.Print("发送通知失败: ", err)
		}
	}()
}
