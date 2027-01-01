package launcher

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const maxWorkflowDepth = 8

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

func loadAllWorkflowSteps(db queryer) (map[int64][]WorkflowStep, error) {
	rows, err := db.Query(`
		SELECT workflow_id, step_entry_id, continue_on_error
		FROM workflow_steps
		ORDER BY workflow_id, step_order
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64][]WorkflowStep{}
	for rows.Next() {
		var workflowID, stepEntryID int64
		var continueOnError bool
		if err := rows.Scan(&workflowID, &stepEntryID, &continueOnError); err != nil {
			return nil, err
		}
		result[workflowID] = append(result[workflowID], WorkflowStep{
			EntryID:         stepEntryID,
			ContinueOnError: continueOnError,
		})
	}
	return result, rows.Err()
}

func loadWorkflowSteps(db queryer, workflowID int64) ([]WorkflowStep, error) {
	rows, err := db.Query(`
		SELECT step_entry_id, continue_on_error
		FROM workflow_steps
		WHERE workflow_id = ?
		ORDER BY step_order
	`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var steps []WorkflowStep
	for rows.Next() {
		var step WorkflowStep
		if err := rows.Scan(&step.EntryID, &step.ContinueOnError); err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, rows.Err()
}

func replaceWorkflowSteps(tx *sql.Tx, workflowID int64, steps []WorkflowStep) error {
	if _, err := tx.Exec("DELETE FROM workflow_steps WHERE workflow_id = ?", workflowID); err != nil {
		return err
	}
	for index, step := range steps {
		if _, err := tx.Exec(`
			INSERT INTO workflow_steps(workflow_id, step_order, step_entry_id, continue_on_error)
			VALUES(?, ?, ?, ?)
		`, workflowID, index, step.EntryID, step.ContinueOnError); err != nil {
			return err
		}
	}
	return nil
}

// ReferencingWorkflows returns workflow entries that reference the given entry ID.
func (s *LauncherService) ReferencingWorkflows(entryID int64) ([]Entry, error) {
	rows, err := s.db.Query(`
		SELECT DISTINCT entries.id
		FROM workflow_steps
		JOIN entries ON entries.id = workflow_steps.workflow_id
		WHERE workflow_steps.step_entry_id = ?
		ORDER BY entries.sort_order, entries.id
	`, entryID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	workflows := make([]Entry, 0, len(ids))
	for _, id := range ids {
		entry, err := s.getEntry(id)
		if err != nil {
			return nil, err
		}
		workflows = append(workflows, entry)
	}
	return workflows, nil
}

func (s *LauncherService) validateWorkflowSteps(selfID int64, steps []WorkflowStep) error {
	if len(steps) == 0 {
		return errors.New("组合工作流至少需要添加一个步骤")
	}
	allSteps, err := loadAllWorkflowSteps(s.db)
	if err != nil {
		return err
	}
	for _, step := range steps {
		if step.EntryID <= 0 {
			return errors.New("工作流步骤无效")
		}
		if selfID > 0 && step.EntryID == selfID {
			return errors.New("组合工作流不能引用自身")
		}
		if _, err := s.getEntry(step.EntryID); err != nil {
			return fmt.Errorf("工作流引用的步骤不存在（ID: %d）", step.EntryID)
		}
	}
	if selfID > 0 {
		allSteps[selfID] = steps
		if hasWorkflowCycle(selfID, allSteps) {
			return errors.New("组合工作流存在循环引用，请调整步骤")
		}
	}
	return nil
}

func hasWorkflowCycle(startID int64, graph map[int64][]WorkflowStep) bool {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	color := map[int64]int{}
	var dfs func(id int64) bool
	dfs = func(id int64) bool {
		color[id] = visiting
		for _, step := range graph[id] {
			switch color[step.EntryID] {
			case visiting:
				return true
			case unvisited:
				if dfs(step.EntryID) {
					return true
				}
			}
		}
		color[id] = visited
		return false
	}
	return dfs(startID)
}

// EntrySupportsRemote reports whether an entry (including all steps of a workflow)
// can safely run in the remote console.
func (s *LauncherService) EntrySupportsRemote(entry Entry) bool {
	return s.entrySupportsRemoteDepth(entry, map[int64]bool{})
}

func (s *LauncherService) entrySupportsRemoteDepth(entry Entry, seen map[int64]bool) bool {
	if !entry.IsWorkflow() {
		return SupportsRemoteExecutionFor(entry.ScriptPath, entry.ShowTerminal, entry.InlineScript)
	}
	if len(entry.WorkflowSteps) == 0 || seen[entry.ID] {
		return false
	}
	if entry.ID > 0 {
		seen[entry.ID] = true
		defer delete(seen, entry.ID)
	}
	for _, step := range entry.WorkflowSteps {
		child, err := s.getEntry(step.EntryID)
		if err != nil || !s.entrySupportsRemoteDepth(child, seen) {
			return false
		}
	}
	return true
}

func workflowStepsSignature(steps []WorkflowStep) string {
	var b strings.Builder
	for i, step := range steps {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d:%t", step.EntryID, step.ContinueOnError)
	}
	return b.String()
}

type stepOutcome struct {
	status     string
	exitCode   int
	errText    string
	durationMS int64
}

func (s *LauncherService) executeWorkflow(
	workflow Entry,
	running *runningExecution,
	emit func(ExecutionEvent),
	remote *remoteListener,
	output *tailBuffer,
) (status string, exitCode int, message string, errText string) {
	if len(workflow.WorkflowSteps) == 0 {
		return "failed", -1, "工作流没有可执行步骤", "组合工作流没有配置任何步骤"
	}
	mode := workflow.WorkflowMode
	if mode == "" {
		mode = WorkflowModeSequential
	}
	modeLabel := "串行"
	if mode == WorkflowModeParallel {
		modeLabel = "并行"
	}

	writeSystem := func(text string) {
		_, _ = output.Write([]byte(text))
		emit(ExecutionEvent{
			EntryID:   workflow.ID,
			EntryName: workflow.Name,
			Kind:      "output",
			Stream:    "system",
			Text:      text,
			Status:    "running",
			Timestamp: nowString(),
		})
	}

	writeSystem(fmt.Sprintf("=== 工作流开始（%s · 共 %d 步） ===\n", modeLabel, len(workflow.WorkflowSteps)))

	if mode == WorkflowModeParallel {
		return s.executeWorkflowParallel(workflow, running, emit, remote, output, writeSystem)
	}
	return s.executeWorkflowSequential(workflow, running, emit, remote, output, writeSystem, 0)
}

func (s *LauncherService) executeWorkflowSequential(
	workflow Entry,
	running *runningExecution,
	emit func(ExecutionEvent),
	remote *remoteListener,
	output *tailBuffer,
	writeSystem func(string),
	depth int,
) (status string, exitCode int, message string, errText string) {
	if depth > maxWorkflowDepth {
		return "failed", -1, "工作流嵌套过深", "工作流嵌套层级超过限制"
	}
	total := len(workflow.WorkflowSteps)
	ignoredFailures := 0
	for index, step := range workflow.WorkflowSteps {
		if running.wasStopRequested() || s.isClosing() || (remote != nil && remote.closed.Load()) {
			return "stopped", -1, "运行已终止", ""
		}
		child, err := s.getEntry(step.EntryID)
		if err != nil {
			msg := fmt.Sprintf("步骤 [%d/%d] 不存在（ID: %d）", index+1, total, step.EntryID)
			writeSystem(msg + "\n")
			if step.ContinueOnError {
				ignoredFailures++
				continue
			}
			return "failed", -1, "执行失败", msg
		}
		writeSystem(fmt.Sprintf("\n--- [%d/%d] %s ---\n", index+1, total, child.Name))
		outcome := s.runWorkflowStep(workflow, child, "", running, emit, remote, output, depth+1)
		writeSystem(fmt.Sprintf("\n--- [%d/%d] %s 结束（%s · 退出码 %d · %.2f 秒） ---\n",
			index+1, total, child.Name, workflowStatusText(outcome.status), outcome.exitCode, float64(outcome.durationMS)/1000))

		if outcome.status == "stopped" || running.wasStopRequested() {
			return "stopped", outcome.exitCode, "运行已终止", ""
		}
		if outcome.status != "success" {
			if step.ContinueOnError {
				ignoredFailures++
				writeSystem(fmt.Sprintf("步骤 [%d/%d] 失败，按配置继续执行后续步骤。\n", index+1, total))
				continue
			}
			return "failed", outcome.exitCode, "执行失败", fmt.Sprintf("步骤「%s」失败：%s", child.Name, outcome.errText)
		}
	}
	if ignoredFailures > 0 {
		writeSystem(fmt.Sprintf("\n=== 工作流完成（共 %d 步，已忽略 %d 个失败步骤） ===\n", total, ignoredFailures))
	} else {
		writeSystem(fmt.Sprintf("\n=== 工作流全部完成（共 %d 步） ===\n", total))
	}
	return "success", 0, "执行成功", ""
}

func (s *LauncherService) executeWorkflowParallel(
	workflow Entry,
	running *runningExecution,
	emit func(ExecutionEvent),
	remote *remoteListener,
	output *tailBuffer,
	writeSystem func(string),
) (status string, exitCode int, message string, errText string) {
	total := len(workflow.WorkflowSteps)
	outcomes := make([]stepOutcome, total)
	names := make([]string, total)

	var wg sync.WaitGroup
	for index, step := range workflow.WorkflowSteps {
		idx := index
		st := step
		wg.Add(1)
		go func() {
			defer wg.Done()
			if running.wasStopRequested() || s.isClosing() || (remote != nil && remote.closed.Load()) {
				outcomes[idx] = stepOutcome{status: "stopped", exitCode: -1}
				return
			}
			child, err := s.getEntry(st.EntryID)
			if err != nil {
				names[idx] = fmt.Sprintf("#%d", st.EntryID)
				outcomes[idx] = stepOutcome{status: "failed", exitCode: -1, errText: err.Error()}
				writeSystem(fmt.Sprintf("[%s] 步骤不存在：%v\n", names[idx], err))
				return
			}
			names[idx] = child.Name
			writeSystem(fmt.Sprintf("[%s] 已启动\n", child.Name))
			outcome := s.runWorkflowStep(workflow, child, "["+child.Name+"] ", running, emit, remote, output, 1)
			outcomes[idx] = outcome
			writeSystem(fmt.Sprintf("[%s] 已结束（%s · 退出码 %d · %.2f 秒）\n",
				child.Name, workflowStatusText(outcome.status), outcome.exitCode, float64(outcome.durationMS)/1000))
		}()
	}
	wg.Wait()

	if running.wasStopRequested() {
		return "stopped", -1, "运行已终止", ""
	}
	var failed []string
	firstExit := 0
	for i, outcome := range outcomes {
		if outcome.status == "stopped" {
			return "stopped", outcome.exitCode, "运行已终止", ""
		}
		if outcome.status != "success" && !workflow.WorkflowSteps[i].ContinueOnError {
			failed = append(failed, names[i])
			if firstExit == 0 {
				firstExit = outcome.exitCode
			}
		}
	}
	if len(failed) > 0 {
		if firstExit == 0 {
			firstExit = 1
		}
		return "failed", firstExit, "执行失败", "以下并行步骤失败：" + strings.Join(failed, "、")
	}
	writeSystem(fmt.Sprintf("\n=== 并行工作流全部完成（共 %d 步） ===\n", total))
	return "success", 0, "执行成功", ""
}

func (s *LauncherService) runWorkflowStep(
	workflow Entry,
	child Entry,
	prefix string,
	running *runningExecution,
	emit func(ExecutionEvent),
	remote *remoteListener,
	output *tailBuffer,
	depth int,
) stepOutcome {
	started := time.Now()
	if child.IsWorkflow() {
		if depth > maxWorkflowDepth {
			return stepOutcome{status: "failed", exitCode: -1, errText: "工作流嵌套层级超过限制", durationMS: time.Since(started).Milliseconds()}
		}
		writeSystem := func(text string) {
			if prefix != "" {
				text = prefix + text
			}
			_, _ = output.Write([]byte(text))
			emit(ExecutionEvent{
				EntryID: workflow.ID, EntryName: workflow.Name,
				Kind: "output", Stream: "system", Text: text, Status: "running", Timestamp: nowString(),
			})
		}
		var st string
		var code int
		var errText string
		if child.WorkflowMode == WorkflowModeParallel {
			st, code, _, errText = s.executeWorkflowParallel(child, running, emit, remote, output, writeSystem)
		} else {
			st, code, _, errText = s.executeWorkflowSequential(child, running, emit, remote, output, writeSystem, depth)
		}
		return stepOutcome{status: st, exitCode: code, errText: errText, durationMS: time.Since(started).Milliseconds()}
	}

	if remote != nil && !SupportsRemoteExecutionFor(child.ScriptPath, child.ShowTerminal, child.InlineScript) {
		return stepOutcome{status: "failed", exitCode: -1, errText: "步骤不支持远程执行", durationMS: time.Since(started).Milliseconds()}
	}
	customEnv, err := ParseEnvVars(child.EnvVars)
	if err != nil {
		return stepOutcome{status: "failed", exitCode: -1, errText: err.Error(), durationMS: time.Since(started).Milliseconds()}
	}
	cmd, err := prepareCommand(child)
	if err != nil {
		return stepOutcome{status: "failed", exitCode: -1, errText: err.Error(), durationMS: time.Since(started).Milliseconds()}
	}

	if child.ShowTerminal {
		if err := launchInTerminal(cmd, customEnv); err != nil {
			return stepOutcome{status: "failed", exitCode: -1, errText: err.Error(), durationMS: time.Since(started).Milliseconds()}
		}
		text := prefix + "已在系统终端中启动，后续输出请在终端窗口中查看。\n"
		_, _ = output.Write([]byte(text))
		emit(ExecutionEvent{
			EntryID: workflow.ID, EntryName: workflow.Name,
			Kind: "output", Stream: "system", Text: text, Status: "running", Timestamp: nowString(),
		})
		return stepOutcome{status: "success", exitCode: 0, durationMS: time.Since(started).Milliseconds()}
	}

	stdoutWriter := newStepStreamWriter(workflow.ID, workflow.Name, "stdout", prefix, output, emit)
	stderrWriter := newStepStreamWriter(workflow.ID, workflow.Name, "stderr", prefix, output, emit)
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter

	childRun, err := s.startWorkflowChild(running, cmd, emit, remote)
	if err != nil {
		if errors.Is(err, errExecutionCancelled) {
			return stepOutcome{status: "stopped", exitCode: -1, durationMS: time.Since(started).Milliseconds()}
		}
		return stepOutcome{status: "failed", exitCode: -1, errText: err.Error(), durationMS: time.Since(started).Milliseconds()}
	}

	waitErr := cmd.Wait()
	stdoutWriter.Flush()
	stderrWriter.Flush()
	running.finishChild(childRun)

	dur := time.Since(started).Milliseconds()
	if running.wasStopRequested() {
		code := -1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		}
		return stepOutcome{status: "stopped", exitCode: code, durationMS: dur}
	}
	if waitErr != nil {
		code := -1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		}
		return stepOutcome{status: "failed", exitCode: code, errText: waitErr.Error(), durationMS: dur}
	}
	return stepOutcome{status: "success", exitCode: 0, durationMS: dur}
}

func workflowStatusText(status string) string {
	switch status {
	case "success":
		return "成功"
	case "stopped":
		return "已终止"
	default:
		return "失败"
	}
}

type stepStreamWriter struct {
	entryID   int64
	entryName string
	stream    string
	prefix    string
	output    *tailBuffer
	emit      func(ExecutionEvent)
	mu        sync.Mutex
	pending   bytes.Buffer
}

func newStepStreamWriter(entryID int64, entryName, stream, prefix string, output *tailBuffer, emit func(ExecutionEvent)) *stepStreamWriter {
	return &stepStreamWriter{
		entryID: entryID, entryName: entryName, stream: stream, prefix: prefix, output: output, emit: emit,
	}
}

func (w *stepStreamWriter) Write(chunk []byte) (int, error) {
	if len(chunk) == 0 {
		return 0, nil
	}
	if w.prefix == "" {
		_, _ = w.output.Write(chunk)
		if w.emit != nil {
			w.emit(ExecutionEvent{
				EntryID: w.entryID, EntryName: w.entryName,
				Kind: "output", Stream: w.stream, Text: string(chunk), Status: "running", Timestamp: nowString(),
			})
		}
		return len(chunk), nil
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending.Write(chunk)
	var out strings.Builder
	for {
		data := w.pending.Bytes()
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		line := string(data[:idx+1])
		w.pending.Next(idx + 1)
		out.WriteString(w.prefix)
		out.WriteString(line)
	}
	if out.Len() > 0 {
		text := out.String()
		_, _ = w.output.Write([]byte(text))
		if w.emit != nil {
			w.emit(ExecutionEvent{
				EntryID: w.entryID, EntryName: w.entryName,
				Kind: "output", Stream: w.stream, Text: text, Status: "running", Timestamp: nowString(),
			})
		}
	}
	return len(chunk), nil
}

func (w *stepStreamWriter) Flush() {
	if w.prefix == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending.Len() == 0 {
		return
	}
	text := w.prefix + w.pending.String() + "\n"
	w.pending.Reset()
	_, _ = w.output.Write([]byte(text))
	if w.emit != nil {
		w.emit(ExecutionEvent{
			EntryID: w.entryID, EntryName: w.entryName,
			Kind: "output", Stream: w.stream, Text: text, Status: "running", Timestamp: nowString(),
		})
	}
}

var _ io.Writer = (*stepStreamWriter)(nil)
