package launcher

import (
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed remoteweb/index.html remoteweb/console.css remoteweb/console.js remoteweb/manifest.webmanifest remoteweb/sw.js
var remoteAssets embed.FS

// LogoPNG is the macOS appicon.icon rendition shared by About and the web console.
//
//go:embed remoteweb/logo.png
var LogoPNG []byte

var tailscaleIPv4 = netip.MustParsePrefix("100.64.0.0/10")

const (
	remoteCodeModeKey = "remote_access_code_mode"
	remoteCodeFixed   = "fixed"
	remoteCodeRandom  = "random"
)

type RemoteAddress struct {
	IP        string `json:"ip"`
	Interface string `json:"interface"`
	Network   string `json:"network"`
}

type RemoteEndpoint struct {
	URL        string `json:"url"`
	AccessCode string `json:"accessCode"`
	Network    string `json:"network"`
}

type RemoteConsoleState struct {
	Addresses      []RemoteAddress  `json:"addresses"`
	Endpoints      []RemoteEndpoint `json:"endpoints"`
	AccessCodeMode string           `json:"accessCodeMode"`
}

type remoteConsole struct {
	mu        sync.Mutex
	listeners []*remoteListener
	runs      map[int64]*remoteRun
	nextRunID int64
}

type remoteListener struct {
	server   *http.Server
	host     string
	subnet   netip.Prefix
	endpoint RemoteEndpoint
	closed   atomic.Bool
}

type remoteInterface struct {
	RemoteAddress
	subnet netip.Prefix
	port   int
	https  *TailscaleHTTPS
}

func remoteInterfaces() ([]remoteInterface, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var addresses []remoteInterface
	seen := make(map[string]bool)
	for _, adapter := range interfaces {
		if adapter.Flags&net.FlagUp == 0 || adapter.Flags&net.FlagLoopback != 0 {
			continue
		}
		values, err := adapter.Addrs()
		if err != nil {
			continue
		}
		for _, value := range values {
			prefix, err := netip.ParsePrefix(value.String())
			if err != nil || !prefix.Addr().Is4() {
				continue
			}
			ip := prefix.Addr()
			if seen[ip.String()] {
				continue
			}
			network := "lan"
			subnet := prefix.Masked()
			switch {
			case tailscaleIPv4.Contains(ip):
				network, subnet = "tailscale", tailscaleIPv4
			case !ip.IsPrivate():
				continue
			}
			seen[ip.String()] = true
			addresses = append(addresses, remoteInterface{
				RemoteAddress: RemoteAddress{IP: ip.String(), Interface: adapter.Name, Network: network},
				subnet:        subnet,
			})
		}
	}
	return addresses, nil
}

func (s *LauncherService) GetRemoteConsoleState() (RemoteConsoleState, error) {
	state := RemoteConsoleState{Addresses: []RemoteAddress{}, Endpoints: []RemoteEndpoint{}}
	interfaces, err := remoteInterfaces()
	if err != nil {
		return state, err
	}
	for _, adapter := range interfaces {
		state.Addresses = append(state.Addresses, adapter.RemoteAddress)
	}
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	state.AccessCodeMode, err = s.remoteAccessCodeMode()
	if err != nil {
		return state, err
	}
	for _, listener := range s.remote.listeners {
		if !listener.closed.Load() {
			state.Endpoints = append(state.Endpoints, listener.endpoint)
		}
	}
	return state, nil
}

func (s *LauncherService) remoteAccessCodeMode() (string, error) {
	var mode string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", remoteCodeModeKey).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return remoteCodeFixed, nil
	}
	return mode, err
}

func (s *LauncherService) SetRemoteAccessCodeMode(mode string) error {
	if mode != remoteCodeFixed && mode != remoteCodeRandom {
		return errors.New("请选择固定或随机访问码")
	}
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	if len(s.remote.listeners) != 0 {
		return errors.New("请先关闭远程控制台再更改访问码模式")
	}
	_, err := s.db.Exec(`
		INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, remoteCodeModeKey, mode)
	return err
}

func (s *LauncherService) accessCodeForNetwork(network, mode string) (string, error) {
	var secret [24]byte
	rand.Read(secret[:])
	code := base64.RawURLEncoding.EncodeToString(secret[:])
	if mode == remoteCodeRandom {
		return code, nil
	}
	if mode != remoteCodeFixed {
		return "", errors.New("访问码模式无效，请在桌面端重新选择")
	}
	// Keep credentials out of the general settings returned by GetState.
	if _, err := s.db.Exec(`
		INSERT INTO remote_access_codes(network, access_code) VALUES(?, ?)
		ON CONFLICT(network) DO NOTHING
	`, network, code); err != nil {
		return "", err
	}
	err := s.db.QueryRow("SELECT access_code FROM remote_access_codes WHERE network = ?", network).Scan(&code)
	return code, err
}

// HTTP binds the selected private IPs. HTTPS binds only the Tailscale IP,
// with the certificate's DNS name as its browser origin.
type RemoteConsoleConfig struct {
	HTTPAddresses []string
	HTTPPort      int
	HTTPSAddress  string
	HTTPSPort     int
}

func (cfg RemoteConsoleConfig) Validate() error {
	if len(cfg.HTTPAddresses) == 0 && cfg.HTTPSAddress == "" {
		return errors.New("请至少选择一个网络地址和访问协议")
	}
	if len(cfg.HTTPAddresses) > 2 {
		return errors.New("每种网络最多选择一个地址")
	}
	if len(cfg.HTTPAddresses) > 0 && (cfg.HTTPPort < 1024 || cfg.HTTPPort > 65535) {
		return errors.New("HTTP 端口须为 1024–65535")
	}
	if cfg.HTTPSAddress != "" {
		if cfg.HTTPSPort < 1024 || cfg.HTTPSPort > 65535 {
			return errors.New("HTTPS 端口须为 1024–65535")
		}
		for _, ip := range cfg.HTTPAddresses {
			if ip == cfg.HTTPSAddress && cfg.HTTPPort == cfg.HTTPSPort {
				return errors.New("同一 Tailscale 地址的 HTTP 和 HTTPS 端口不能相同")
			}
		}
	}
	return nil
}

func (cfg RemoteConsoleConfig) listeners(interfaces []remoteInterface, https *TailscaleHTTPS) ([]remoteInterface, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	available := make(map[string]remoteInterface, len(interfaces))
	for _, adapter := range interfaces {
		available[adapter.IP] = adapter
	}
	var selected []remoteInterface
	if cfg.HTTPSAddress != "" {
		adapter, ok := available[cfg.HTTPSAddress]
		if !ok || adapter.Network != "tailscale" || https == nil || https.ip != adapter.IP {
			return nil, errors.New("请确认 Tailscale 地址和 HTTPS 证书匹配")
		}
		adapter.port, adapter.https = cfg.HTTPSPort, https
		selected = append(selected, adapter)
	} else if https != nil {
		return nil, errors.New("请选择 HTTPS 地址")
	}
	networks := map[string]bool{}
	for _, ip := range cfg.HTTPAddresses {
		adapter, ok := available[ip]
		if !ok || networks[adapter.Network] || (adapter.Network == "tailscale" && cfg.HTTPSAddress != "" && ip != cfg.HTTPSAddress) {
			return nil, errors.New("请选择当前可用的网络地址，每种网络最多一个")
		}
		networks[adapter.Network] = true
		adapter.port = cfg.HTTPPort
		selected = append(selected, adapter)
	}
	return selected, nil
}

func (s *LauncherService) StartRemoteConsole(addresses []string, port int) ([]RemoteEndpoint, error) {
	return s.StartRemoteConsoleWithPorts(RemoteConsoleConfig{HTTPAddresses: addresses, HTTPPort: port}, nil)
}

func (s *LauncherService) StartRemoteConsoleWithPorts(cfg RemoteConsoleConfig, https *TailscaleHTTPS) ([]RemoteEndpoint, error) {
	interfaces, err := remoteInterfaces()
	if err != nil {
		return nil, err
	}
	selected, err := cfg.listeners(interfaces, https)
	if err != nil {
		return nil, err
	}
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	s.executionsMu.Lock()
	closing := s.closing
	s.executionsMu.Unlock()
	if closing {
		return nil, errors.New("应用正在退出")
	}
	if len(s.remote.listeners) != 0 {
		return nil, errors.New("请先关闭当前的远程控制台")
	}
	return s.startRemoteListeners(selected)
}

// The caller holds remote.mu while binding. Start serving only after all addresses bind.
func (s *LauncherService) startRemoteListeners(addresses []remoteInterface) ([]RemoteEndpoint, error) {
	mode, err := s.remoteAccessCodeMode()
	if err != nil {
		return nil, err
	}
	type pendingListener struct {
		socket net.Listener
		remote *remoteListener
	}
	pending := make([]pendingListener, 0, len(addresses))
	defer func() {
		for _, listener := range pending {
			_ = listener.socket.Close()
		}
	}()
	// Random codes rotate once per network on each start, not per protocol.
	codes := make(map[string]string)
	for _, address := range addresses {
		host := net.JoinHostPort(address.IP, strconv.Itoa(address.port))
		socket, err := net.Listen("tcp4", host)
		if err != nil {
			return nil, fmt.Errorf("无法监听 %s：%w", host, err)
		}
		code, ok := codes[address.Network]
		if !ok {
			code, err = s.accessCodeForNetwork(address.Network, mode)
			if err != nil {
				_ = socket.Close()
				return nil, fmt.Errorf("无法准备访问码：%w", err)
			}
			codes[address.Network] = code
		}
		bound := socket.Addr().String()
		scheme := "http://"
		if cfg := address.https; cfg != nil {
			scheme = "https://"
			bound = net.JoinHostPort(cfg.domain, strconv.Itoa(socket.Addr().(*net.TCPAddr).Port))
			socket = tls.NewListener(socket, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cfg.cert}})
		}
		listener := &remoteListener{
			host: bound, subnet: address.subnet,
			endpoint: RemoteEndpoint{URL: scheme + bound, AccessCode: code, Network: address.Network},
		}
		listener.server = &http.Server{
			Handler: s.remoteHandler(listener), MaxHeaderBytes: 16 * 1024,
			ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
			WriteTimeout: 25 * time.Second, IdleTimeout: 45 * time.Second,
		}
		pending = append(pending, pendingListener{socket, listener})
	}
	endpoints := make([]RemoteEndpoint, 0, len(pending))
	for _, item := range pending {
		s.remote.listeners = append(s.remote.listeners, item.remote)
		endpoints = append(endpoints, item.remote.endpoint)
		go s.serveRemoteListener(item.remote, item.socket)
	}
	pending = nil
	return endpoints, nil
}

func (s *LauncherService) serveRemoteListener(listener *remoteListener, socket net.Listener) {
	_ = listener.server.Serve(socket)
	listener.closed.Store(true)
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	for index, current := range s.remote.listeners {
		if current == listener {
			s.remote.listeners = append(s.remote.listeners[:index], s.remote.listeners[index+1:]...)
			break
		}
	}
}

func (s *LauncherService) StopRemoteConsole() {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	s.executionsMu.Lock()
	for _, listener := range s.remote.listeners {
		listener.closed.Store(true)
	}
	s.executionsMu.Unlock()
	for _, listener := range s.remote.listeners {
		_ = listener.server.Close()
	}
	s.remote.listeners = nil
}

func remoteStatic(name, contentType string) http.HandlerFunc {
	data, err := fs.ReadFile(remoteAssets, "remoteweb/"+name)
	return func(w http.ResponseWriter, _ *http.Request) {
		if err != nil {
			http.Error(w, "控制台资源不可用", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}
