package launcher

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/shlex"
)

const maxExecutionOutput = 12 * 1024

type runningChild struct {
	cmd  *exec.Cmd
	done chan struct{}
}

type runningExecution struct {
	cmd      *exec.Cmd
	done     chan struct{}
	emit     func(ExecutionEvent)
	children map[*runningChild]struct{}

	mu            sync.Mutex
	stopRequested bool
}

func (execution *runningExecution) requestStop() {
	execution.mu.Lock()
	execution.stopRequested = true
	execution.mu.Unlock()
}

func (execution *runningExecution) wasStopRequested() bool {
	execution.mu.Lock()
	defer execution.mu.Unlock()
	return execution.stopRequested
}

func (execution *runningExecution) finishChild(child *runningChild) {
	execution.mu.Lock()
	if execution.children != nil {
		delete(execution.children, child)
	}
	execution.mu.Unlock()
	close(child.done)
}

func (s *LauncherService) isClosing() bool {
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	return s.closing
}

func (s *LauncherService) prepareExecution(id int64) (Entry, *runningExecution, error) {
	entry, err := s.getEntry(id)
	if err != nil {
		return Entry{}, nil, err
	}
	run, err := s.reserveExecution(id)
	return entry, run, err
}

// StartEntry reserves an entry before returning, so rapid repeated clicks
// cannot schedule two runs before the first UI event arrives.
func (s *LauncherService) StartEntry(id int64) error {
	entry, run, err := s.prepareExecution(id)
	if err != nil {
		return err
	}
	go s.execute(entry, run, s.emitExecutionEvent, nil)
	return nil
}

func (s *LauncherService) ExecuteEntry(id int64) ExecutionResult {
	entry, run, err := s.prepareExecution(id)
	if err != nil {
		return rejectedExecution(id, err)
	}
	return s.execute(entry, run, s.emitExecutionEvent, nil)
}

func rejectedExecution(id int64, err error) ExecutionResult {
	now := nowString()
	return ExecutionResult{EntryID: id, Status: "failed", ExitCode: -1, Message: "无法启动", Error: err.Error(), StartedAt: now, EndedAt: now}
}

func (s *LauncherService) execute(entry Entry, running *runningExecution, emit func(ExecutionEvent), remote *remoteListener) (result ExecutionResult) {
	id, started := entry.ID, time.Now()
	defer s.finishExecution(id, running)
	result = ExecutionResult{
		EntryID:   id,
		Status:    "failed",
		ExitCode:  -1,
		StartedAt: started.UTC().Format(time.RFC3339Nano),
	}
	defer func() {
		ended := time.Now()
		result.EndedAt = ended.UTC().Format(time.RFC3339Nano)
		result.DurationMS = ended.Sub(started).Milliseconds()
		emit(ExecutionEvent{
			EntryID:    id,
			EntryName:  entry.Name,
			Kind:       "finished",
			Stream:     "system",
			Status:     result.Status,
			Error:      result.Error,
			ExitCode:   result.ExitCode,
			Timestamp:  result.EndedAt,
			DurationMS: result.DurationMS,
			External:   entry.ShowTerminal,
		})
	}()

	if err := s.recordEntryClick(id, result.StartedAt); err != nil {
		result.Error = err.Error()
		result.Message = "记录点击失败"
		return
	}
	emit(ExecutionEvent{
		EntryID:   id,
		EntryName: entry.Name,
		Kind:      "started",
		Stream:    "system",
		Status:    "running",
		Timestamp: result.StartedAt,
	})

	if entry.IsWorkflow() {
		var output tailBuffer
		running.mu.Lock()
		running.emit = emit
		running.mu.Unlock()
		status, code, msg, errText := s.executeWorkflow(entry, running, emit, remote, &output)
		result.Status = status
		result.ExitCode = code
		result.Message = msg
		result.Error = errText
		result.Output = strings.TrimSpace(output.String())
		return
	}

	customEnv, err := ParseEnvVars(entry.EnvVars)
	if err != nil {
		result.Error = err.Error()
		result.Message = "环境变量格式无效"
		return
	}

	cmd, err := prepareCommand(entry)
	if err != nil {
		result.Error = err.Error()
		result.Message = "无法启动"
		return
	}

	if entry.ShowTerminal {
		if err := launchInTerminal(cmd, customEnv); err != nil {
			result.Error = err.Error()
			result.Message = "打开终端失败"
			return
		}
		emit(ExecutionEvent{
			EntryID:   id,
			EntryName: entry.Name,
			Kind:      "output",
			Stream:    "system",
			Text:      "已在系统终端中启动，后续输出请在终端窗口中查看。\n",
			Status:    "running",
			Timestamp: nowString(),
		})
		result.Status = "success"
		result.ExitCode = 0
		result.Message = "已在终端中启动"
		return
	}

	var output tailBuffer
	cmd.Stdout = &executionStreamWriter{
		entryID: id, entryName: entry.Name, stream: "stdout",
		output: &output, emit: emit,
	}
	cmd.Stderr = &executionStreamWriter{
		entryID: id, entryName: entry.Name, stream: "stderr",
		output: &output, emit: emit,
	}
	if err := s.startExecution(entry, running, cmd, emit, remote); err != nil {
		if errors.Is(err, errExecutionCancelled) {
			result.Status = "stopped"
			result.Message = "运行已终止"
			return
		}
		result.Error = err.Error()
		result.Message = "无法启动"
		return
	}

	err = cmd.Wait()
	result.Output = strings.TrimSpace(output.String())
	if running.wasStopRequested() {
		result.Status = "stopped"
		result.Message = "运行已终止"
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			result.ExitCode = exitError.ExitCode()
		}
		return
	}
	if err != nil {
		result.Error = err.Error()
		result.Message = "执行失败"
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			result.ExitCode = exitError.ExitCode()
		}
		return
	}

	result.Status = "success"
	result.ExitCode = 0
	result.Message = "执行成功"
	return
}

var errExecutionCancelled = errors.New("任务已取消")

func (s *LauncherService) reserveExecution(entryID int64) (*runningExecution, error) {
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	if s.closing {
		return nil, errExecutionCancelled
	}
	if _, exists := s.executions[entryID]; exists {
		return nil, errors.New("该入口正在运行，请先终止当前进程")
	}
	running := &runningExecution{done: make(chan struct{})}
	s.executions[entryID] = running
	return running, nil
}

func (s *LauncherService) startExecution(entry Entry, running *runningExecution, cmd *exec.Cmd, emit func(ExecutionEvent), remote *remoteListener) error {
	configureCommandForTermination(cmd)
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	if s.closing || running.wasStopRequested() || (remote != nil && remote.closed.Load()) {
		return errExecutionCancelled
	}
	if remote != nil {
		current, err := s.getEntry(entry.ID)
		if err != nil || !current.AllowRemote || !s.EntrySupportsRemote(current) ||
			current.EntryKind != entry.EntryKind || current.ScriptPath != entry.ScriptPath || current.InlineScript != entry.InlineScript ||
			current.WorkingDirectory != entry.WorkingDirectory || current.Arguments != entry.Arguments ||
			current.EnvVars != entry.EnvVars || current.WorkflowMode != entry.WorkflowMode ||
			workflowStepsSignature(current.WorkflowSteps) != workflowStepsSignature(entry.WorkflowSteps) {
			return errors.New("远程授权或脚本配置已更改，请重新选择任务")
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	running.mu.Lock()
	running.cmd = cmd
	running.emit = emit
	running.mu.Unlock()
	return nil
}

func (s *LauncherService) startWorkflowChild(running *runningExecution, cmd *exec.Cmd, emit func(ExecutionEvent), remote *remoteListener) (*runningChild, error) {
	configureCommandForTermination(cmd)
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	if s.closing || running.wasStopRequested() || (remote != nil && remote.closed.Load()) {
		return nil, errExecutionCancelled
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	child := &runningChild{cmd: cmd, done: make(chan struct{})}
	running.mu.Lock()
	if running.children == nil {
		running.children = map[*runningChild]struct{}{}
	}
	running.children[child] = struct{}{}
	running.emit = emit
	running.mu.Unlock()
	return child, nil
}

func (s *LauncherService) finishExecution(entryID int64, running *runningExecution) {
	s.executionsMu.Lock()
	if current := s.executions[entryID]; current == running {
		delete(s.executions, entryID)
		// Remote history keeps the execution identity, not the command, its environment or pipes.
		running.cmd, running.emit = nil, nil
		close(running.done)
	}
	s.executionsMu.Unlock()
}

// StopEntry terminates the running process and all child processes started by it.
func (s *LauncherService) StopEntry(entryID int64) error {
	return s.stopExecution(entryID, nil)
}

func (s *LauncherService) stopExecution(entryID int64, expected *runningExecution) error {
	s.executionsMu.Lock()
	running := s.executions[entryID]
	if running == nil || (expected != nil && running != expected) {
		s.executionsMu.Unlock()
		return errors.New("该入口当前没有运行中的进程")
	}
	if running.wasStopRequested() {
		s.executionsMu.Unlock()
		return nil
	}
	running.requestStop()
	running.mu.Lock()
	cmd := running.cmd
	emit := running.emit
	children := make([]*runningChild, 0, len(running.children))
	for child := range running.children {
		children = append(children, child)
	}
	running.mu.Unlock()
	s.executionsMu.Unlock()

	if cmd == nil && len(children) == 0 {
		return nil
	}
	if emit != nil {
		emit(ExecutionEvent{
			EntryID: entryID, Kind: "output", Stream: "system", Status: "running",
			Text: "正在终止进程…\n", Timestamp: nowString(),
		})
	}
	var errs []error
	if cmd != nil {
		if err := terminateCommand(cmd, running.done); err != nil {
			errs = append(errs, err)
		}
	}
	for _, child := range children {
		if err := terminateCommand(child.cmd, child.done); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		running.mu.Lock()
		running.stopRequested = false
		running.mu.Unlock()
		return fmt.Errorf("终止进程失败: %w", errors.Join(errs...))
	}
	return nil
}

func (s *LauncherService) stopAllExecutions() {
	s.executionsMu.Lock()
	entryIDs := make([]int64, 0, len(s.executions))
	for entryID := range s.executions {
		entryIDs = append(entryIDs, entryID)
	}
	s.executionsMu.Unlock()
	for _, entryID := range entryIDs {
		_ = s.StopEntry(entryID)
	}
}

func (s *LauncherService) emitExecutionEvent(event ExecutionEvent) {
	if s.onEvent != nil {
		s.onEvent(event)
	}
}

func prepareCommand(entry Entry) (*exec.Cmd, error) {
	args, err := shlex.Split(entry.Arguments)
	if err != nil {
		return nil, fmt.Errorf("启动参数格式不正确: %w", err)
	}
	customEnv, err := ParseEnvVars(entry.EnvVars)
	if err != nil {
		return nil, err
	}

	var cmd *exec.Cmd
	var scriptPath string
	var pathExists bool
	var extension string

	if entry.InlineScript {
		cmd, err = prepareInlineCommand(entry.ScriptPath, args)
		if err != nil {
			return nil, err
		}
	} else {
		scriptPath = expandHome(entry.ScriptPath)
		info, statErr := os.Stat(scriptPath)
		pathExists = statErr == nil
		if pathExists && info.IsDir() && strings.ToLower(filepath.Ext(scriptPath)) != ".app" {
			return nil, errors.New("脚本路径不能是普通目录")
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return nil, fmt.Errorf("读取脚本失败: %w", statErr)
		}

		extension = strings.ToLower(filepath.Ext(scriptPath))
		if pathExists && runtime.GOOS != "windows" && isScriptExtension(extension) {
			shebangCommand, found, err := commandFromShebang(scriptPath, args)
			if err != nil {
				return nil, err
			}
			if found {
				cmd = shebangCommand
			}
		}

		if cmd == nil {
			switch extension {
			case ".sh", ".bash":
				cmd = exec.Command("sh", append([]string{scriptPath}, args...)...)
			case ".zsh":
				cmd = exec.Command("zsh", append([]string{scriptPath}, args...)...)
			case ".py":
				interpreter := "python3"
				if runtime.GOOS == "windows" {
					interpreter = "python"
				}
				cmd = exec.Command(interpreter, append([]string{scriptPath}, args...)...)
			case ".js", ".mjs", ".cjs":
				cmd = exec.Command("node", append([]string{scriptPath}, args...)...)
			case ".ps1":
				interpreter := "pwsh"
				if _, err := exec.LookPath(interpreter); err != nil && runtime.GOOS == "windows" {
					interpreter = "powershell"
				}
				cmd = exec.Command(interpreter, append([]string{"-File", scriptPath}, args...)...)
			case ".bat", ".cmd":
				if runtime.GOOS != "windows" {
					return nil, errors.New("Batch 脚本仅支持在 Windows 上运行")
				}
				cmd = exec.Command("cmd", append([]string{"/C", scriptPath}, args...)...)
			case ".app":
				if runtime.GOOS != "darwin" {
					return nil, errors.New("macOS App 仅支持在 macOS 上运行")
				}
				openArgs := []string{"-a", scriptPath}
				if len(args) > 0 {
					openArgs = append(openArgs, "--args")
					openArgs = append(openArgs, args...)
				}
				cmd = exec.Command("open", openArgs...)
			default:
				if !pathExists {
					resolved, err := exec.LookPath(scriptPath)
					if err != nil {
						return nil, fmt.Errorf("找不到脚本、程序或命令: %s", entry.ScriptPath)
					}
					scriptPath = resolved
				}
				cmd = exec.Command(scriptPath, args...)
			}
		}
	}

	if entry.WorkingDirectory != "" {
		directory := expandHome(entry.WorkingDirectory)
		info, err := os.Stat(directory)
		if err != nil {
			return nil, fmt.Errorf("工作目录不可用: %w", err)
		}
		if !info.IsDir() {
			return nil, errors.New("工作目录不是文件夹")
		}
		cmd.Dir = directory
	} else if pathExists && extension != ".app" {
		cmd.Dir = filepath.Dir(scriptPath)
	}
	applyUserShellEnvironment(cmd)
	applyCustomEnvironment(cmd, customEnv)
	return cmd, nil
}

func prepareInlineCommand(raw string, args []string) (*exec.Cmd, error) {
	snippet := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if snippet == "" {
		return nil, errors.New("内联脚本内容不能为空")
	}
	if runtime.GOOS == "windows" {
		interpreter := "pwsh"
		if _, err := exec.LookPath(interpreter); err != nil {
			interpreter = "powershell"
		}
		if len(args) == 0 {
			return exec.Command(interpreter, "-NoProfile", "-Command", snippet), nil
		}
		quoted := make([]string, len(args))
		for i, arg := range args {
			quoted[i] = "'" + strings.ReplaceAll(arg, "'", "''") + "'"
		}
		wrapped := "& {\n" + snippet + "\n} " + strings.Join(quoted, " ")
		return exec.Command(interpreter, "-NoProfile", "-Command", wrapped), nil
	}

	if strings.HasPrefix(snippet, "#!") {
		firstLine, body, _ := strings.Cut(snippet, "\n")
		parts, err := shlex.Split(strings.TrimSpace(strings.TrimPrefix(firstLine, "#!")))
		if err != nil {
			return nil, fmt.Errorf("脚本 shebang 格式不正确: %w", err)
		}
		if len(parts) == 0 {
			return nil, errors.New("脚本 shebang 未指定解释器")
		}
		tool := filepath.Base(parts[0])
		if tool == "env" && len(parts) >= 2 {
			tool = filepath.Base(parts[1])
		}
		switch tool {
		case "sh", "bash", "zsh", "dash", "fish":
			cmdArgs := append([]string{}, parts[1:]...)
			cmdArgs = append(cmdArgs, "-c", snippet)
			if len(args) > 0 {
				cmdArgs = append(cmdArgs, "scriptlauncher")
				cmdArgs = append(cmdArgs, args...)
			}
			return exec.Command(parts[0], cmdArgs...), nil
		case "python", "python3":
			cmdArgs := append([]string{}, parts[1:]...)
			cmdArgs = append(cmdArgs, "-c", body)
			cmdArgs = append(cmdArgs, args...)
			return exec.Command(parts[0], cmdArgs...), nil
		case "node":
			cmdArgs := append([]string{}, parts[1:]...)
			cmdArgs = append(cmdArgs, "-e", body)
			if len(args) > 0 {
				cmdArgs = append(cmdArgs, "--")
				cmdArgs = append(cmdArgs, args...)
			}
			return exec.Command(parts[0], cmdArgs...), nil
		}
	}

	cmdArgs := []string{"-c", snippet}
	if len(args) > 0 {
		cmdArgs = append(cmdArgs, "scriptlauncher")
		cmdArgs = append(cmdArgs, args...)
	}
	return exec.Command("/bin/sh", cmdArgs...), nil
}

func isScriptExtension(extension string) bool {
	switch extension {
	case ".sh", ".bash", ".zsh", ".py", ".js", ".mjs", ".cjs", ".ps1":
		return true
	default:
		return false
	}
}

func commandFromShebang(scriptPath string, args []string) (*exec.Cmd, bool, error) {
	file, err := os.Open(scriptPath)
	if err != nil {
		return nil, false, fmt.Errorf("读取脚本解释器失败: %w", err)
	}
	defer file.Close()

	line, err := bufio.NewReader(file).ReadString('\n')
	if err != nil && len(line) == 0 {
		return nil, false, fmt.Errorf("读取脚本解释器失败: %w", err)
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "#!") {
		return nil, false, nil
	}
	parts, err := shlex.Split(strings.TrimSpace(strings.TrimPrefix(line, "#!")))
	if err != nil {
		return nil, false, fmt.Errorf("脚本 shebang 格式不正确: %w", err)
	}
	if len(parts) == 0 {
		return nil, false, errors.New("脚本 shebang 未指定解释器")
	}
	commandArgs := append([]string{}, parts[1:]...)
	commandArgs = append(commandArgs, scriptPath)
	commandArgs = append(commandArgs, args...)
	return exec.Command(parts[0], commandArgs...), true, nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if len(path) == 1 {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

type tailBuffer struct {
	mu        sync.Mutex
	data      []byte
	truncated bool
}

func (b *tailBuffer) Write(chunk []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	originalLength := len(chunk)
	if originalLength >= maxExecutionOutput {
		b.data = append(b.data[:0], chunk[originalLength-maxExecutionOutput:]...)
		b.truncated = true
		return originalLength, nil
	}
	b.data = append(b.data, chunk...)
	if overflow := len(b.data) - maxExecutionOutput; overflow > 0 {
		copy(b.data, b.data[overflow:])
		b.data = b.data[:maxExecutionOutput]
		b.truncated = true
	}
	return originalLength, nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.truncated {
		return "…\n" + string(b.data)
	}
	return string(b.data)
}

type executionStreamWriter struct {
	entryID   int64
	entryName string
	stream    string
	output    *tailBuffer
	emit      func(ExecutionEvent)
}

func (w *executionStreamWriter) Write(chunk []byte) (int, error) {
	length, err := w.output.Write(chunk)
	if length > 0 && w.emit != nil {
		w.emit(ExecutionEvent{
			EntryID:   w.entryID,
			EntryName: w.entryName,
			Kind:      "output",
			Stream:    w.stream,
			Text:      string(chunk[:length]),
			Status:    "running",
			Timestamp: nowString(),
		})
	}
	return length, err
}

func shellJoin(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "" {
			quoted = append(quoted, "''")
			continue
		}
		quoted = append(quoted, "'"+strings.ReplaceAll(arg, "'", "'\"'\"'")+"'")
	}
	return strings.Join(quoted, " ")
}
