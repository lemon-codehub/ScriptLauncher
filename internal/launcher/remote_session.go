package launcher

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	remoteDay       = 24 * time.Hour
	remoteIdleLimit = 180 * remoteDay
	remoteLongLimit = 365 * remoteDay
)

// expires_at is the immutable hard deadline, also used for the cookie.
// An empty last_used_at belongs to a pre-upgrade fixed 30-day session.
const activeSession = "expires_at > ? AND (last_used_at = 0 OR last_used_at > ?)"

func remoteLifetime(choice string) time.Duration {
	switch choice {
	case "", "30":
		return 30 * remoteDay // compatibility with old clients
	case "90":
		return 90 * remoteDay
	case "long":
		return remoteLongLimit
	default:
		return 0
	}
}

func remoteClient(ua string) string {
	// Store a coarse label, never the raw user-agent or network address.
	device, browser := "未知设备", "其他浏览器"
	switch {
	case strings.Contains(ua, "iPhone"):
		device = "iPhone"
	case strings.Contains(ua, "iPad"):
		device = "iPad"
	case strings.Contains(ua, "Android"):
		device = "Android"
	case strings.Contains(ua, "Windows"):
		device = "Windows"
	case strings.Contains(ua, "Macintosh"):
		device = "Mac"
	case strings.Contains(ua, "Linux"):
		device = "Linux"
	}
	switch {
	case strings.Contains(ua, "Edg"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/"), strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "SamsungBrowser/"):
		browser = "Samsung Internet"
	case strings.Contains(ua, "MiuiBrowser/"):
		browser = "小米浏览器"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	return device + " · " + browser
}

type RemoteDevice struct {
	ID                         []byte
	Client, Network            string
	Created, LastUsed, Expires time.Time
	Duration                   string
}

func (s *LauncherService) RemoteDevices() ([]RemoteDevice, error) {
	now := time.Now()
	rows, err := s.db.Query("SELECT id,client,network,created_at,last_used_at,expires_at FROM remote_sessions WHERE "+activeSession+" ORDER BY last_used_at DESC, expires_at DESC", now.Unix(), now.Add(-remoteIdleLimit).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var devices []RemoteDevice
	for rows.Next() {
		var d RemoteDevice
		var created, last, expires int64
		if err := rows.Scan(&d.ID, &d.Client, &d.Network, &created, &last, &expires); err != nil {
			return nil, err
		}
		if d.Client == "" {
			d.Client = "旧版授权设备"
		}
		if created == 0 {
			created = expires - int64((30*remoteDay)/time.Second)
		}
		d.Created = time.Unix(created, 0)
		if last > 0 {
			d.LastUsed = time.Unix(last, 0)
		}
		d.Expires = time.Unix(expires, 0)
		switch d.Expires.Sub(d.Created) {
		case remoteLongLimit:
			d.Duration = "长期"
			if idle := d.LastUsed.Add(remoteIdleLimit); idle.Before(d.Expires) {
				d.Expires = idle
			}
		case 90 * remoteDay:
			d.Duration = "90 天"
		default:
			d.Duration = "30 天"
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

func (s *LauncherService) RevokeRemoteDevice(id []byte) error {
	_, err := s.db.Exec("DELETE FROM remote_sessions WHERE id=?", id)
	return err
}

// Passive task/log polling must neither extend a session nor look like a
// user visit. Checking the deadlines in the UPDATE prevents revival.
func (s *LauncherService) checkDevice(ctx context.Context, id []byte, now time.Time, active bool, client, network string) (bool, error) {
	cutoff := now.Add(-remoteIdleLimit).Unix()
	if active {
		result, err := s.db.ExecContext(ctx, `UPDATE remote_sessions SET last_used_at=MAX(last_used_at, ?),
 client=CASE WHEN client='' THEN ? ELSE client END,
 network=CASE WHEN network='' THEN ? ELSE network END
 WHERE id=? AND `+activeSession, now.Unix(), client, network, id, now.Unix(), cutoff)
		if err != nil {
			return false, err
		}
		count, err := result.RowsAffected()
		return count == 1, err
	}
	var valid bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM remote_sessions WHERE id=? AND "+activeSession+")", id, now.Unix(), cutoff).Scan(&valid)
	return valid, err
}

// Cookies span ports. Require a second, origin-scoped random value in an
// explicit header, even for reads. Never persist the access code in the browser.
func (l *remoteListener) sessionCookie(value string, maxAge int) *http.Cookie {
	_, port, _ := net.SplitHostPort(l.host)
	return &http.Cookie{Name: "sl-device-" + port, Value: value,
		Path: "/api/", HttpOnly: true, Secure: strings.HasPrefix(l.endpoint.URL, "https://"),
		SameSite: http.SameSiteStrictMode, MaxAge: maxAge}
}

func (l *remoteListener) sessionID(secret, nonce string) []byte {
	sum := sha256.Sum256([]byte(strings.Join([]string{l.endpoint.URL, l.endpoint.AccessCode, secret, nonce}, "\x00")))
	return sum[:]
}

func (s *LauncherService) authorizeRemote(w http.ResponseWriter, r *http.Request, l *remoteListener) bool {
	auth := r.Header.Get("Authorization")
	if subtle.ConstantTimeCompare([]byte(auth), []byte("Bearer "+l.endpoint.AccessCode)) == 1 {
		return true
	}
	nonce, ok := strings.CutPrefix(auth, "Device ")
	cookie, err := r.Cookie(l.sessionCookie("", 0).Name)
	if ok && len(nonce) == 32 && err == nil && len(cookie.Value) == 32 {
		active := r.Header.Get("X-Launcher-Active") == "1" || r.Method == http.MethodPost
		valid, err := s.checkDevice(r.Context(), l.sessionID(cookie.Value, nonce), time.Now(), active, remoteClient(r.UserAgent()), l.endpoint.Network)
		if err != nil {
			remoteError(w, http.StatusServiceUnavailable, "暂时无法验证设备，请重试")
			return false
		}
		if valid {
			return true
		}
	}
	remoteError(w, http.StatusUnauthorized, "访问码或设备授权已失效，请重新输入桌面端的访问码")
	return false
}

func (s *LauncherService) registerRemoteSessions(mux *http.ServeMux, l *remoteListener) {
	mux.HandleFunc("HEAD /api/session", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		// Only a fresh access code can issue a new authorization.
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			remoteError(w, http.StatusForbidden, "请使用访问码授权")
			return
		}
		ttl := remoteLifetime(r.URL.Query().Get("duration"))
		if ttl == 0 {
			remoteError(w, http.StatusBadRequest, "无效的设备授权时长")
			return
		}
		var data [48]byte
		rand.Read(data[:])
		secret := base64.RawURLEncoding.EncodeToString(data[:24])
		nonce := base64.RawURLEncoding.EncodeToString(data[24:])
		now := time.Now()
		_, err := s.db.ExecContext(r.Context(), "DELETE FROM remote_sessions WHERE NOT ("+activeSession+")", now.Unix(), now.Add(-remoteIdleLimit).Unix())
		if err == nil {
			_, err = s.db.ExecContext(r.Context(), `INSERT INTO remote_sessions(id,expires_at,created_at,last_used_at,client,network)
 VALUES(?,?,?,?,?,?)`, l.sessionID(secret, nonce), now.Add(ttl).Unix(), now.Unix(), now.Unix(), remoteClient(r.UserAgent()), l.endpoint.Network)
		}
		if err != nil {
			remoteError(w, http.StatusServiceUnavailable, "无法保存设备授权")
			return
		}
		http.SetCookie(w, l.sessionCookie(secret, int(ttl.Seconds())))
		remoteJSON(w, http.StatusCreated, map[string]string{"nonce": nonce})
	})
	mux.HandleFunc("DELETE /api/session", func(w http.ResponseWriter, r *http.Request) {
		if nonce, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device "); ok {
			cookie, _ := r.Cookie(l.sessionCookie("", 0).Name)
			if _, err := s.db.ExecContext(r.Context(), "DELETE FROM remote_sessions WHERE id=?", l.sessionID(cookie.Value, nonce)); err != nil {
				remoteError(w, http.StatusServiceUnavailable, "无法撤销设备授权")
				return
			}
			http.SetCookie(w, l.sessionCookie("", -1))
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// ResetRemoteAccess invalidates both saved browser sessions and any copies of
// quick links. The next start generates new codes for each selected network.
func (s *LauncherService) ResetRemoteAccess() error {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	if len(s.remote.listeners) > 0 {
		return errors.New("请先停止远程控制台")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM remote_sessions"); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM remote_access_codes"); err != nil {
		return err
	}
	return tx.Commit()
}
