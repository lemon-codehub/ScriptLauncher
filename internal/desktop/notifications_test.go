package desktop

import (
	"scriptlauncher/internal/launcher"
	"strings"
	"testing"
)

func TestNotificationPolicy(t *testing.T) {
	for _, status := range []string{"running", "stopped", "success", "failed"} {
		e := launcher.ExecutionEvent{Kind: "finished", EntryName: "测试部署", EntryID: 42, ExitCode: 7, Status: status}
		if _, ok := completion(e, true); ok {
			t.Fatal("foreground notification")
		}
		n, ok := completion(e, false)
		if ok != (status == "success" || status == "failed") {
			t.Fatal(status)
		}
		if ok && (entryFromNotification(n.ID) != 42 || !strings.Contains(n.Body, e.EntryName)) {
			t.Fatal(n)
		}
		if status == "failed" && !strings.Contains(n.Body, "退出码 7") {
			t.Fatal(n)
		}
		e.External = true
		if _, ok := completion(e, false); ok != (status == "failed") {
			t.Fatal("terminal", status)
		}
	}
	for _, id := range []string{"", "other/42", "entry/invalid", "entry/-42"} {
		if entryFromNotification(id) != 0 {
			t.Fatal(id)
		}
	}
}
