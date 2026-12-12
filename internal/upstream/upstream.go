package upstream

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"agy-unlocker/internal/config"
	"agy-unlocker/internal/vault"
)

var (
	modWinHTTP  = syscall.NewLazyDLL("winhttp.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetIEProxyConfig = modWinHTTP.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procGlobalFree       = modKernel32.NewProc("GlobalFree")
)

type winHTTPCurrentUserIEProxyConfig struct {
	AutoDetect    int32
	AutoConfigURL *uint16
	Proxy         *uint16
	ProxyBypass   *uint16
}

// Resolved describes the selected outbound transport route.
type Resolved struct {
	Mode   string // "direct", "http-connect", "socks5"
	Source string
	URL    *url.URL
}

func (r Resolved) Display() string {
	if r.Mode == "direct" || r.URL == nil {
		return fmt.Sprintf("直连出站 (%s)", r.Source)
	}
	return fmt.Sprintf("%s (%s)", r.URL.String(), r.Source)
}

// ReadSystemProxy queries Windows WinHTTP current-user proxy settings.
func ReadSystemProxy() *url.URL {
	var cfg winHTTPCurrentUserIEProxyConfig
	ret, _, _ := procGetIEProxyConfig.Call(uintptr(unsafe.Pointer(&cfg)))
	defer func() {
		if cfg.AutoConfigURL != nil {
			procGlobalFree.Call(uintptr(unsafe.Pointer(cfg.AutoConfigURL)))
		}
		if cfg.Proxy != nil {
			procGlobalFree.Call(uintptr(unsafe.Pointer(cfg.Proxy)))
		}
		if cfg.ProxyBypass != nil {
			procGlobalFree.Call(uintptr(unsafe.Pointer(cfg.ProxyBypass)))
		}
	}()
	if ret == 0 || cfg.Proxy == nil {
		return nil
	}
	raw := utf16PtrToString(cfg.Proxy)
	return parseProxySpec(raw)
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	end := unsafe.Pointer(p)
	n := 0
	for *(*uint16)(end) != 0 && n < 4096 {
		end = unsafe.Pointer(uintptr(end) + 2)
		n++
	}
	slice := unsafe.Slice(p, n)
	return syscall.UTF16ToString(slice)
}

func parseProxySpec(spec string) *url.URL {
	s := strings.TrimSpace(spec)
	if s == "" {
		return nil
	}
	if !strings.Contains(s, "=") {
		return normalizeProxyURL(s, "http")
	}
	items := make(map[string]string)
	for _, part := range strings.Split(s, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			items[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
		}
	}
	if v, ok := items["https"]; ok && v != "" {
		return normalizeProxyURL(v, "http")
	}
	if v, ok := items["http"]; ok && v != "" {
		return normalizeProxyURL(v, "http")
	}
	if v, ok := items["socks"]; ok && v != "" {
		return normalizeProxyURL(v, "socks5")
	}
	return nil
}

func normalizeProxyURL(raw, defaultScheme string) *url.URL {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if !strings.Contains(s, "://") {
		s = defaultScheme + "://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	if u.Port() == "" {
		switch strings.ToLower(u.Scheme) {
		case "socks5", "socks5h", "socks":
			u.Host = net.JoinHostPort(u.Hostname(), "1080")
		case "https":
			u.Host = net.JoinHostPort(u.Hostname(), "443")
		default:
			u.Host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	return u
}

func isSelfLoop(u *url.URL, listenPort int) bool {
	if u == nil || listenPort <= 0 {
		return false
	}
	if u.Port() != fmt.Sprintf("%d", listenPort) {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1" || IsLocalInterfaceIP(h)
}

// Resolve picks the active upstream route dynamically based on current settings and OS state.
func Resolve(settings config.Settings, activeListenPort int) Resolved {
	switch settings.UpstreamMode {
	case config.UpstreamDirect:
		return Resolved{Mode: "direct", Source: "手动直连"}
	case config.UpstreamManual:
		u := normalizeProxyURL(settings.ManualUpstream, "http")
		if u != nil && !isSelfLoop(u, activeListenPort) {
			return classifyURL(u, "手动配置")
		}
		return Resolved{Mode: "direct", Source: "手动配置无效/已回退直连"}
	default:
		if sysU := ReadSystemProxy(); sysU != nil && !isSelfLoop(sysU, activeListenPort) {
			return classifyURL(sysU, "Windows 系统代理")
		}
		for _, envKey := range []string{"AGY_UPSTREAM_PROXY", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
			if val := strings.TrimSpace(os.Getenv(envKey)); val != "" {
				if u := normalizeProxyURL(val, "http"); u != nil && !isSelfLoop(u, activeListenPort) {
					return classifyURL(u, "环境变量:"+envKey)
				}
			}
		}
		return Resolved{Mode: "direct", Source: "自动探测(当前无系统代理)"}
	}
}

func classifyURL(u *url.URL, source string) Resolved {
	scheme := strings.ToLower(u.Scheme)
	if strings.HasPrefix(scheme, "socks") {
		return Resolved{Mode: "socks5", Source: source, URL: u}
	}
	return Resolved{Mode: "http-connect", Source: source, URL: u}
}

// DialTunnel establishes a raw TCP stream to targetAddr ("host:port") via the resolved route.
func DialTunnel(ctx context.Context, route Resolved, targetAddr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if route.Mode == "direct" || route.URL == nil {
		return dialer.DialContext(ctx, "tcp", targetAddr)
	}
	if route.Mode == "socks5" {
		return dialSOCKS5(ctx, dialer, route.URL, targetAddr)
	}
	return dialHTTPConnect(ctx, dialer, route.URL, targetAddr)
}

func dialHTTPConnect(ctx context.Context, dialer *net.Dialer, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	rawConn, err := dialer.DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, fmt.Errorf("连接上游代理 %s 失败: %w", proxyURL.Host, err)
	}
	var conn net.Conn = rawConn
	if strings.EqualFold(proxyURL.Scheme, "https") {
		tlsConn := tls.Client(rawConn, &tls.Config{ServerName: proxyURL.Hostname()})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			rawConn.Close()
			return nil, err
		}
		conn = tlsConn
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	}

	var reqBuilder strings.Builder
	fmt.Fprintf(&reqBuilder, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Connection: Keep-Alive\r\n", targetAddr, targetAddr)
	if proxyURL.User != nil {
		pw, _ := proxyURL.User.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + pw))
		fmt.Fprintf(&reqBuilder, "Proxy-Authorization: Basic %s\r\n", cred)
	}
	reqBuilder.WriteString("\r\n")

	if _, err := io.WriteString(conn, reqBuilder.String()); err != nil {
		conn.Close()
		return nil, err
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("读取上游 CONNECT 响应失败: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("上游代理拒绝 CONNECT %s: %s", targetAddr, resp.Status)
	}
	_ = conn.SetDeadline(time.Time{})

	if br.Buffered() > 0 {
		buf, _ := br.Peek(br.Buffered())
		copied := append([]byte(nil), buf...)
		return &prefixedConn{Conn: conn, prefix: copied}, nil
	}
	return conn, nil
}

func dialSOCKS5(ctx context.Context, dialer *net.Dialer, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, err
	}
	var portNum uint16
	_, err = fmt.Sscanf(portStr, "%d", &portNum)
	if err != nil {
		return nil, err
	}

	conn, err := dialer.DialContext(ctx, "tcp", proxyURL.Host)
	if err != nil {
		return nil, fmt.Errorf("连接 SOCKS5 代理 %s 失败: %w", proxyURL.Host, err)
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	hasAuth := proxyURL.User != nil && proxyURL.User.Username() != ""
	greeting := []byte{0x05, 0x01, 0x00}
	if hasAuth {
		greeting = []byte{0x05, 0x02, 0x00, 0x02}
	}
	if _, err := conn.Write(greeting); err != nil {
		conn.Close()
		return nil, err
	}
	var methodResp [2]byte
	if _, err := io.ReadFull(conn, methodResp[:]); err != nil {
		conn.Close()
		return nil, err
	}
	if methodResp[0] != 0x05 || methodResp[1] == 0xff {
		conn.Close()
		return nil, errors.New("SOCKS5 代理不支持当前认证方式")
	}
	if methodResp[1] == 0x02 {
		user := proxyURL.User.Username()
		pass, _ := proxyURL.User.Password()
		authReq := make([]byte, 0, 3+len(user)+len(pass))
		authReq = append(authReq, 0x01, byte(len(user)))
		authReq = append(authReq, user...)
		authReq = append(authReq, byte(len(pass)))
		authReq = append(authReq, pass...)
		if _, err := conn.Write(authReq); err != nil {
			conn.Close()
			return nil, err
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil || authResp[1] != 0x00 {
			conn.Close()
			return nil, errors.New("SOCKS5 用户名/密码认证失败")
		}
	}

	req := make([]byte, 0, 7+len(host))
	req = append(req, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
	req = append(req, host...)
	var pb [2]byte
	binary.BigEndian.PutUint16(pb[:], portNum)
	req = append(req, pb[:]...)
	if _, err := conn.Write(req); err != nil {
		conn.Close()
		return nil, err
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		conn.Close()
		return nil, err
	}
	if hdr[1] != 0x00 {
		conn.Close()
		return nil, fmt.Errorf("SOCKS5 连接被拒绝: code=0x%02x", hdr[1])
	}
	var skip int
	switch hdr[3] {
	case 0x01:
		skip = 4 + 2
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			conn.Close()
			return nil, err
		}
		skip = int(l[0]) + 2
	case 0x04:
		skip = 16 + 2
	default:
		conn.Close()
		return nil, fmt.Errorf("未知 SOCKS5 地址类型: %d", hdr[3])
	}
	if _, err := io.CopyN(io.Discard, conn, int64(skip)); err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

// ProbeRemoteTLS tests outbound connectivity through the active route.
func ProbeRemoteTLS(ctx context.Context, route Resolved) (time.Duration, error) {
	start := time.Now()
	host := vault.S(vault.KHostPrimary)
	target := net.JoinHostPort(host, "443")
	conn, err := DialTunnel(ctx, route, target)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	tlsConn := tls.Client(conn, &tls.Config{
		ServerName: host,
		NextProtos: []string{"http/1.1"},
	})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return 0, fmt.Errorf("握手失败")
	}
	return time.Since(start), nil
}

type prefixedConn struct {
	net.Conn
	prefix []byte
}

func (p *prefixedConn) Read(b []byte) (int, error) {
	if len(p.prefix) > 0 {
		n := copy(b, p.prefix)
		p.prefix = p.prefix[n:]
		return n, nil
	}
	return p.Conn.Read(b)
}
