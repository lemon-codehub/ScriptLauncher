package launcher

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
	"time"
)

func TestRemoteDeviceSession(t *testing.T) {
	s := newTestService(t)
	l := &remoteListener{host: "console.example:8787", subnet: tailscaleIPv4, endpoint: RemoteEndpoint{URL: "https://console.example:8787", AccessCode: "example"}}
	h := s.remoteHandler(l)
	var cookie *http.Cookie
	request := func(method, path, auth string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, l.endpoint.URL+path, nil)
		r.RemoteAddr = "100.64.0.1:1010"
		r.Header.Set("Authorization", auth)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, expected, w.Body)
		}
		return w
	}
	issue := func() string {
		w := request("POST", "/api/session", "Bearer example", 201)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("missing session cookie")
		}
		cookie = cookies[0]
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 30*86400 || cookie.Path != "/api/" {
			t.Fatal("invalid session cookie attributes")
		}
		var body struct{ Nonce string }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Nonce) != 32 {
			t.Fatal("invalid nonce")
		}
		return "Device " + body.Nonce
	}
	request("POST", "/api/session", "Bearer wrong", 401)
	device := issue()
	request("GET", "/api/tasks", "", 401)
	saved := cookie
	cookie = nil
	request("GET", "/api/tasks", device, 401)
	cookie = saved
	request("GET", "/api/tasks", device, 200)
	request("POST", "/api/session", device, 403)
	l.endpoint.AccessCode = "rotated"
	request("GET", "/api/tasks", device, 401)
	l.endpoint.AccessCode = "example"
	h = s.remoteHandler(l)
	request("GET", "/api/tasks", device, 200)
	w := request("DELETE", "/api/session", device, 204)
	if w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("cookie not expired")
	}
	request("GET", "/api/tasks", device, 401)
	device = issue()
	if _, err := s.db.Exec("UPDATE remote_sessions SET expires_at=0"); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/tasks", device, 401)
	device = issue()
	if err := s.ResetRemoteAccess(); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/tasks", device, 401)
	for _, size := range []int{192, 512} {
		w := request("GET", "/logo-"+strconv.Itoa(size)+".png", "", 200)
		if cfg, err := png.DecodeConfig(w.Body); err != nil || cfg.Width != size || cfg.Height != size {
			t.Fatalf("invalid icon %d: %v", size, err)
		}
	}
}

func TestRemoteHTTPS(t *testing.T) {
	status := []byte(`{"BackendState":"Running","Self":{"TailscaleIPs":["100.64.0.2"],"DNSName":"mac.test.ts.net."},"CertDomains":["mac.test.ts.net"]}`)
	domain, err := tailscaleDomain(status, "100.64.0.2")
	if domain != "mac.test.ts.net" || err != nil {
		t.Fatal(domain, err)
	}
	if _, err = tailscaleDomain(status, "100.64.0.3"); err == nil {
		t.Fatal("accepted wrong address")
	}
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	cfg := &TailscaleHTTPS{ip: "127.0.0.1", domain: "example.com", cert: fixture.TLS.Certificates[0]}
	s := newTestService(t)
	if err := s.SetRemoteAccessCodeMode(remoteCodeRandom); err != nil {
		t.Fatal(err)
	}
	adapter := remoteInterface{RemoteAddress: RemoteAddress{IP: cfg.ip, Network: "tailscale"}, subnet: netip.MustParsePrefix("127.0.0.1/32")}
	options := RemoteConsoleConfig{HTTPAddresses: []string{cfg.ip}, HTTPPort: 8787, HTTPSAddress: cfg.ip, HTTPSPort: 8788}
	selected, err := options.listeners([]remoteInterface{adapter}, cfg)
	if err != nil || len(selected) != 2 || selected[0].port != 8788 || selected[0].https != cfg || selected[1].port != 8787 || selected[1].https != nil {
		t.Fatal("incorrect dual protocol listeners", err)
	}
	// Let the OS allocate free ports on loopback for the actual handshake.
	selected[0].port, selected[1].port = 0, 0
	eps, err := s.startRemoteListeners(selected)
	if err != nil {
		t.Fatal(err)
	}
	defer s.StopRemoteConsole()
	if eps[0].AccessCode == "" || eps[0].AccessCode != eps[1].AccessCode {
		t.Fatal("Tailscale random code must be shared within a single start")
	}
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
	}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 5 * time.Second}
	for i, ep := range eps {
		req, err := http.NewRequest("GET", ep.URL+"/api/tasks", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+ep.AccessCode)
		for _, origin := range []string{ep.URL, eps[1-i].URL} {
			req.Header.Set("Origin", origin)
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			want := http.StatusOK
			if origin != ep.URL {
				want = http.StatusForbidden
			}
			if (res.TLS != nil) != (i == 0) || res.StatusCode != want {
				t.Fatalf("%s origin %s: TLS=%t, status=%d", ep.URL, origin, res.TLS != nil, res.StatusCode)
			}
		}
	}
	s.StopRemoteConsole()
	for _, ep := range eps {
		if res, err := client.Get(ep.URL); err == nil {
			res.Body.Close()
			t.Fatal("listener still active", ep.URL)
		}
	}
}

func TestRemoteRememberDurationsAndRevocation(t *testing.T) {
	s := newTestService(t)
	l := &remoteListener{host: "100.64.0.1:8787", subnet: tailscaleIPv4, endpoint: RemoteEndpoint{URL: "http://100.64.0.1:8787", Network: "tailscale", AccessCode: "demo"}}
	handler := s.remoteHandler(l)
	issue := func(choice string, days int) []byte {
		t.Helper()
		r := httptest.NewRequest("POST", l.endpoint.URL+"/api/session?duration="+choice, nil)
		r.RemoteAddr = "100.64.0.2:1234"
		r.Header.Set("Authorization", "Bearer demo")
		r.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) Chrome/140.0 Mobile Safari/537.36")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if days == 0 {
			if w.Code != 400 {
				t.Fatal("invalid duration accepted")
			}
			return nil
		}
		if w.Code != 201 || w.Result().Cookies()[0].MaxAge != days*86400 {
			t.Fatal("incorrect duration for", choice)
		}
		var data struct{ Nonce string }
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return l.sessionID(w.Result().Cookies()[0].Value, data.Nonce)
	}
	issue("forever", 0)
	a := issue("long", 365)
	b := issue("long", 365)
	c := issue("30", 30)
	d := issue("90", 90)
	devices, err := s.RemoteDevices()
	if err != nil || len(devices) != 4 {
		t.Fatal(len(devices), err)
	}
	for _, item := range devices {
		if item.Client != "Android · Chrome" || item.Network != "tailscale" {
			t.Fatal("incorrect device metadata")
		}
		if item.Duration == "长期" && item.Expires.Sub(item.Created) != 180*remoteDay {
			t.Fatal("initial idle deadline")
		}
	}
	if err := s.RevokeRemoteDevice(c); err != nil {
		t.Fatal(err)
	}
	check := func(id []byte, day int, active, want bool) {
		t.Helper()
		var start int64
		if err := s.db.QueryRow("SELECT created_at FROM remote_sessions WHERE id=?", id).Scan(&start); err != nil && want {
			t.Fatal(err)
		}
		ok, err := s.checkDevice(t.Context(), id, time.Unix(start, 0).Add(time.Duration(day)*remoteDay), active, "", "")
		if err != nil || ok != want {
			t.Fatalf("day %d, active=%t: got %t, want %t, %v", day, active, ok, want, err)
		}
	}
	check(c, 1, true, false)
	check(d, 89, true, true)
	check(d, 90, true, false)
	check(a, 179, false, true)
	check(a, 180, true, false)
	check(b, 179, true, true)
	check(b, 181, true, true)
	check(b, 351, true, true)
	check(b, 364, true, true)
	check(b, 365, true, false)
}

func TestRemoteExistingSessionUpgrade(t *testing.T) {
	s := newTestService(t)
	if _, err := s.db.Exec("DROP TABLE remote_sessions; CREATE TABLE remote_sessions(id BLOB PRIMARY KEY, expires_at INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	id := []byte("legacy")
	expiry := time.Now().Add(7 * remoteDay).Unix()
	if _, err := s.db.Exec("INSERT INTO remote_sessions VALUES (?,?)", id, expiry); err != nil {
		t.Fatal(err)
	}
	if err := migrateDatabase(s.db); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.checkDevice(t.Context(), id, time.Now(), true, "Mac · Safari", "lan"); err != nil || !ok {
		t.Fatal(err)
	}
	devices, err := s.RemoteDevices()
	if err != nil || len(devices) != 1 || devices[0].Client != "Mac · Safari" || devices[0].Duration != "30 天" || devices[0].Expires.Unix() != expiry {
		t.Fatal("legacy authorization changed", err)
	}
}
