package launcher

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/netip"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

// TailscaleHTTPS is prepared before binding so certificate acquisition never
// holds the console mutex or silently falls back to plaintext.
type TailscaleHTTPS struct {
	ip, domain string
	cert       tls.Certificate
}

func tailscaleCLI() (string, error) {
	if path, err := exec.LookPath("tailscale"); err == nil {
		return path, nil
	}
	if runtime.GOOS == "darwin" {
		for _, candidate := range []string{"/usr/local/bin/tailscale", "/opt/homebrew/bin/tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"} {
			if path, err := exec.LookPath(candidate); err == nil {
				return path, nil
			}
		}
	}
	return "", errors.New("未找到 Tailscale CLI，请先安装 tailscale 命令")
}

func tailscaleDomain(status []byte, ip string) (string, error) {
	var node struct {
		BackendState string
		CertDomains  []string
		Self         struct {
			DNSName      string
			TailscaleIPs []string
		}
	}
	if json.Unmarshal(status, &node) != nil || node.BackendState != "Running" {
		return "", errors.New("请先连接 Tailscale")
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || !tailscaleIPv4.Contains(addr) || !slices.Contains(node.Self.TailscaleIPs, ip) {
		return "", errors.New("请选择本机 Tailscale 地址")
	}
	domain := strings.TrimSuffix(strings.ToLower(node.Self.DNSName), ".")
	if !strings.HasSuffix(domain, ".ts.net") || strings.HasPrefix(domain, "-") || !slices.Contains(node.CertDomains, domain) {
		return "", errors.New("请在 Tailscale 管理台的 DNS 页面启用 MagicDNS 和 HTTPS 证书")
	}
	return domain, nil
}

func PrepareTailscaleHTTPS(ctx context.Context, ip string) (*TailscaleHTTPS, error) {
	cli, err := tailscaleCLI()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	status, err := exec.CommandContext(ctx, cli, "status", "--json").Output()
	if err != nil {
		return nil, errors.New("无法读取 Tailscale 状态，请检查 CLI 和连接")
	}
	domain, err := tailscaleDomain(status, ip)
	if err != nil {
		return nil, err
	}
	pem, err := exec.CommandContext(ctx, cli, "cert", "--cert-file=-", "--key-file=-", domain).Output()
	if err != nil {
		return nil, errors.New("无法获取 Tailscale 证书，请检查证书权限或稍后重试")
	}
	defer clear(pem)
	cert, err := tls.X509KeyPair(pem, pem)
	if err != nil || cert.Leaf == nil || cert.Leaf.VerifyHostname(domain) != nil || time.Now().After(cert.Leaf.NotAfter) || time.Now().Before(cert.Leaf.NotBefore) {
		return nil, errors.New("Tailscale 证书无效或与本机域名不符")
	}
	return &TailscaleHTTPS{ip: ip, domain: domain, cert: cert}, nil
}
