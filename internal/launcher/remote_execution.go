package launcher

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"scriptlauncher/internal/icons"
)

const (
	maxRemoteRuns    = 24
	maxRemoteRunning = 4
	maxRemoteLog     = 64 * 1024
)

type remoteIcon struct {
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
	Hash  string `json:"hash,omitempty"`
}

type remoteTask struct {
	ID            int64             `json:"id"`
	Name          string            `json:"name"`
	GroupID       int64             `json:"groupId"`
	Group         string            `json:"group"`
	GroupIcon     remoteIcon        `json:"groupIcon"`
	Color         string            `json:"color"`
	Icon          remoteIcon        `json:"icon"`
	EntryKind     string            `json:"entryKind,omitempty"`
	WorkflowMode  string            `json:"workflowMode,omitempty"`
	StepCount     int               `json:"stepCount,omitempty"`
	ClickCount    int64             `json:"clickCount"`
	LastClickedAt string            `json:"lastClickedAt,omitempty"`
	Latest        *remoteRunSummary `json:"latest,omitempty"`
}

var remoteColorOrder = []string{
	"blue", "purple", "teal", "orange", "pink",
	"indigo", "green", "red", "gray", "magenta",
}

var remoteColorNames = map[string]string{
	"蓝色": "blue",
	"紫色": "purple",
	"青色": "teal",
	"橙色": "orange",
	"粉色": "pink",
	"靛蓝": "indigo",
	"绿色": "green",
	"红色": "red",
	"灰色": "gray",
	"玫紫": "magenta",
}

func remoteColorKey(name string, id int64) string {
	if key, ok := remoteColorNames[name]; ok {
		return key
	}
	return remoteColorOrder[max(0, id-1)%int64(len(remoteColorOrder))]
}

func decodeCustomIcon(raw string) (string, []byte, bool) {
	rest, ok := strings.CutPrefix(raw, "custom:data:")
	if !ok {
		return "", nil, false
	}
	contentType, encoded, ok := strings.Cut(rest, ";base64,")
	if !ok || !supportedIconImageTypes[contentType] {
		return "", nil, false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > maxIconImageBytes {
		return "", nil, false
	}
	return contentType, data, true
}

func buildRemoteIcon(raw, fallback string) remoteIcon {
	if emoji, ok := strings.CutPrefix(raw, "emoji:"); ok && emoji != "" {
		return remoteIcon{Kind: "emoji", Value: emoji}
	}
	if _, data, ok := decodeCustomIcon(raw); ok {
		sum := sha256.Sum256(data)
		return remoteIcon{Kind: "image", Hash: hex.EncodeToString(sum[:6])}
	}
	name := strings.TrimSpace(raw)
	if name == "" {
		name = fallback
	}
	return remoteIcon{Kind: "lucide", Value: icons.Path(name)}
}

type remoteRunSummary struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type remoteRunState struct {
	remoteRunSummary
	EntryID    int64  `json:"entryId"`
	Version    int64  `json:"version"`
	Log        string `json:"log"`
	Truncated  bool   `json:"truncated"`
	Message    string `json:"message"`
	ExitCode   int    `json:"exitCode"`
	DurationMS int64  `json:"durationMs"`
}

type remoteRun struct {
	entryID   int64
	running   *runningExecution
	mu        sync.Mutex
	state     remoteRunState
	changed   chan struct{}
	logBuffer []byte
	start     int
}

func (run *remoteRun) summary() remoteRunSummary {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.state.remoteRunSummary
}

// Only long-poll clients need a wakeup channel. Don't copy the log until a
// client actually needs the next version.
func (run *remoteRun) snapshot(since int64) (remoteRunState, <-chan struct{}) {
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.state.Version == since && run.state.Status == "running" {
		if run.changed == nil {
			run.changed = make(chan struct{})
		}
		return remoteRunState{}, run.changed
	}
	state := run.state
	if run.start == 0 {
		state.Log = string(run.logBuffer)
	} else {
		var b strings.Builder
		b.Grow(len(run.logBuffer))
		b.Write(run.logBuffer[run.start:])
		b.Write(run.logBuffer[:run.start])
		state.Log = b.String()
	}
	return state, nil
}

// Append into a bounded ring rather than copying the entire log per write.
func (run *remoteRun) log(text string) {
	run.mu.Lock()
	defer run.mu.Unlock()
	if len(text) >= maxRemoteLog {
		run.state.Truncated = run.state.Truncated || len(run.logBuffer) > 0 || len(text) > maxRemoteLog
		run.logBuffer = append(run.logBuffer[:0], text[len(text)-maxRemoteLog:]...)
		run.start = 0
	} else {
		n := min(len(text), maxRemoteLog-len(run.logBuffer))
		run.logBuffer = append(run.logBuffer, text[:n]...)
		if rest := text[n:]; len(rest) > 0 {
			run.state.Truncated = true
			n = copy(run.logBuffer[run.start:], rest)
			copy(run.logBuffer, rest[n:])
			run.start = (run.start + len(rest)) % maxRemoteLog
		}
	}
	run.signalChange()
}

func (run *remoteRun) finish(result ExecutionResult) {
	run.mu.Lock()
	defer run.mu.Unlock()
	run.state.Status = result.Status
	run.state.Message = result.Message
	run.state.ExitCode = result.ExitCode
	run.state.DurationMS = result.DurationMS
	run.signalChange()
}

// The caller holds run.mu.
func (run *remoteRun) signalChange() {
	run.state.Version++
	if run.changed != nil {
		close(run.changed)
		run.changed = nil
	}
}

func (s *LauncherService) remoteHandler(listener *remoteListener) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", remoteStatic("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /console.css", remoteStatic("console.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /console.js", remoteStatic("console.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /manifest.webmanifest", remoteStatic("manifest.webmanifest", "application/manifest+json; charset=utf-8"))
	mux.HandleFunc("GET /sw.js", remoteStatic("sw.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /logo.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(LogoPNG)
	})
	mux.HandleFunc("GET /api/tasks", s.remoteTasks)
	mux.HandleFunc("GET /api/tasks/{id}/icon", s.remoteTaskIcon)
	mux.HandleFunc("GET /api/groups/{id}/icon", s.remoteGroupIcon)
	mux.HandleFunc("POST /api/tasks/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		s.startRemoteRun(w, r, listener)
	})
	mux.HandleFunc("GET /api/runs/{id}", s.remoteRunStatus)
	mux.HandleFunc("POST /api/runs/{id}/stop", s.stopRemoteRun)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; connect-src 'self'; manifest-src 'self'; worker-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip, err := netip.ParseAddr(peer)
		if listener.closed.Load() || err != nil || !listener.subnet.Contains(ip) || r.Host != listener.host {
			remoteError(w, http.StatusForbidden, "此网络地址不可访问控制台")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != listener.endpoint.URL {
			remoteError(w, http.StatusForbidden, "请从控制台页面发起操作")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && subtle.ConstantTimeCompare(
			[]byte(r.Header.Get("Authorization")), []byte("Bearer "+listener.endpoint.AccessCode),
		) != 1 {
			remoteError(w, http.StatusUnauthorized, "访问码无效，请查看桌面端的访问码")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *LauncherService) remoteTasks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT entries.id, entries.name, entries.group_id, groups.name, groups.icon,
		       entries.color, entries.icon, entries.entry_kind, entries.workflow_mode,
		       entries.click_count, entries.last_clicked_at, entries.script_path, entries.inline_script
		FROM entries JOIN groups ON groups.id = entries.group_id
		WHERE allow_remote = 1 AND show_terminal = 0
		ORDER BY groups.sort_order, groups.id, entries.sort_order, entries.id
	`)
	if err != nil {
		remoteError(w, http.StatusInternalServerError, "无法读取任务列表")
		return
	}
	type candidate struct {
		task         remoteTask
		groupIconRaw string
		colorRaw     string
		iconRaw      string
		path         string
		inlineScript bool
	}
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err = rows.Scan(
			&c.task.ID, &c.task.Name, &c.task.GroupID, &c.task.Group, &c.groupIconRaw,
			&c.colorRaw, &c.iconRaw, &c.task.EntryKind, &c.task.WorkflowMode,
			&c.task.ClickCount, &c.task.LastClickedAt, &c.path, &c.inlineScript,
		); err != nil {
			break
		}
		candidates = append(candidates, c)
	}
	_ = rows.Close()
	if err != nil || rows.Err() != nil {
		remoteError(w, http.StatusInternalServerError, "无法读取任务列表")
		return
	}

	tasks := []remoteTask{}
	groupIcons := map[int64]remoteIcon{}
	for _, c := range candidates {
		entry := Entry{
			ID:           c.task.ID,
			EntryKind:    c.task.EntryKind,
			WorkflowMode: c.task.WorkflowMode,
			ScriptPath:   c.path,
			InlineScript: c.inlineScript,
		}
		if entry.IsWorkflow() {
			steps, stepErr := loadWorkflowSteps(s.db, entry.ID)
			if stepErr != nil {
				continue
			}
			entry.WorkflowSteps = steps
			c.task.StepCount = len(steps)
		}
		if !s.EntrySupportsRemote(entry) {
			continue
		}
		c.task.Color = remoteColorKey(c.colorRaw, c.task.ID)
		fallbackIcon := "Terminal"
		if entry.IsWorkflow() {
			fallbackIcon = "Workflow"
		}
		c.task.Icon = buildRemoteIcon(c.iconRaw, fallbackIcon)
		gi, ok := groupIcons[c.task.GroupID]
		if !ok {
			gi = buildRemoteIcon(c.groupIconRaw, "Folder")
			groupIcons[c.task.GroupID] = gi
		}
		c.task.GroupIcon = gi
		tasks = append(tasks, c.task)
	}
	latest := make(map[int64]remoteRunSummary)
	s.remote.mu.Lock()
	for id, run := range s.remote.runs {
		if id > latest[run.entryID].ID {
			latest[run.entryID] = run.summary()
		}
	}
	s.remote.mu.Unlock()
	for index := range tasks {
		if summary, ok := latest[tasks[index].ID]; ok {
			tasks[index].Latest = &summary
		}
	}
	remoteJSON(w, http.StatusOK, tasks)
}

func (s *LauncherService) remoteTaskIcon(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, allowed := s.remoteAllowedEntry(id)
	if !allowed {
		remoteError(w, http.StatusNotFound, "图标不存在")
		return
	}
	contentType, data, ok := decodeCustomIcon(entry.Icon)
	if !ok {
		remoteError(w, http.StatusNotFound, "图标不存在")
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func (s *LauncherService) remoteGroupIcon(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT entries.id, groups.icon
		FROM entries JOIN groups ON groups.id = entries.group_id
		WHERE groups.id = ? AND allow_remote = 1 AND show_terminal = 0
	`, id)
	if err != nil {
		remoteError(w, http.StatusInternalServerError, "无法读取分组图标")
		return
	}
	var iconRaw string
	var entryIDs []int64
	for rows.Next() {
		var entryID int64
		if scanErr := rows.Scan(&entryID, &iconRaw); scanErr != nil {
			err = scanErr
			break
		}
		entryIDs = append(entryIDs, entryID)
	}
	_ = rows.Close()
	if err != nil {
		remoteError(w, http.StatusInternalServerError, "无法读取分组图标")
		return
	}
	allowed := false
	for _, entryID := range entryIDs {
		if _, ok := s.remoteAllowedEntry(entryID); ok {
			allowed = true
			break
		}
	}
	if !allowed {
		remoteError(w, http.StatusNotFound, "图标不存在")
		return
	}
	contentType, data, ok := decodeCustomIcon(iconRaw)
	if !ok {
		remoteError(w, http.StatusNotFound, "图标不存在")
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

func (s *LauncherService) remoteAllowedEntry(id int64) (Entry, bool) {
	entry, err := s.getEntry(id)
	return entry, err == nil && entry.AllowRemote && s.EntrySupportsRemote(entry)
}

func (s *LauncherService) startRemoteRun(w http.ResponseWriter, r *http.Request, listener *remoteListener) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	entry, allowed := s.remoteAllowedEntry(id)
	if !allowed {
		remoteError(w, http.StatusNotFound, "任务不存在或已取消远程授权")
		return
	}
	s.remote.mu.Lock()
	if listener.closed.Load() {
		s.remote.mu.Unlock()
		remoteError(w, http.StatusServiceUnavailable, "远程控制台已关闭")
		return
	}
	active, oldestFinished := 0, int64(0)
	for runID, run := range s.remote.runs {
		if run.summary().Status == "running" {
			active++
		} else if oldestFinished == 0 || runID < oldestFinished {
			oldestFinished = runID
		}
	}
	if active >= maxRemoteRunning {
		s.remote.mu.Unlock()
		remoteError(w, http.StatusConflict, "同时最多运行四个远程任务")
		return
	}
	running, err := s.reserveExecution(id)
	if err != nil {
		s.remote.mu.Unlock()
		remoteError(w, http.StatusConflict, err.Error())
		return
	}
	if len(s.remote.runs) >= maxRemoteRuns {
		delete(s.remote.runs, oldestFinished)
	}
	if s.remote.runs == nil {
		s.remote.runs = make(map[int64]*remoteRun)
	}
	s.remote.nextRunID++
	summary := remoteRunSummary{ID: s.remote.nextRunID, Status: "running"}
	run := &remoteRun{
		entryID: id, running: running,
		state: remoteRunState{remoteRunSummary: summary, EntryID: id, Version: 1, ExitCode: -1},
	}
	s.remote.runs[summary.ID] = run
	s.remote.mu.Unlock()
	go func() {
		result := s.execute(entry, running, func(event ExecutionEvent) {
			if event.Kind == "output" {
				run.log(event.Text)
			}
			s.emitExecutionEvent(event)
		}, listener)
		run.finish(result)
	}()
	remoteJSON(w, http.StatusAccepted, summary)
}

func (s *LauncherService) findRemoteRun(w http.ResponseWriter, r *http.Request) *remoteRun {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	s.remote.mu.Lock()
	run := s.remote.runs[id]
	s.remote.mu.Unlock()
	if run != nil {
		if _, allowed := s.remoteAllowedEntry(run.entryID); allowed {
			return run
		}
	}
	remoteError(w, http.StatusNotFound, "运行记录不存在或已取消远程授权")
	return nil
}

func (s *LauncherService) remoteRunStatus(w http.ResponseWriter, r *http.Request) {
	run := s.findRemoteRun(w, r)
	if run == nil {
		return
	}
	version, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	state, changed := run.snapshot(version)
	if changed != nil {
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
		case <-changed:
		}
		if _, allowed := s.remoteAllowedEntry(run.entryID); !allowed {
			remoteError(w, http.StatusNotFound, "任务已取消远程授权")
			return
		}
		state, _ = run.snapshot(-1)
		if state.Version == version {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	remoteJSON(w, http.StatusOK, state)
}

func (s *LauncherService) stopRemoteRun(w http.ResponseWriter, r *http.Request) {
	run := s.findRemoteRun(w, r)
	if run == nil {
		return
	}
	if err := s.stopExecution(run.entryID, run.running); err != nil {
		remoteError(w, http.StatusConflict, "任务已结束或无法终止，请查看当前状态")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func remoteError(w http.ResponseWriter, status int, message string) {
	remoteJSON(w, status, map[string]string{"error": message})
}

func remoteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
