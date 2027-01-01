package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const backupLimit = 64 << 20

type Backup struct {
	Version int `json:"version"`
	AppState
}

func (s *LauncherService) ExportBackup(path string) error {
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return errors.New("请使用 .json 文件名")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := readState(tx)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for i := range state.Entries {
		state.Entries[i].AllowRemote = false
		state.Entries[i].Shortcut = ""
	}
	prefs := maps.Clone(displayDefaults)
	for _, v := range state.Settings {
		if validDisplaySetting(v.Key, v.Value) {
			prefs[v.Key] = v.Value
		}
	}
	state.Settings = nil
	for _, k := range slices.Sorted(maps.Keys(prefs)) {
		state.Settings = append(state.Settings, Setting{Key: k, Value: prefs[k]})
	}
	data, err := json.MarshalIndent(Backup{1, state}, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > backupLimit {
		return errors.New("备份超过 64 MB")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".script-launcher-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func LoadBackup(path string) (*Backup, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, backupLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > backupLimit {
		return nil, errors.New("备份超过 64 MB")
	}
	var b Backup
	if json.Unmarshal(data, &b) != nil {
		return nil, errors.New("无法解析备份文件")
	}
	if err = b.validate(); err != nil {
		return nil, err
	}
	return &b, nil
}

func (b *Backup) validate() error {
	if b.Version != 1 || b.Groups == nil || b.Entries == nil {
		return errors.New("不支持的备份格式或版本")
	}
	groups, entries := map[int64]bool{}, map[int64]bool{}
	for _, g := range b.Groups {
		if g.ID <= 0 || groups[g.ID] || strings.TrimSpace(g.Name) == "" {
			return errors.New("备份中的分组无效")
		}
		groups[g.ID] = true
	}
	for _, e := range b.Entries {
		if !groups[e.GroupID] || e.ID <= 0 || entries[e.ID] || strings.TrimSpace(e.Name) == "" || e.ClickCount < 0 {
			return errors.New("备份中的入口无效")
		}
		if e.EntryKind != "" && e.EntryKind != EntryKindCommand && e.EntryKind != EntryKindWorkflow {
			return errors.New("备份中的入口类型无效")
		}
		if e.IsWorkflow() {
			if e.WorkflowMode != "" && e.WorkflowMode != WorkflowModeSequential && e.WorkflowMode != WorkflowModeParallel {
				return errors.New("备份中的工作流模式无效")
			}
			if len(e.WorkflowSteps) == 0 {
				return errors.New("备份中的工作流缺少步骤")
			}
		} else {
			if strings.TrimSpace(e.ScriptPath) == "" {
				return errors.New("备份中的入口无效")
			}
			if _, err := ParseEnvVars(e.EnvVars); err != nil {
				return fmt.Errorf("备份中的入口环境变量无效：%w", err)
			}
		}
		entries[e.ID] = true
	}
	graph := map[int64][]WorkflowStep{}
	for _, e := range b.Entries {
		if !e.IsWorkflow() {
			continue
		}
		for _, step := range e.WorkflowSteps {
			if !entries[step.EntryID] || step.EntryID == e.ID {
				return errors.New("备份中的工作流步骤引用无效")
			}
		}
		graph[e.ID] = e.WorkflowSteps
	}
	for id := range graph {
		if hasWorkflowCycle(id, graph) {
			return errors.New("备份中的工作流存在循环引用")
		}
	}
	for _, v := range b.Settings {
		if !validDisplaySetting(v.Key, v.Value) {
			return fmt.Errorf("备份包含无效设置：%.50s", v.Key)
		}
	}
	return nil
}

// MergeBackup never replaces existing commands or grants remote permissions.
// Match equal names and commands by occurrence to preserve intentional duplicates.
func (s *LauncherService) MergeBackup(b *Backup) (int, error) {
	if err := b.validate(); err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	state, err := readState(tx)
	if err != nil {
		return 0, err
	}
	groups := map[string][]int64{}
	nextGroup := 0
	for _, g := range state.Groups {
		groups[g.Name] = append(groups[g.Name], g.ID)
		nextGroup = max(nextGroup, g.SortOrder+1)
	}
	ids := map[int64]int64{}
	for _, g := range b.Groups {
		if existing := groups[g.Name]; len(existing) > 0 {
			ids[g.ID] = existing[0]
			groups[g.Name] = existing[1:]
			continue
		}
		var id int64
		err = tx.QueryRow("INSERT INTO groups(name,icon,sort_order,created_at,updated_at) VALUES(?,?,?,?,?) RETURNING id", g.Name, g.Icon, nextGroup, g.CreatedAt, g.UpdatedAt).Scan(&id)
		if err != nil {
			return 0, err
		}
		ids[g.ID] = id
		nextGroup++
	}
	type command struct {
		group                      int64
		name, path, dir, args, env string
		inline, terminal           bool
	}
	cmdKey := func(e Entry) command {
		return command{e.GroupID, e.Name, e.ScriptPath, e.WorkingDirectory, e.Arguments, e.EnvVars, e.InlineScript, e.ShowTerminal}
	}
	type workflowKey struct {
		group      int64
		name, mode string
		steps      string
	}
	wfKey := func(e Entry) workflowKey {
		mode := e.WorkflowMode
		if mode == "" {
			mode = WorkflowModeSequential
		}
		return workflowKey{e.GroupID, e.Name, mode, workflowStepsSignature(e.WorkflowSteps)}
	}

	existingCmd := map[command][]int64{}
	existingWF := map[workflowKey][]int64{}
	next := map[int64]int{}
	for _, e := range state.Entries {
		if e.IsWorkflow() {
			existingWF[wfKey(e)] = append(existingWF[wfKey(e)], e.ID)
		} else {
			existingCmd[cmdKey(e)] = append(existingCmd[cmdKey(e)], e.ID)
		}
		next[e.GroupID] = max(next[e.GroupID], e.SortOrder+1)
	}

	entryIDs := map[int64]int64{}
	added := 0
	// Pass 1: command entries
	for _, e := range b.Entries {
		if e.IsWorkflow() {
			continue
		}
		oldID := e.ID
		e.GroupID = ids[e.GroupID]
		k := cmdKey(e)
		if matches := existingCmd[k]; len(matches) > 0 {
			entryIDs[oldID] = matches[0]
			existingCmd[k] = matches[1:]
			continue
		}
		envVars, err := NormalizeEnvVars(e.EnvVars)
		if err != nil {
			return 0, err
		}
		var newID int64
		err = tx.QueryRow(`INSERT INTO entries(group_id,name,icon,color,entry_kind,script_path,inline_script,working_directory,arguments,env_vars,
workflow_mode,shortcut,show_terminal,allow_remote,sort_order,click_count,last_clicked_at,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,'sequential','',?,0,?,?,?,?,?) RETURNING id`,
			e.GroupID, e.Name, e.Icon, e.Color, EntryKindCommand, e.ScriptPath, e.InlineScript, e.WorkingDirectory, e.Arguments, envVars,
			e.ShowTerminal, next[e.GroupID], e.ClickCount, e.LastClickedAt, e.CreatedAt, e.UpdatedAt).Scan(&newID)
		if err != nil {
			return 0, err
		}
		entryIDs[oldID] = newID
		next[e.GroupID]++
		added++
	}

	// Pass 2: workflow entries (topologically ordered so nested workflows resolve step IDs)
	var pendingWFs []Entry
	for _, e := range b.Entries {
		if e.IsWorkflow() {
			pendingWFs = append(pendingWFs, e)
		}
	}
	for len(pendingWFs) > 0 {
		progressed := false
		var remaining []Entry
		for _, e := range pendingWFs {
			ready := true
			remapped := make([]WorkflowStep, len(e.WorkflowSteps))
			for i, step := range e.WorkflowSteps {
				mappedID, ok := entryIDs[step.EntryID]
				if !ok {
					ready = false
					break
				}
				remapped[i] = WorkflowStep{EntryID: mappedID, ContinueOnError: step.ContinueOnError}
			}
			if !ready {
				remaining = append(remaining, e)
				continue
			}
			progressed = true
			oldID := e.ID
			e.GroupID = ids[e.GroupID]
			e.WorkflowSteps = remapped
			mode := e.WorkflowMode
			if mode == "" {
				mode = WorkflowModeSequential
			}
			k := wfKey(e)
			if matches := existingWF[k]; len(matches) > 0 {
				entryIDs[oldID] = matches[0]
				existingWF[k] = matches[1:]
				continue
			}
			var newID int64
			err = tx.QueryRow(`INSERT INTO entries(group_id,name,icon,color,entry_kind,script_path,inline_script,working_directory,arguments,env_vars,
workflow_mode,shortcut,show_terminal,allow_remote,sort_order,click_count,last_clicked_at,created_at,updated_at)
VALUES(?,?,?,?,?,'',0,'','','',?,'',0,0,?,?,?,?,?) RETURNING id`,
				e.GroupID, e.Name, e.Icon, e.Color, EntryKindWorkflow, mode,
				next[e.GroupID], e.ClickCount, e.LastClickedAt, e.CreatedAt, e.UpdatedAt).Scan(&newID)
			if err != nil {
				return 0, err
			}
			if err := replaceWorkflowSteps(tx, newID, remapped); err != nil {
				return 0, err
			}
			entryIDs[oldID] = newID
			next[e.GroupID]++
			added++
		}
		if !progressed {
			return 0, errors.New("备份中的工作流存在无法解析的步骤依赖")
		}
		pendingWFs = remaining
	}
	for _, v := range b.Settings {
		if _, err = tx.Exec(savePreference, v.Key, v.Value); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return added, nil
}
