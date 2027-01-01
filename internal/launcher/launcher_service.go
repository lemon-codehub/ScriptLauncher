package launcher

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type LauncherService struct {
	db           *sql.DB
	onEvent      func(ExecutionEvent)
	executionsMu sync.Mutex
	executions   map[int64]*runningExecution
	closing      bool
	remote       remoteConsole
}

func NewLauncherService() (*LauncherService, error) {
	path, err := defaultDatabasePath()
	if err != nil {
		return nil, err
	}
	return NewLauncherServiceAt(path)
}

func NewLauncherServiceAt(path string) (*LauncherService, error) {
	db, err := openDatabase(path)
	if err != nil {
		return nil, err
	}
	return &LauncherService{db: db, executions: make(map[int64]*runningExecution)}, nil
}

// OnExecution installs an observer before starting the desktop or remote console.
// Events can arrive concurrently from stdout, stderr and other tasks.
func (s *LauncherService) OnExecution(observer func(ExecutionEvent)) {
	s.onEvent = observer
}

func (s *LauncherService) Close() error {
	s.executionsMu.Lock()
	s.closing = true
	s.executionsMu.Unlock()
	s.StopRemoteConsole()
	s.stopAllExecutions()
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func (s *LauncherService) GetState() (AppState, error) {
	return readState(s.db)
}

func readState(db interface {
	Query(string, ...any) (*sql.Rows, error)
}) (AppState, error) {
	state := AppState{
		Groups:   []Group{},
		Entries:  []Entry{},
		Settings: []Setting{},
	}

	groupRows, err := db.Query(`
		SELECT id, name, icon, sort_order, created_at, updated_at
		FROM groups ORDER BY sort_order, id
	`)
	if err != nil {
		return state, err
	}
	for groupRows.Next() {
		var group Group
		if err := groupRows.Scan(&group.ID, &group.Name, &group.Icon, &group.SortOrder, &group.CreatedAt, &group.UpdatedAt); err != nil {
			groupRows.Close()
			return state, err
		}
		state.Groups = append(state.Groups, group)
	}
	if err := errors.Join(groupRows.Err(), groupRows.Close()); err != nil {
		return state, err
	}

	entryRows, err := db.Query(`
		SELECT id, group_id, name, icon, color, entry_kind, script_path, inline_script, working_directory, arguments,
		       env_vars, workflow_mode, shortcut, show_terminal, allow_remote, sort_order, click_count, last_clicked_at, created_at, updated_at
		FROM entries ORDER BY group_id, sort_order, id
	`)
	if err != nil {
		return state, err
	}
	for entryRows.Next() {
		var entry Entry
		if err := entryRows.Scan(
			&entry.ID, &entry.GroupID, &entry.Name, &entry.Icon, &entry.Color, &entry.EntryKind, &entry.ScriptPath,
			&entry.InlineScript, &entry.WorkingDirectory, &entry.Arguments, &entry.EnvVars,
			&entry.WorkflowMode, &entry.Shortcut, &entry.ShowTerminal, &entry.AllowRemote, &entry.SortOrder,
			&entry.ClickCount, &entry.LastClickedAt,
			&entry.CreatedAt, &entry.UpdatedAt,
		); err != nil {
			entryRows.Close()
			return state, err
		}
		state.Entries = append(state.Entries, entry)
	}
	if err := errors.Join(entryRows.Err(), entryRows.Close()); err != nil {
		return state, err
	}

	stepsByWorkflow, err := loadAllWorkflowSteps(db)
	if err != nil {
		return state, err
	}
	for i := range state.Entries {
		if state.Entries[i].IsWorkflow() {
			state.Entries[i].WorkflowSteps = stepsByWorkflow[state.Entries[i].ID]
		}
	}

	settingRows, err := db.Query("SELECT key, value FROM settings ORDER BY key")
	if err != nil {
		return state, err
	}
	defer settingRows.Close()
	for settingRows.Next() {
		var setting Setting
		if err := settingRows.Scan(&setting.Key, &setting.Value); err != nil {
			return state, err
		}
		state.Settings = append(state.Settings, setting)
	}
	return state, settingRows.Err()
}

func (s *LauncherService) CreateGroup(input GroupInput) (Group, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Icon = strings.TrimSpace(input.Icon)
	if input.Name == "" {
		return Group{}, errors.New("分组名称不能为空")
	}
	if input.Icon == "" {
		input.Icon = "Folder"
	}
	var sortOrder int
	if err := s.db.QueryRow("SELECT COALESCE(MAX(sort_order), -1) + 1 FROM groups").Scan(&sortOrder); err != nil {
		return Group{}, err
	}
	now := nowString()
	result, err := s.db.Exec(
		"INSERT INTO groups(name, icon, sort_order, created_at, updated_at) VALUES(?, ?, ?, ?, ?)",
		input.Name, input.Icon, sortOrder, now, now,
	)
	if err != nil {
		return Group{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Group{}, err
	}
	return Group{ID: id, Name: input.Name, Icon: input.Icon, SortOrder: sortOrder, CreatedAt: now, UpdatedAt: now}, nil
}

func (s *LauncherService) UpdateGroup(id int64, input GroupInput) (Group, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Icon = strings.TrimSpace(input.Icon)
	if input.Name == "" {
		return Group{}, errors.New("分组名称不能为空")
	}
	if input.Icon == "" {
		input.Icon = "Folder"
	}
	now := nowString()
	result, err := s.db.Exec("UPDATE groups SET name = ?, icon = ?, updated_at = ? WHERE id = ?", input.Name, input.Icon, now, id)
	if err != nil {
		return Group{}, err
	}
	if err := requireAffected(result, "分组不存在"); err != nil {
		return Group{}, err
	}
	var group Group
	err = s.db.QueryRow(
		"SELECT id, name, icon, sort_order, created_at, updated_at FROM groups WHERE id = ?", id,
	).Scan(&group.ID, &group.Name, &group.Icon, &group.SortOrder, &group.CreatedAt, &group.UpdatedAt)
	return group, err
}

func (s *LauncherService) DeleteGroup(id int64) error {
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	result, err := s.db.Exec("DELETE FROM groups WHERE id = ?", id)
	if err != nil {
		return err
	}
	return requireAffected(result, "分组不存在")
}

func (s *LauncherService) ReorderGroups(orderedIDs []int64) error {
	return s.reorder("groups", 0, orderedIDs)
}

func (s *LauncherService) CreateEntry(input EntryInput) (Entry, error) {
	entry, _, err := s.createEntry(input, false)
	return entry, err
}

func (s *LauncherService) createEntry(input EntryInput, reuseExisting bool) (Entry, bool, error) {
	input, err := s.validateEntryInput(0, input)
	if err != nil {
		return Entry{}, false, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, false, err
	}
	defer tx.Rollback()

	now := nowString()
	var id int64
	created := false
	if reuseExisting && input.EntryKind != EntryKindWorkflow {
		err = tx.QueryRow(`
			SELECT id FROM entries WHERE group_id = ? AND name = ? AND entry_kind = ? AND script_path = ?
			AND inline_script = ? AND working_directory = ? AND arguments = ? AND env_vars = ? AND show_terminal = ?
			ORDER BY id LIMIT 1
		`, input.GroupID, input.Name, input.EntryKind, input.ScriptPath, input.InlineScript, input.WorkingDirectory,
			input.Arguments, input.EnvVars, input.ShowTerminal).Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Entry{}, false, err
		}
	}
	if id == 0 {
		err = tx.QueryRow(`
			INSERT INTO entries(
				group_id, name, icon, color, entry_kind, script_path, inline_script, working_directory, arguments,
				env_vars, workflow_mode, shortcut, show_terminal, allow_remote, sort_order, created_at, updated_at
			)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
			       (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM entries WHERE group_id = ?), ?, ?
			RETURNING id
		`, input.GroupID, input.Name, input.Icon, input.Color, input.EntryKind, input.ScriptPath, input.InlineScript,
			input.WorkingDirectory, input.Arguments, input.EnvVars, input.WorkflowMode, input.Shortcut,
			input.ShowTerminal, input.AllowRemote, input.GroupID, now, now).Scan(&id)
		if err != nil {
			return Entry{}, false, err
		}
		if input.EntryKind == EntryKindWorkflow {
			if err := replaceWorkflowSteps(tx, id, input.WorkflowSteps); err != nil {
				return Entry{}, false, err
			}
		}
		created = true
	}
	if err := tx.Commit(); err != nil {
		return Entry{}, false, err
	}
	entry, err := s.getEntry(id)
	return entry, created, err
}

func (s *LauncherService) UpdateEntry(id int64, input EntryInput) (Entry, error) {
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	input, err := s.validateEntryInput(id, input)
	if err != nil {
		return Entry{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()

	var oldGroupID int64
	var oldSortOrder int
	if err := tx.QueryRow("SELECT group_id, sort_order FROM entries WHERE id = ?", id).Scan(&oldGroupID, &oldSortOrder); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Entry{}, errors.New("入口不存在")
		}
		return Entry{}, err
	}
	sortOrder := oldSortOrder
	if oldGroupID != input.GroupID {
		if err := tx.QueryRow(
			"SELECT COALESCE(MAX(sort_order), -1) + 1 FROM entries WHERE group_id = ?", input.GroupID,
		).Scan(&sortOrder); err != nil {
			return Entry{}, err
		}
	}
	now := nowString()
	_, err = tx.Exec(`
		UPDATE entries SET
			group_id = ?, name = ?, icon = ?, color = ?, entry_kind = ?, script_path = ?, inline_script = ?, working_directory = ?,
			arguments = ?, env_vars = ?, workflow_mode = ?, shortcut = ?, show_terminal = ?, allow_remote = ?, sort_order = ?, updated_at = ?
		WHERE id = ?
	`, input.GroupID, input.Name, input.Icon, input.Color, input.EntryKind, input.ScriptPath, input.InlineScript, input.WorkingDirectory,
		input.Arguments, input.EnvVars, input.WorkflowMode, input.Shortcut, input.ShowTerminal, input.AllowRemote, sortOrder, now, id)
	if err != nil {
		return Entry{}, err
	}
	if input.EntryKind == EntryKindWorkflow {
		if err := replaceWorkflowSteps(tx, id, input.WorkflowSteps); err != nil {
			return Entry{}, err
		}
	} else {
		if _, err := tx.Exec("DELETE FROM workflow_steps WHERE workflow_id = ?", id); err != nil {
			return Entry{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Entry{}, err
	}
	return s.getEntry(id)
}

func (s *LauncherService) DeleteEntry(id int64) error {
	s.executionsMu.Lock()
	defer s.executionsMu.Unlock()
	result, err := s.db.Exec("DELETE FROM entries WHERE id = ?", id)
	if err != nil {
		return err
	}
	return requireAffected(result, "入口不存在")
}

// DuplicateEntry creates a copy of an existing entry right after it in the same group.
// Remote execution permission and usage counters are reset for safety.
func (s *LauncherService) DuplicateEntry(id int64) (Entry, error) {
	original, err := s.getEntry(id)
	if err != nil {
		return Entry{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()

	rows, err := tx.Query("SELECT name FROM entries WHERE group_id = ?", original.GroupID)
	if err != nil {
		return Entry{}, err
	}
	usedNames := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return Entry{}, err
		}
		usedNames[name] = true
	}
	if err := rows.Close(); err != nil {
		return Entry{}, err
	}

	copyName := original.Name + " 副本"
	for index := 2; usedNames[copyName]; index++ {
		copyName = fmt.Sprintf("%s 副本 %d", original.Name, index)
	}

	if _, err := tx.Exec(
		"UPDATE entries SET sort_order = sort_order + 1 WHERE group_id = ? AND sort_order > ?",
		original.GroupID, original.SortOrder,
	); err != nil {
		return Entry{}, err
	}
	now := nowString()
	var newID int64
	err = tx.QueryRow(`
		INSERT INTO entries(
			group_id, name, icon, color, entry_kind, script_path, inline_script, working_directory, arguments,
			env_vars, workflow_mode, shortcut, show_terminal, allow_remote, sort_order, click_count, last_clicked_at, created_at, updated_at
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 0, ?, 0, '', ?, ?)
		RETURNING id
	`, original.GroupID, copyName, original.Icon, original.Color, original.EntryKind, original.ScriptPath, original.InlineScript,
		original.WorkingDirectory, original.Arguments, original.EnvVars, original.WorkflowMode, original.ShowTerminal,
		original.SortOrder+1, now, now).Scan(&newID)
	if err != nil {
		return Entry{}, err
	}
	if original.IsWorkflow() {
		if err := replaceWorkflowSteps(tx, newID, original.WorkflowSteps); err != nil {
			return Entry{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Entry{}, err
	}
	return s.getEntry(newID)
}

func (s *LauncherService) MoveEntry(id int64, targetGroupID int64) (Entry, error) {
	entry, err := s.getEntry(id)
	if err != nil {
		return Entry{}, err
	}
	if entry.GroupID == targetGroupID {
		return entry, nil
	}
	if err := s.requireGroup(targetGroupID); err != nil {
		return Entry{}, err
	}
	var sortOrder int
	if err := s.db.QueryRow(
		"SELECT COALESCE(MAX(sort_order), -1) + 1 FROM entries WHERE group_id = ?", targetGroupID,
	).Scan(&sortOrder); err != nil {
		return Entry{}, err
	}
	_, err = s.db.Exec(
		"UPDATE entries SET group_id = ?, sort_order = ?, updated_at = ? WHERE id = ?",
		targetGroupID, sortOrder, nowString(), id,
	)
	if err != nil {
		return Entry{}, err
	}
	return s.getEntry(id)
}

func (s *LauncherService) ReorderEntries(groupID int64, orderedIDs []int64) error {
	if err := s.requireGroup(groupID); err != nil {
		return err
	}
	return s.reorder("entries", groupID, orderedIDs)
}

func (s *LauncherService) RevealEntry(id int64) error {
	entry, err := s.getEntry(id)
	if err != nil {
		return err
	}
	path, err := resolveEntryPath(entry)
	if err != nil {
		return err
	}
	if err := revealInFileManager(path); err != nil {
		return fmt.Errorf("无法在文件管理器中打开：%w", err)
	}
	return nil
}

func (s *LauncherService) validateEntryInput(selfID int64, input EntryInput) (EntryInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Icon = strings.TrimSpace(input.Icon)
	input.Shortcut = strings.TrimSpace(input.Shortcut)
	if input.EntryKind == "" {
		input.EntryKind = EntryKindCommand
	}
	if input.EntryKind != EntryKindCommand && input.EntryKind != EntryKindWorkflow {
		return input, errors.New("不支持的入口类型")
	}
	if input.Name == "" {
		return input, errors.New("入口名称不能为空")
	}
	if err := s.requireGroup(input.GroupID); err != nil {
		return input, err
	}
	if input.Shortcut != "" {
		var conflictName string
		err := s.db.QueryRow(
			"SELECT name FROM entries WHERE LOWER(shortcut) = LOWER(?) AND id != ? LIMIT 1",
			input.Shortcut, selfID,
		).Scan(&conflictName)
		if err == nil {
			return input, fmt.Errorf("全局快捷键已被入口「%s」占用", conflictName)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return input, err
		}
	}

	if input.EntryKind == EntryKindWorkflow {
		if input.WorkflowMode == "" {
			input.WorkflowMode = WorkflowModeSequential
		}
		if input.WorkflowMode != WorkflowModeSequential && input.WorkflowMode != WorkflowModeParallel {
			return input, errors.New("工作流模式仅支持串行或并行")
		}
		input.ScriptPath = ""
		input.InlineScript = false
		input.WorkingDirectory = ""
		input.Arguments = ""
		input.EnvVars = ""
		input.ShowTerminal = false
		if input.Icon == "" {
			input.Icon = "Workflow"
		}
		if err := s.validateWorkflowSteps(selfID, input.WorkflowSteps); err != nil {
			return input, err
		}
		if input.AllowRemote {
			candidate := Entry{ID: selfID, EntryKind: EntryKindWorkflow, WorkflowSteps: input.WorkflowSteps}
			if !s.EntrySupportsRemote(candidate) {
				return input, errors.New("工作流包含系统终端或 macOS App 步骤，暂不支持远程执行")
			}
		}
		return input, nil
	}

	input.WorkflowMode = WorkflowModeSequential
	input.WorkflowSteps = nil
	if input.InlineScript {
		input.ScriptPath = strings.TrimSpace(strings.ReplaceAll(input.ScriptPath, "\r\n", "\n"))
	} else {
		input.ScriptPath = strings.TrimSpace(input.ScriptPath)
	}
	input.WorkingDirectory = strings.TrimSpace(input.WorkingDirectory)
	input.Arguments = strings.TrimSpace(input.Arguments)
	envVars, err := NormalizeEnvVars(input.EnvVars)
	if err != nil {
		return input, err
	}
	input.EnvVars = envVars
	if input.ScriptPath == "" {
		if input.InlineScript {
			return input, errors.New("内联脚本内容不能为空")
		}
		return input, errors.New("脚本路径或命令不能为空")
	}
	if input.AllowRemote && !SupportsRemoteExecutionFor(input.ScriptPath, input.ShowTerminal, input.InlineScript) {
		return input, errors.New("系统终端模式和 macOS App 不支持远程执行")
	}
	if input.Icon == "" {
		input.Icon = "Terminal"
	}
	return input, nil
}

func SupportsRemoteExecution(path string, showTerminal bool) bool {
	return SupportsRemoteExecutionFor(path, showTerminal, false)
}

func SupportsRemoteExecutionFor(path string, showTerminal, inlineScript bool) bool {
	if showTerminal {
		return false
	}
	if inlineScript {
		return true
	}
	return !strings.EqualFold(filepath.Ext(path), ".app")
}

func (s *LauncherService) requireGroup(id int64) error {
	var exists int
	if err := s.db.QueryRow("SELECT 1 FROM groups WHERE id = ?", id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("所属分组不存在")
		}
		return err
	}
	return nil
}

func (s *LauncherService) getEntry(id int64) (Entry, error) {
	var entry Entry
	err := s.db.QueryRow(`
		SELECT id, group_id, name, icon, color, entry_kind, script_path, inline_script, working_directory, arguments,
		       env_vars, workflow_mode, shortcut, show_terminal, allow_remote, sort_order, click_count, last_clicked_at, created_at, updated_at
		FROM entries WHERE id = ?
	`, id).Scan(
		&entry.ID, &entry.GroupID, &entry.Name, &entry.Icon, &entry.Color, &entry.EntryKind, &entry.ScriptPath,
		&entry.InlineScript, &entry.WorkingDirectory, &entry.Arguments, &entry.EnvVars,
		&entry.WorkflowMode, &entry.Shortcut, &entry.ShowTerminal, &entry.AllowRemote,
		&entry.SortOrder, &entry.ClickCount, &entry.LastClickedAt,
		&entry.CreatedAt, &entry.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, errors.New("入口不存在")
	}
	if err != nil {
		return Entry{}, err
	}
	if entry.IsWorkflow() {
		steps, err := loadWorkflowSteps(s.db, entry.ID)
		if err != nil {
			return Entry{}, err
		}
		entry.WorkflowSteps = steps
	}
	return entry, nil
}

func (s *LauncherService) recordEntryClick(id int64, clickedAt string) error {
	result, err := s.db.Exec(`
		UPDATE entries
		SET click_count = click_count + 1, last_clicked_at = ?
		WHERE id = ?
	`, clickedAt, id)
	if err != nil {
		return err
	}
	return requireAffected(result, "入口不存在")
}

func (s *LauncherService) reorder(table string, groupID int64, orderedIDs []int64) error {
	if table != "groups" && table != "entries" {
		return errors.New("不支持的排序类型")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var rows *sql.Rows
	if table == "entries" {
		rows, err = tx.Query("SELECT id FROM entries WHERE group_id = ? ORDER BY sort_order, id", groupID)
	} else {
		rows, err = tx.Query("SELECT id FROM groups ORDER BY sort_order, id")
	}
	if err != nil {
		return err
	}
	currentIDs := make([]int64, 0)
	allowed := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		currentIDs = append(currentIDs, id)
		allowed[id] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}

	mergedIDs := make([]int64, 0, len(currentIDs))
	seen := make(map[int64]bool)
	for _, id := range orderedIDs {
		if !allowed[id] {
			return errors.New("排序项目不存在或不属于当前分组")
		}
		if seen[id] {
			return errors.New("排序列表中存在重复项目")
		}
		seen[id] = true
		mergedIDs = append(mergedIDs, id)
	}
	for _, id := range currentIDs {
		if !seen[id] {
			mergedIDs = append(mergedIDs, id)
		}
	}

	query := fmt.Sprintf("UPDATE %s SET sort_order = ?, updated_at = ? WHERE id = ?", table)
	if table == "entries" {
		query += " AND group_id = ?"
	}
	now := nowString()
	for index, id := range mergedIDs {
		var result sql.Result
		if table == "entries" {
			result, err = tx.Exec(query, index, now, id, groupID)
		} else {
			result, err = tx.Exec(query, index, now, id)
		}
		if err != nil {
			return err
		}
		if err := requireAffected(result, "排序项目不存在或不属于当前分组"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func requireAffected(result sql.Result, message string) error {
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.New(message)
	}
	return nil
}
