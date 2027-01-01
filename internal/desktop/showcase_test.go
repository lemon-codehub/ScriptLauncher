package desktop

import (
	"os"
	"testing"
	"time"

	"scriptlauncher/internal/launcher"
)

// Use the real views with a temporary database and fictional tasks. Never open
// the user's library, run a command or register shortcuts for marketing images.
func TestShowcase(t *testing.T) {
	if os.Getenv("LAUNCHER_SNAPSHOT_DIR") == "" {
		t.Skip("set LAUNCHER_SNAPSHOT_DIR to render the public screenshots")
	}
	a, w := testWindow(t)
	state := a.state.Peek()
	groups := []launcher.Group{
		{ID: 1, Name: "项目开发", Icon: "CodeXml"},
		{ID: 2, Name: "素材工坊", Icon: "Images"},
		{ID: 3, Name: "服务管理", Icon: "Server"},
		{ID: 4, Name: "日常工具", Icon: "Wrench"},
	}
	entries := []launcher.Entry{
		{ID: 1, GroupID: 1, Name: "启动开发环境", Icon: "Rocket", Color: "蓝色", Shortcut: "Alt+Shift+D", EntryKind: "workflow", WorkflowMode: "parallel", WorkflowSteps: []launcher.WorkflowStep{{EntryID: 9}, {EntryID: 10}}},
		{ID: 2, GroupID: 1, Name: "单元测试", Icon: "FlaskConical", Color: "紫色", ScriptPath: "pnpm", Arguments: "test", AllowRemote: true},
		{ID: 3, GroupID: 1, Name: "构建站点", Icon: "PackageCheck", Color: "青色", ScriptPath: "pnpm", Arguments: "build"},
		{ID: 4, GroupID: 1, Name: "发布预览", Icon: "CloudUpload", Color: "橙色", Shortcut: "Alt+Shift+P", EntryKind: "workflow", WorkflowMode: "sequential", WorkflowSteps: []launcher.WorkflowStep{{EntryID: 2}, {EntryID: 3}, {EntryID: 11}}},
		{ID: 5, GroupID: 2, Name: "批量压缩图片", Icon: "Images", Color: "粉色", ScriptPath: "python3", Arguments: "optimize.py", AllowRemote: true},
		{ID: 6, GroupID: 2, Name: "生成视频封面", Icon: "Film", Color: "靛蓝", ScriptPath: "python3", Arguments: "thumbnail.py"},
		{ID: 7, GroupID: 2, Name: "同步素材库", Icon: "FolderSync", Color: "绿色", ScriptPath: "sh", Arguments: "sync.sh", AllowRemote: true},
		{ID: 8, GroupID: 2, Name: "打包交付文件", Icon: "FileArchive", Color: "红色", ScriptPath: "zip -r delivery.zip assets", InlineScript: true},
		{ID: 9, GroupID: 3, Name: "前端服务", Icon: "Globe", ScriptPath: "pnpm", Arguments: "dev"},
		{ID: 10, GroupID: 3, Name: "接口服务", Icon: "Server", ScriptPath: "go", Arguments: "run ./cmd/api"},
		{ID: 11, GroupID: 3, Name: "部署预览站", Icon: "CloudUpload", ScriptPath: "pnpm", Arguments: "deploy:preview"},
		{ID: 12, GroupID: 4, Name: "归档文档", Icon: "BookOpen", ScriptPath: "sh", Arguments: "archive.sh"},
	}
	for i, n := range []int64{86, 42, 37, 18, 53, 25, 31, 12, 41, 32, 18, 7} {
		entries[i].ClickCount = n
	}
	state.Groups, state.Entries = groups, entries
	a.state.Set(state)
	a.runs.Set(history{
		{id: 1, name: entries[0].Name, status: "running", log: "=== 工作流开始（并行 · 共 2 步） ===\n[前端服务] 已启动\n[接口服务] 已启动\n[前端服务] Vite ready in 286 ms\n[接口服务] GET /api/projects   200 OK   12 ms\n[前端服务] 页面已更新 · Dashboard.tsx"},
		{id: 2, name: entries[1].Name, status: "success", log: "$ pnpm test\n\n ✓  projects.test.ts   (12 tests)\n ✓  shortcuts.test.ts  (18 tests)\n ✓  workflows.test.ts  (12 tests)\n\n Test Files  3 passed (3)\n      Tests  42 passed (42)\n\n成功 · 退出码 0 · 1.26 秒"},
		{id: 5, name: entries[4].Name, status: "success", log: "已处理 36 张图片"},
	})
	a.current.Set(1)
	w.Resize(1140, 640)
	w.SetScale(2)
	capture := func(name string) { w.Advance(time.Second); snapshot(t, w, name) }
	capture("mygo-desktop")
	w.Resize(960, 750)
	a.editEntry.Set(&entries[3])
	capture("mygo-editor")
	a.editEntry.Set(nil)
	w.Resize(1100, 686)
	w.SetDark(true)
	a.group.Set(1)
	a.viewMode.Set("list")
	a.current.Set(2)
	a.logHeight.Set(283)
	capture("mygo-dark")
}
