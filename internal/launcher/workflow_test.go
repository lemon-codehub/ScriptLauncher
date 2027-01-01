package launcher

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWorkflowSequentialAbortAndContinueOnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses POSIX shell")
	}
	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	gid := state.Groups[0].ID

	stepOK, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "步骤一", ScriptPath: "echo STEP_ONE", InlineScript: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	stepFail, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "步骤二", ScriptPath: "echo STEP_FAIL; exit 7", InlineScript: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	stepAfter, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "步骤三", ScriptPath: "echo STEP_THREE", InlineScript: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Sequential fail-fast aborts before step 3
	wfAbort, err := service.CreateEntry(EntryInput{
		GroupID:      gid,
		Name:         "发布流水线",
		EntryKind:    EntryKindWorkflow,
		WorkflowMode: WorkflowModeSequential,
		WorkflowSteps: []WorkflowStep{
			{EntryID: stepOK.ID},
			{EntryID: stepFail.ID},
			{EntryID: stepAfter.ID},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := service.ExecuteEntry(wfAbort.ID)
	if res.Status != "failed" || res.ExitCode != 7 || !strings.Contains(res.Output, "STEP_ONE") || !strings.Contains(res.Output, "STEP_FAIL") || strings.Contains(res.Output, "STEP_THREE") {
		t.Fatalf("unexpected fail-fast workflow result: %+v", res)
	}

	// ContinueOnError runs step 3 even when step 2 fails
	wfContinue, err := service.CreateEntry(EntryInput{
		GroupID:      gid,
		Name:         "容错流水线",
		EntryKind:    EntryKindWorkflow,
		WorkflowMode: WorkflowModeSequential,
		WorkflowSteps: []WorkflowStep{
			{EntryID: stepOK.ID, ContinueOnError: true},
			{EntryID: stepFail.ID, ContinueOnError: true},
			{EntryID: stepAfter.ID, ContinueOnError: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	res = service.ExecuteEntry(wfContinue.ID)
	if res.Status != "success" || !strings.Contains(res.Output, "STEP_ONE") || !strings.Contains(res.Output, "STEP_THREE") {
		t.Fatalf("unexpected continue-on-error workflow result: %+v", res)
	}
}

func TestWorkflowParallelExecutionAndStopAllChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses POSIX shell")
	}
	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	gid := state.Groups[0].ID

	svcA, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "前端服务", ScriptPath: "echo FRONTEND_READY; sleep 20", InlineScript: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svcB, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "后端服务", ScriptPath: "echo BACKEND_READY; sleep 20", InlineScript: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wf, err := service.CreateEntry(EntryInput{
		GroupID:      gid,
		Name:         "一键启动全栈",
		EntryKind:    EntryKindWorkflow,
		WorkflowMode: WorkflowModeParallel,
		WorkflowSteps: []WorkflowStep{
			{EntryID: svcA.ID},
			{EntryID: svcB.ID},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	events := make(chan ExecutionEvent, 64)
	service.OnExecution(func(e ExecutionEvent) { events <- e })
	if err := service.StartEntry(wf.ID); err != nil {
		t.Fatal(err)
	}

	var combined strings.Builder
	deadline := time.After(5 * time.Second)
	for !(strings.Contains(combined.String(), "[前端服务] FRONTEND_READY") && strings.Contains(combined.String(), "[后端服务] BACKEND_READY")) {
		select {
		case ev := <-events:
			combined.WriteString(ev.Text)
		case <-deadline:
			t.Fatalf("timed out waiting for parallel outputs, got:\n%s", combined.String())
		}
	}

	if err := service.StopEntry(wf.ID); err != nil {
		t.Fatalf("StopEntry(workflow): %v", err)
	}

	deadline = time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Kind == "finished" {
				if ev.Status != "stopped" {
					t.Fatalf("expected stopped status, got %+v", ev)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for workflow stop finish event")
		}
	}
}

func TestWorkflowCycleDetectionShortcutUniquenessBackupAndRemote(t *testing.T) {
	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	gid := state.Groups[0].ID

	cmd, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "基础命令", ScriptPath: "echo ok", InlineScript: true, Shortcut: "Alt+Shift+1",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Duplicate shortcut rejected
	if _, err := service.CreateEntry(EntryInput{
		GroupID: gid, Name: "冲突命令", ScriptPath: "echo dup", InlineScript: true, Shortcut: "alt+shift+1",
	}); err == nil {
		t.Fatal("expected shortcut conflict error")
	}

	wfA, err := service.CreateEntry(EntryInput{
		GroupID:       gid,
		Name:          "工作流 A",
		EntryKind:     EntryKindWorkflow,
		WorkflowMode:  WorkflowModeSequential,
		WorkflowSteps: []WorkflowStep{{EntryID: cmd.ID}},
		Shortcut:      "Alt+Shift+2",
		AllowRemote:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wfB, err := service.CreateEntry(EntryInput{
		GroupID:       gid,
		Name:          "工作流 B",
		EntryKind:     EntryKindWorkflow,
		WorkflowMode:  WorkflowModeSequential,
		WorkflowSteps: []WorkflowStep{{EntryID: wfA.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Cycle A -> B -> A must be rejected
	if _, err := service.UpdateEntry(wfA.ID, EntryInput{
		GroupID:       gid,
		Name:          "工作流 A",
		EntryKind:     EntryKindWorkflow,
		WorkflowMode:  WorkflowModeSequential,
		WorkflowSteps: []WorkflowStep{{EntryID: wfB.ID}},
	}); err == nil {
		t.Fatal("expected cycle detection error")
	}

	// ReferencingWorkflows reports wfA
	refs, err := service.ReferencingWorkflows(cmd.ID)
	if err != nil || len(refs) != 1 || refs[0].ID != wfA.ID {
		t.Fatalf("unexpected referencing workflows: %+v, %v", refs, err)
	}

	// Duplicate resets shortcut and allowRemote while keeping steps
	dup, err := service.DuplicateEntry(wfA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !dup.IsWorkflow() || len(dup.WorkflowSteps) != 1 || dup.Shortcut != "" || dup.AllowRemote {
		t.Fatalf("unexpected workflow duplicate: %+v", dup)
	}

	// Remote tasks exposes workflow metadata
	listener := &remoteListener{
		host:     "100.101.102.103:8787",
		subnet:   tailscaleIPv4,
		endpoint: RemoteEndpoint{URL: "http://100.101.102.103:8787", AccessCode: "wf-code"},
	}
	handler := service.remoteHandler(listener)
	req := httptest.NewRequest("GET", listener.endpoint.URL+"/api/tasks", nil)
	req.RemoteAddr = "100.101.102.104:12345"
	req.Header.Set("Authorization", "Bearer wf-code")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("remote tasks failed: %d %s", rec.Code, rec.Body.String())
	}
	var tasks []remoteTask
	if err := json.Unmarshal(rec.Body.Bytes(), &tasks); err != nil || len(tasks) != 1 || tasks[0].EntryKind != EntryKindWorkflow || tasks[0].StepCount != 1 {
		t.Fatalf("unexpected remote workflow tasks: %s (%v)", rec.Body.String(), err)
	}

	// Backup round-trip preserves workflows and strips shortcuts
	backupPath := filepath.Join(t.TempDir(), "workflow-backup.json")
	if err := service.ExportBackup(backupPath); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBackup(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	target := newTestService(t)
	added, err := target.MergeBackup(b)
	if err != nil || added != 4 {
		t.Fatalf("MergeBackup added %d, err %v", added, err)
	}
	targetState, err := target.GetState()
	if err != nil {
		t.Fatal(err)
	}
	wfFound := false
	for _, entry := range targetState.Entries {
		if entry.Shortcut != "" {
			t.Fatalf("backup should strip entry shortcut: %+v", entry)
		}
		if entry.Name == "工作流 B" && entry.IsWorkflow() && len(entry.WorkflowSteps) == 1 {
			wfFound = true
		}
	}
	if !wfFound {
		t.Fatalf("nested workflow lost after backup merge: %+v", targetState.Entries)
	}

	// CLI workflow creation and run
	cliDir := t.TempDir()
	open := func() (*LauncherService, error) { return NewLauncherServiceAt(filepath.Join(cliDir, "cli-wf.db")) }
	var out, errOut bytes.Buffer
	if code := RunCLI([]string{"add", "--name", "步骤A", "--group", "开发", "--inline", "--", "echo A"}, &out, &errOut, open); code != 0 {
		t.Fatalf("cli add step failed: %s", errOut.String())
	}
	var addStep struct{ Entry Entry }
	_ = json.Unmarshal(out.Bytes(), &addStep)
	out.Reset()
	errOut.Reset()
	if code := RunCLI([]string{
		"add", "--name", "CLI工作流", "--group", "开发", "--workflow", "--workflow-mode", "sequential",
		"--step", strconv.FormatInt(addStep.Entry.ID, 10),
	}, &out, &errOut, open); code != 0 {
		t.Fatalf("cli add workflow failed: %s", errOut.String())
	}
	if !strings.Contains(out.String(), `"entryKind":"workflow"`) {
		t.Fatalf("expected workflow JSON, got: %s", out.String())
	}
}
