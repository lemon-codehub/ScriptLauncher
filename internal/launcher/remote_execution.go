package launcher

import (
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxRemoteRuns    = 24
	maxRemoteRunning = 4
	maxRemoteLog     = 64 * 1024
)

type remoteTask struct {
	ID     int64             `json:"id"`
	Name   string            `json:"name"`
	Group  string            `json:"group"`
	Latest *remoteRunSummary `json:"latest,omitempty"`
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
	entryID int64
	running *runningExecution
	mu      sync.Mutex
	state   remoteRunState
	changed chan struct{}
}

func (run *remoteRun) snapshot() (remoteRunState, <-chan struct{}) {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.state, run.changed
}

func (run *remoteRun) log(text string) {
	run.mu.Lock()
	defer run.mu.Unlock()
	combined := run.state.Log + text
	if len(combined) > maxRemoteLog {
		combined = strings.Clone(combined[len(combined)-maxRemoteLog:])
		run.state.Truncated = true
	}
	run.state.Log = combined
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
	close(run.changed)
	run.changed = make(chan struct{})
}

func (s *LauncherService) remoteHandler(listener *remoteListener) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", remoteStatic("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /console.css", remoteStatic("console.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /console.js", remoteStatic("console.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /logo.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(LogoPNG)
	})
	mux.HandleFunc("GET /api/tasks", s.remoteTasks)
	mux.HandleFunc("POST /api/tasks/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		s.startRemoteRun(w, r, listener)
	})
	mux.HandleFunc("GET /api/runs/{id}", s.remoteRunStatus)
	mux.HandleFunc("POST /api/runs/{id}/stop", s.stopRemoteRun)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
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
		SELECT entries.id, entries.name, groups.name, entries.script_path
		FROM entries JOIN groups ON groups.id = entries.group_id
		WHERE allow_remote = 1 AND show_terminal = 0
		ORDER BY groups.sort_order, groups.id, entries.sort_order, entries.id
	`)
	if err != nil {
		remoteError(w, http.StatusInternalServerError, "无法读取任务列表")
		return
	}
	tasks := []remoteTask{}
	for rows.Next() {
		var task remoteTask
		var path string
		if err = rows.Scan(&task.ID, &task.Name, &task.Group, &path); err != nil {
			break
		}
		if SupportsRemoteExecution(path, false) {
			tasks = append(tasks, task)
		}
	}
	_ = rows.Close()
	if err != nil || rows.Err() != nil {
		remoteError(w, http.StatusInternalServerError, "无法读取任务列表")
		return
	}
	latest := make(map[int64]remoteRunSummary)
	s.remote.mu.Lock()
	for id, run := range s.remote.runs {
		if id > latest[run.entryID].ID {
			state, _ := run.snapshot()
			latest[run.entryID] = state.remoteRunSummary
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

func (s *LauncherService) remoteAllowedEntry(id int64) (Entry, bool) {
	entry, err := s.getEntry(id)
	return entry, err == nil && entry.AllowRemote && SupportsRemoteExecution(entry.ScriptPath, entry.ShowTerminal)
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
		state, _ := run.snapshot()
		if state.Status == "running" {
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
		entryID: id, running: running, changed: make(chan struct{}),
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
	state, changed := run.snapshot()
	version, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if state.Version == version && state.Status == "running" {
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
		state, _ = run.snapshot()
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
