package launcher

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRemoteConsoleRequiresAuthorizationAndStopsOnlyItsOwnRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test fixture uses a POSIX shell")
	}
	service := newTestService(t)
	state, err := service.GetRemoteConsoleState()
	if err != nil || len(state.Endpoints) != 0 {
		t.Fatalf("remote console should start disabled: %v, %v", state.Endpoints, err)
	}
	group, err := service.CreateGroup(GroupInput{Name: "Remote test"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "remote.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'LIVE-OUTPUT\\n'\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	input := EntryInput{GroupID: group.ID, Name: "Private", ScriptPath: path}
	privateTask, err := service.CreateEntry(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Name, input.AllowRemote = "Shared", true
	shared, err := service.CreateEntry(input)
	if err != nil {
		t.Fatal(err)
	}
	listener := &remoteListener{
		host:   "100.101.102.103:8787",
		subnet: tailscaleIPv4,
		endpoint: RemoteEndpoint{
			URL: "http://100.101.102.103:8787", AccessCode: "test-code",
		},
	}
	handler := service.remoteHandler(listener)
	request := func(method, path, code, origin string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, listener.endpoint.URL+path, nil)
		r.RemoteAddr = "100.101.102.104:12345"
		r.Header.Set("Authorization", "Bearer "+code)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
		}
	}
	check(request("GET", "/api/tasks", "", ""), http.StatusUnauthorized)
	list := request("GET", "/api/tasks", "test-code", "")
	check(list, http.StatusOK)
	if strings.Contains(list.Body.String(), path) || strings.Contains(list.Body.String(), "Private") || !strings.Contains(list.Body.String(), "Shared") {
		t.Fatalf("unexpected task list: %s", list.Body)
	}
	sharedRun := "/api/tasks/" + strconv.FormatInt(shared.ID, 10) + "/run"
	check(request("POST", sharedRun, "test-code", "https://another-site.example"), http.StatusForbidden)
	check(request("POST", "/api/tasks/"+strconv.FormatInt(privateTask.ID, 10)+"/run", "test-code", ""), http.StatusNotFound)

	start := request("POST", sharedRun, "test-code", listener.endpoint.URL)
	check(start, http.StatusAccepted)
	var summary remoteRunSummary
	if err := json.Unmarshal(start.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	check(request("POST", sharedRun, "test-code", ""), http.StatusConflict)
	runPath := "/api/runs/" + strconv.FormatInt(summary.ID, 10)
	waitFor := func(condition func(remoteRunState) bool) {
		t.Helper()
		var state remoteRunState
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			response := request("GET", runPath, "test-code", "")
			check(response, http.StatusOK)
			if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil {
				t.Fatal(err)
			}
			if condition(state) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("unexpected run state: %#v", state)
	}
	waitFor(func(state remoteRunState) bool {
		return state.Status == "running" && strings.Contains(state.Log, "LIVE-OUTPUT")
	})
	check(request("POST", runPath+"/stop", "test-code", listener.endpoint.URL), http.StatusNoContent)
	waitFor(func(state remoteRunState) bool { return state.Status == "stopped" })
	check(request("POST", sharedRun, "test-code", ""), http.StatusAccepted)
	check(request("POST", runPath+"/stop", "test-code", ""), http.StatusConflict)
	if err := service.StopEntry(shared.ID); err != nil {
		t.Fatal(err)
	}
	input.AllowRemote = false
	if _, err := service.UpdateEntry(shared.ID, input); err != nil {
		t.Fatal(err)
	}
	check(request("GET", runPath, "test-code", ""), http.StatusNotFound)
	check(request("POST", sharedRun, "test-code", ""), http.StatusNotFound)
}

func TestRemoteConsoleRejectsUnselectedNetworkAndHost(t *testing.T) {
	service := newTestService(t)
	listener := &remoteListener{
		host: "192.168.1.20:8787", subnet: netip.MustParsePrefix("192.168.1.0/24"),
		endpoint: RemoteEndpoint{URL: "http://192.168.1.20:8787", AccessCode: "lan-code"},
	}
	handler := service.remoteHandler(listener)
	for _, test := range []struct {
		name   string
		url    string
		remote string
		status int
	}{
		{"local subnet", listener.endpoint.URL, "192.168.1.21:9000", http.StatusOK},
		{"other subnet", listener.endpoint.URL, "192.168.2.21:9000", http.StatusForbidden},
		{"tailnet peer", listener.endpoint.URL, "100.101.102.104:9000", http.StatusForbidden},
		{"different HTTP host", "http://different.example:8787", "192.168.1.21:9000", http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", test.url+"/", nil)
			r.RemoteAddr = test.remote
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("got %d, want %d", w.Code, test.status)
			}
		})
	}
}

func TestRemoteConsoleClosesListenerAndRotatesAccessCode(t *testing.T) {
	service := newTestService(t)
	if err := service.SetRemoteAccessCodeMode(remoteCodeRandom); err != nil {
		t.Fatal(err)
	}
	// A loopback listener is used only here to avoid depending on a real interface.
	address := remoteInterface{
		RemoteAddress: RemoteAddress{IP: "127.0.0.1", Network: "lan"},
		subnet:        netip.MustParsePrefix("127.0.0.1/32"),
	}
	start := func() RemoteEndpoint {
		t.Helper()
		service.remote.mu.Lock()
		defer service.remote.mu.Unlock()
		endpoints, err := service.startRemoteListeners([]remoteInterface{address})
		if err != nil {
			t.Fatal(err)
		}
		return endpoints[0]
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
	request := func(endpoint RemoteEndpoint, code string) (int, error) {
		t.Helper()
		r, err := http.NewRequest("GET", endpoint.URL+"/api/tasks", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+code)
		response, err := client.Do(r)
		if err != nil {
			return 0, err
		}
		defer response.Body.Close()
		return response.StatusCode, nil
	}
	first := start()
	if status, err := request(first, first.AccessCode); err != nil || status != http.StatusOK {
		t.Fatalf("first listener: %d, %v", status, err)
	}
	service.StopRemoteConsole()
	if _, err := request(first, first.AccessCode); err == nil {
		t.Fatal("closed listener still accepts requests")
	}
	second := start()
	if status, err := request(second, first.AccessCode); err != nil || status != http.StatusUnauthorized {
		t.Fatalf("old access code: %d, %v", status, err)
	}
	if status, err := request(second, second.AccessCode); err != nil || status != http.StatusOK {
		t.Fatalf("new access code: %d, %v", status, err)
	}
}

func TestRemoteConsoleDefaultFixedAccessCodesPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixed-codes.db")
	openService := func() *LauncherService {
		t.Helper()
		service, err := NewLauncherServiceAt(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = service.Close() })
		return service
	}
	service := openService()
	state, err := service.GetRemoteConsoleState()
	if err != nil || state.AccessCodeMode != remoteCodeFixed {
		t.Fatalf("default mode = %q, %v", state.AccessCodeMode, err)
	}
	addresses := []remoteInterface{
		{RemoteAddress: RemoteAddress{IP: "127.0.0.1", Network: "lan"}, subnet: netip.MustParsePrefix("127.0.0.1/32")},
		{RemoteAddress: RemoteAddress{IP: "127.0.0.1", Network: "tailscale"}, subnet: netip.MustParsePrefix("127.0.0.1/32")},
	}
	start := func(service *LauncherService) []RemoteEndpoint {
		t.Helper()
		service.remote.mu.Lock()
		defer service.remote.mu.Unlock()
		endpoints, err := service.startRemoteListeners(addresses)
		if err != nil {
			t.Fatal(err)
		}
		return endpoints
	}
	first := start(service)
	if first[0].AccessCode == "" || first[1].AccessCode == "" || first[0].AccessCode == first[1].AccessCode {
		t.Fatal("each network must get its own nonempty access code")
	}
	if err := service.SetRemoteAccessCodeMode(remoteCodeRandom); err == nil {
		t.Fatal("active console must keep its access code mode")
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	service = openService()
	second := start(service)
	for index := range first {
		if first[index].AccessCode != second[index].AccessCode {
			t.Fatal("fixed access code changed after application restart")
		}
	}
	appState, err := service.GetState()
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range appState.Settings {
		if setting.Value == first[0].AccessCode || setting.Value == first[1].AccessCode {
			t.Fatal("fixed access code was returned in general settings")
		}
	}
	service.StopRemoteConsole()
	if err := service.SetRemoteAccessCodeMode(remoteCodeRandom); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	service = openService()
	state, err = service.GetRemoteConsoleState()
	if err != nil || state.AccessCodeMode != remoteCodeRandom {
		t.Fatalf("saved mode = %q, %v", state.AccessCodeMode, err)
	}
	random := start(service)
	for index := range first {
		if first[index].AccessCode == random[index].AccessCode {
			t.Fatal("random mode reused a fixed code")
		}
	}
	service.StopRemoteConsole()
	if err := service.SetRemoteAccessCodeMode(remoteCodeFixed); err != nil {
		t.Fatal(err)
	}
	last := start(service)
	for index := range first {
		if first[index].AccessCode != last[index].AccessCode {
			t.Fatal("returning to fixed mode must restore the network's saved code")
		}
	}
}

func TestRemoteConsoleTaskMetadataAndCustomIcons(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test fixture uses a POSIX shell")
	}
	service := newTestService(t)
	// Minimal 1x1 transparent PNG
	pngDataURL := "custom:data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

	publicGroup, err := service.CreateGroup(GroupInput{Name: "开发", Icon: pngDataURL})
	if err != nil {
		t.Fatal(err)
	}
	privateGroup, err := service.CreateGroup(GroupInput{Name: "私有", Icon: pngDataURL})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ok.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho ok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	lucideEntry, err := service.CreateEntry(EntryInput{
		GroupID: publicGroup.ID, Name: "构建项目", Icon: "Rocket", Color: "紫色",
		ScriptPath: path, AllowRemote: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	emojiEntry, err := service.CreateEntry(EntryInput{
		GroupID: publicGroup.ID, Name: "部署", Icon: "emoji:🚀", Color: "绿色",
		ScriptPath: path, AllowRemote: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	imgEntry, err := service.CreateEntry(EntryInput{
		GroupID: publicGroup.ID, Name: "自定义", Icon: pngDataURL,
		ScriptPath: path, AllowRemote: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	privateEntry, err := service.CreateEntry(EntryInput{
		GroupID: privateGroup.ID, Name: "仅本地", Icon: pngDataURL,
		ScriptPath: path, AllowRemote: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	listener := &remoteListener{
		host:     "100.101.102.103:8787",
		subnet:   tailscaleIPv4,
		endpoint: RemoteEndpoint{URL: "http://100.101.102.103:8787", AccessCode: "meta-code"},
	}
	handler := service.remoteHandler(listener)
	do := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", listener.endpoint.URL+path, nil)
		r.RemoteAddr = "100.101.102.104:12345"
		r.Header.Set("Authorization", "Bearer meta-code")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	resp := do("/api/tasks")
	if resp.Code != http.StatusOK {
		t.Fatalf("tasks status = %d: %s", resp.Code, resp.Body)
	}
	var got []remoteTask
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d tasks, want 3", len(got))
	}
	byID := map[int64]remoteTask{}
	for _, task := range got {
		byID[task.ID] = task
	}
	if byID[lucideEntry.ID].Color != "purple" || byID[lucideEntry.ID].Icon.Kind != "lucide" || !strings.Contains(byID[lucideEntry.ID].Icon.Value, "<path") {
		t.Fatalf("unexpected lucide task: %#v", byID[lucideEntry.ID])
	}
	if byID[emojiEntry.ID].Color != "green" || byID[emojiEntry.ID].Icon.Kind != "emoji" || byID[emojiEntry.ID].Icon.Value != "🚀" {
		t.Fatalf("unexpected emoji task: %#v", byID[emojiEntry.ID])
	}
	if byID[imgEntry.ID].Color != remoteColorKey("", imgEntry.ID) || byID[imgEntry.ID].Icon.Kind != "image" || byID[imgEntry.ID].Icon.Hash == "" {
		t.Fatalf("unexpected image task: %#v", byID[imgEntry.ID])
	}
	if byID[imgEntry.ID].GroupIcon.Kind != "image" || byID[imgEntry.ID].GroupIcon.Hash == "" {
		t.Fatalf("unexpected group icon: %#v", byID[imgEntry.ID].GroupIcon)
	}

	// Custom icon endpoints enforce remote authorization
	if iconResp := do("/api/tasks/" + strconv.FormatInt(imgEntry.ID, 10) + "/icon"); iconResp.Code != http.StatusOK || iconResp.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected allowed task icon png, got %d %q", iconResp.Code, iconResp.Header().Get("Content-Type"))
	}
	if iconResp := do("/api/tasks/" + strconv.FormatInt(privateEntry.ID, 10) + "/icon"); iconResp.Code != http.StatusNotFound {
		t.Fatalf("private task icon should be 404, got %d", iconResp.Code)
	}
	if iconResp := do("/api/tasks/" + strconv.FormatInt(lucideEntry.ID, 10) + "/icon"); iconResp.Code != http.StatusNotFound {
		t.Fatalf("non-image task icon should be 404, got %d", iconResp.Code)
	}
	if iconResp := do("/api/groups/" + strconv.FormatInt(publicGroup.ID, 10) + "/icon"); iconResp.Code != http.StatusOK || iconResp.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected allowed group icon png, got %d %q", iconResp.Code, iconResp.Header().Get("Content-Type"))
	}
	if iconResp := do("/api/groups/" + strconv.FormatInt(privateGroup.ID, 10) + "/icon"); iconResp.Code != http.StatusNotFound {
		t.Fatalf("private group icon should be 404, got %d", iconResp.Code)
	}
}

func TestRemoteProtocolSelection(t *testing.T) {
	const ts = "100.64.0.3"
	const lan = "192.168.0.8"
	all := []remoteInterface{{RemoteAddress: RemoteAddress{IP: ts, Network: "tailscale"}}, {RemoteAddress: RemoteAddress{IP: lan, Network: "lan"}}}
	cert := &TailscaleHTTPS{ip: ts}
	for _, tc := range []struct {
		name  string
		opts  RemoteConsoleConfig
		tls   *TailscaleHTTPS
		count int
	}{
		{"http", RemoteConsoleConfig{HTTPAddresses: []string{ts}, HTTPPort: 8787}, nil, 1},
		{"https", RemoteConsoleConfig{HTTPSAddress: ts, HTTPSPort: 8788}, cert, 1},
		{"lan and https same port", RemoteConsoleConfig{HTTPAddresses: []string{lan}, HTTPPort: 8787, HTTPSAddress: ts, HTTPSPort: 8787}, cert, 2},
		{"all", RemoteConsoleConfig{HTTPAddresses: []string{ts, lan}, HTTPPort: 8787, HTTPSAddress: ts, HTTPSPort: 8788}, cert, 3},
		{"collision", RemoteConsoleConfig{HTTPAddresses: []string{ts}, HTTPPort: 8787, HTTPSAddress: ts, HTTPSPort: 8787}, cert, 0},
		{"no cert", RemoteConsoleConfig{HTTPAddresses: []string{ts}, HTTPPort: 8787, HTTPSAddress: ts, HTTPSPort: 8788}, nil, 0},
		{"invalid HTTP", RemoteConsoleConfig{HTTPAddresses: []string{ts}, HTTPPort: 1023}, nil, 0},
		{"invalid HTTPS", RemoteConsoleConfig{HTTPSAddress: ts, HTTPSPort: 65536}, cert, 0},
		{"lan cannot use tailscale cert", RemoteConsoleConfig{HTTPSAddress: lan, HTTPSPort: 8788}, cert, 0},
		{"disabled", RemoteConsoleConfig{}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.opts.listeners(all, tc.tls)
			if (err != nil) != (tc.count == 0) || len(got) != tc.count {
				t.Fatalf("listeners %d, err %v", len(got), err)
			}
		})
	}
}

func TestRemoteSecondBindFailureReleasesFirstPort(t *testing.T) {
	s := newTestService(t)
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().(*net.TCPAddr)
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	adapter := remoteInterface{RemoteAddress: RemoteAddress{IP: "127.0.0.1", Network: "tailscale"}, port: addr.Port}
	if _, err := s.startRemoteListeners([]remoteInterface{adapter, adapter}); err == nil {
		t.Fatal("expected second bind to fail")
	}
	if len(s.remote.listeners) != 0 {
		t.Fatal("partially started console")
	}
	check, err := net.Listen("tcp4", addr.String())
	if err != nil {
		t.Fatal("first listener leaked", err)
	}
	check.Close()
}
