package launcher

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCustomEnvVarsValidationAndExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses POSIX shell")
	}
	if _, err := ParseEnvVars("BAD KEY=1"); err == nil {
		t.Fatal("expected error for key with space")
	}
	if _, err := ParseEnvVars("1ABC=1"); err == nil {
		t.Fatal("expected error for key starting with digit")
	}
	if _, err := ParseEnvVars("NO_EQUALS_SIGN"); err == nil {
		t.Fatal("expected error for missing '='")
	}
	parsed, err := ParseEnvVars("# comment\n\nFOO=bar=baz\nEMPTY=\n")
	if err != nil || len(parsed) != 2 || parsed[0].Key != "FOO" || parsed[0].Value != "bar=baz" || parsed[1].Key != "EMPTY" || parsed[1].Value != "" {
		t.Fatalf("unexpected parsed env vars: %+v, %v", parsed, err)
	}

	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := service.CreateEntry(EntryInput{
		GroupID:      state.Groups[0].ID,
		Name:         "Env Test",
		ScriptPath:   `printf '%s|%s' "$CUSTOM_A" "$CUSTOM_B"`,
		InlineScript: true,
		EnvVars:      "CUSTOM_A=hello\n# ignored comment\nCUSTOM_B=world=2027",
	})
	if err != nil {
		t.Fatal(err)
	}
	result := service.ExecuteEntry(entry.ID)
	if result.Status != "success" || result.Output != "hello|world=2027" {
		t.Fatalf("unexpected execution result: %+v", result)
	}
}

func TestInlineScriptPipesAndPositionalArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses POSIX shell")
	}
	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := service.CreateEntry(EntryInput{
		GroupID:      state.Groups[0].ID,
		Name:         "Inline Pipeline",
		ScriptPath:   "printf '%s\\n' \"$1\" \"$2\" | tr 'a-z' 'A-Z'",
		InlineScript: true,
		Arguments:    "alpha beta",
		AllowRemote:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := service.ExecuteEntry(entry.ID)
	if result.Status != "success" || result.Output != "ALPHA\nBETA" {
		t.Fatalf("unexpected inline output: %+v", result)
	}
	if _, err := resolveEntryPath(entry); err == nil {
		t.Fatal("inline entry without cwd should not resolve to a file")
	}
	dir := t.TempDir()
	entry.WorkingDirectory = dir
	resolved, err := resolveEntryPath(entry)
	if err != nil || resolved != dir {
		t.Fatalf("expected inline entry cwd %q, got %q (%v)", dir, resolved, err)
	}
}

func TestDuplicateEntryPreservesConfigAndResetsSafetyFields(t *testing.T) {
	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	orig, err := service.CreateEntry(EntryInput{
		GroupID:          state.Groups[0].ID,
		Name:             "部署服务",
		Icon:             "Rocket",
		Color:            "紫色",
		ScriptPath:       "echo ok | cat",
		InlineScript:     true,
		WorkingDirectory: "/tmp",
		Arguments:        "--fast",
		EnvVars:          "ENV=prod",
		AllowRemote:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec("UPDATE entries SET click_count = 9 WHERE id = ?", orig.ID); err != nil {
		t.Fatal(err)
	}
	copy1, err := service.DuplicateEntry(orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copy1.Name != "部署服务 副本" || !copy1.InlineScript || copy1.EnvVars != "ENV=prod" || copy1.Color != "紫色" || copy1.AllowRemote || copy1.ClickCount != 0 {
		t.Fatalf("unexpected duplicate: %+v", copy1)
	}
	copy2, err := service.DuplicateEntry(orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copy2.Name != "部署服务 副本 2" {
		t.Fatalf("unexpected second duplicate name: %q", copy2.Name)
	}
}

func TestBackupPreservesEnvVarsAndInlineScript(t *testing.T) {
	source := newTestService(t)
	state, err := source.GetState()
	if err != nil {
		t.Fatal(err)
	}
	_, err = source.CreateEntry(EntryInput{
		GroupID:      state.Groups[0].ID,
		Name:         "内联备份",
		ScriptPath:   "echo hi | tr a-z A-Z",
		InlineScript: true,
		EnvVars:      "APP_ENV=staging",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "backup.json")
	if err := source.ExportBackup(path); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	target := newTestService(t)
	added, err := target.MergeBackup(b)
	if err != nil || added != 1 {
		t.Fatalf("MergeBackup added %d, err %v", added, err)
	}
	gotState, err := target.GetState()
	if err != nil || len(gotState.Entries) != 1 {
		t.Fatalf("unexpected target state: %+v, %v", gotState, err)
	}
	got := gotState.Entries[0]
	if !got.InlineScript || got.EnvVars != "APP_ENV=staging" {
		t.Fatalf("lost fields after backup merge: %+v", got)
	}
}

func TestRemoteConsolePWAAssetsAndInlineEntry(t *testing.T) {
	service := newTestService(t)
	state, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateEntry(EntryInput{
		GroupID:      state.Groups[0].ID,
		Name:         "远程内联",
		ScriptPath:   "echo ok # Safari.app",
		InlineScript: true,
		AllowRemote:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	listener := &remoteListener{
		host:     "100.101.102.103:8787",
		subnet:   tailscaleIPv4,
		endpoint: RemoteEndpoint{URL: "http://100.101.102.103:8787", AccessCode: "pwa-code"},
	}
	handler := service.remoteHandler(listener)
	get := func(path string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", listener.endpoint.URL+path, nil)
		r.RemoteAddr = "100.101.102.104:12345"
		if auth {
			r.Header.Set("Authorization", "Bearer pwa-code")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	manifest := get("/manifest.webmanifest", false)
	if manifest.Code != http.StatusOK || !strings.Contains(manifest.Header().Get("Content-Type"), "application/manifest+json") {
		t.Fatalf("unexpected manifest response: %d %q", manifest.Code, manifest.Header().Get("Content-Type"))
	}
	var doc struct {
		Display    string
		ThemeColor string `json:"theme_color"`
		Icons      []struct{ Src, Sizes string }
	}
	if err := json.Unmarshal(manifest.Body.Bytes(), &doc); err != nil || doc.Display != "standalone" || len(doc.Icons) == 0 {
		t.Fatalf("invalid manifest json: %s (%v)", manifest.Body.String(), err)
	}
	if doc.ThemeColor == "" || !strings.Contains(get("/console.css", false).Body.String(), "--log-surface: "+doc.ThemeColor+";") {
		t.Fatal("installed navigation bar must match the log card surface")
	}
	icon := doc.Icons[0]
	logo := get(icon.Src, false)
	if logo.Code != http.StatusOK || logo.Header().Get("Content-Type") != "image/png" || !bytes.Equal(logo.Body.Bytes(), LogoPNG) {
		t.Fatal("the web console and desktop About panel must use the same icon")
	}
	if cfg, err := png.DecodeConfig(logo.Body); err != nil || cfg.Width != 1024 || cfg.Height != 1024 || icon.Sizes != "1024x1024" {
		t.Fatalf("unexpected web icon size: %dx%d (%v)", cfg.Width, cfg.Height, err)
	}
	csp := manifest.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "manifest-src 'self'") || !strings.Contains(csp, "worker-src 'self'") {
		t.Fatalf("CSP missing PWA directives: %q", csp)
	}

	sw := get("/sw.js", false)
	if sw.Code != http.StatusOK || !strings.Contains(sw.Body.String(), "CACHE_NAME") {
		t.Fatalf("unexpected sw.js response: %d", sw.Code)
	}
	if !strings.Contains(sw.Body.String(), icon.Src) || !strings.Contains(get("/", false).Body.String(), icon.Src) {
		t.Fatal("the web page and offline cache must reference the manifest icon")
	}

	tasksResp := get("/api/tasks", true)
	if tasksResp.Code != http.StatusOK || !strings.Contains(tasksResp.Body.String(), "远程内联") {
		t.Fatalf("inline remote task missing: %d %s", tasksResp.Code, tasksResp.Body.String())
	}
}
