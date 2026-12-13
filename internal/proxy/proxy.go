package proxy

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"agy-unlocker/internal/cert"
	"agy-unlocker/internal/config"
	"agy-unlocker/internal/rewrite"
	"agy-unlocker/internal/upstream"
	"agy-unlocker/internal/vault"
)

type DiagLevel string

const (
	DiagWaiting  DiagLevel = "waiting"
	DiagSuccess  DiagLevel = "success"
	DiagPending  DiagLevel = "pending"
	DiagRejected DiagLevel = "rejected"
)

type StatusSnapshot struct {
	ListenAddr    string
	ListenPort    int
	UpstreamRoute string
	CACertPath    string
	WSLCompat     bool
	WSLMirrored   bool
	WSLBindAddrs  []string
	DiagLevel     DiagLevel
	DiagTitle     string
	DiagDetail    string
	RewriteCount  int
	RecentLogs    []string
}

type Server struct {
	store             *config.Store
	ca                *cert.Authority
	tlsCfg            *tls.Config
	onUpdate          func()
	onLog             func(line string)
	wslHostIPsFn      func() []string
	wslMirroredFn     func() bool
	wslDistroFn       func() string
	wslGatewayProbeFn func(distro string) string
	wslSupported      bool

	ln         net.Listener
	httpSrv    *http.Server
	innerSrv   *http.Server
	innerLn    *connChanListener
	actualPort int

	wslMu         sync.Mutex
	wslListeners  map[string]net.Listener
	wslBindFailed map[string]bool
	wslProbedIP   string
	wslLastStatus string

	mu             sync.RWMutex
	diagLevel      DiagLevel
	diagTitle      string
	diagDetail     string
	rewriteCount   int
	recentLogs     []string
	logFile        *os.File
	lastMainNotice time.Time
	lastAuthNotice time.Time
}

type Options struct {
	Store           *config.Store
	CA              *cert.Authority
	UpstreamTLS     *tls.Config
	OnStateChanged  func()
	OnLog           func(line string)
	WSLHostIPs      func() []string
	WSLMirrored     func() bool
	WSLDistro       func() string
	WSLGatewayProbe func(distro string) string
}

func Start(opts Options) (*Server, error) {
	cfg := opts.Store.Get()
	ln, port, err := listenWithFallback(cfg.ListenPort, cfg.AutoPortFallback)
	if err != nil {
		return nil, err
	}

	logFp := filepath.Join(opts.Store.LogsDir(), "run.log")
	lf, _ := os.OpenFile(logFp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)

	wslHostIPsFn := opts.WSLHostIPs
	if wslHostIPsFn == nil {
		wslHostIPsFn = upstream.DetectWSLHostIPs
	}
	wslMirroredFn := opts.WSLMirrored
	if wslMirroredFn == nil {
		wslMirroredFn = upstream.IsWSLMirroredMode
	}
	wslDistroFn := opts.WSLDistro
	if wslDistroFn == nil {
		wslDistroFn = upstream.DetectConfiguredWSLDistro
	}
	wslGatewayProbeFn := opts.WSLGatewayProbe
	if wslGatewayProbeFn == nil {
		wslGatewayProbeFn = func(distro string) string {
			return upstream.ProbeWSLGatewayIP(distro, 8*time.Second)
		}
	}

	s := &Server{
		store:             opts.Store,
		ca:                opts.CA,
		tlsCfg:            opts.UpstreamTLS,
		onUpdate:          opts.OnStateChanged,
		onLog:             opts.OnLog,
		wslHostIPsFn:      wslHostIPsFn,
		wslMirroredFn:     wslMirroredFn,
		wslDistroFn:       wslDistroFn,
		wslGatewayProbeFn: wslGatewayProbeFn,
		wslSupported:      runtime.GOOS == "windows" || opts.WSLHostIPs != nil || opts.WSLMirrored != nil,
		ln:                ln,
		actualPort:        port,
		innerLn:           newConnChanListener(ln.Addr()),
		wslListeners:      make(map[string]net.Listener),
		wslBindFailed:     make(map[string]bool),
		diagLevel:         DiagWaiting,
		diagTitle:         "等待客户端连接",
		diagDetail:        "点击下方“启动 Antigravity”后自动接管并保持连接",
		logFile:           lf,
	}

	s.innerSrv = &http.Server{
		Handler:           http.HandlerFunc(s.handleInnerHTTP),
		ReadHeaderTimeout: 20 * time.Second,
	}
	s.httpSrv = &http.Server{
		Handler:           http.HandlerFunc(s.handleEntryHTTP),
		ReadHeaderTimeout: 20 * time.Second,
	}

	go func() { _ = s.innerSrv.Serve(s.innerLn) }()
	go func() { _ = s.httpSrv.Serve(s.ln) }()

	route := upstream.Resolve(cfg, port)
	s.appendLog("[步骤1] 本地安全证书与运行目录已初始化完成")
	if cfg.ListenPort > 0 && port != cfg.ListenPort {
		s.appendLog("[步骤2] 默认端口 %d 已占用，已自动切换至空闲端口 %d", cfg.ListenPort, port)
	} else {
		s.appendLog("[步骤2] 本地转发服务已启动，监听 127.0.0.1:%d", port)
	}
	s.SyncWSLListeners()
	s.appendLog("[步骤3] 上游网络探测完成：%s", route.Display())
	return s, nil
}

func listenWithFallback(preferred int, allowFallback bool) (net.Listener, int, error) {
	if preferred > 0 {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferred)); err == nil {
			return ln, preferred, nil
		} else if !allowFallback {
			return nil, 0, fmt.Errorf("端口 %d 已被占用", preferred)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, 0, err
	}
	return ln, ln.Addr().(*net.TCPAddr).Port, nil
}

func (s *Server) Port() int        { return s.actualPort }
func (s *Server) ProxyURL() string { return fmt.Sprintf("http://127.0.0.1:%d", s.actualPort) }

// SyncWSLListeners ensures secondary listeners on WSL virtual adapters match current settings.
func (s *Server) SyncWSLListeners() {
	if !s.wslSupported {
		return
	}
	cfg := s.store.Get()
	mirrored := cfg.WSLCompat && s.wslMirroredFn()

	s.wslMu.Lock()
	if !cfg.WSLCompat {
		for ip, ln := range s.wslListeners {
			_ = ln.Close()
			delete(s.wslListeners, ip)
		}
		s.wslBindFailed = make(map[string]bool)
		s.wslProbedIP = ""
		s.wslLastStatus = ""
		s.wslMu.Unlock()
		return
	}
	if mirrored {
		for ip, ln := range s.wslListeners {
			_ = ln.Close()
			delete(s.wslListeners, ip)
		}
		s.wslProbedIP = ""
		needLog := s.wslLastStatus != "mirrored"
		s.wslLastStatus = "mirrored"
		s.wslMu.Unlock()
		if needLog {
			s.appendLog("[WSL] 检测到镜像网络模式 (mirrored)，将复用 127.0.0.1:%d", s.actualPort)
		}
		return
	}

	ips := append([]string(nil), s.wslHostIPsFn()...)
	if s.wslProbedIP != "" && upstream.IsLocalInterfaceIP(s.wslProbedIP) {
		ips = append(ips, s.wslProbedIP)
	}
	wanted := make(map[string]bool, len(ips))
	var uniqueIPs []string
	for _, ip := range ips {
		if !wanted[ip] {
			wanted[ip] = true
			uniqueIPs = append(uniqueIPs, ip)
		}
	}
	sort.Strings(uniqueIPs)
	ips = uniqueIPs
	for ip, ln := range s.wslListeners {
		if !wanted[ip] {
			_ = ln.Close()
			delete(s.wslListeners, ip)
		}
	}
	var newlyBound []string
	var newlyFailed []string
	for _, ip := range ips {
		if _, exists := s.wslListeners[ip]; exists {
			continue
		}
		addr := net.JoinHostPort(ip, strconv.Itoa(s.actualPort))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			if !s.wslBindFailed[ip] {
				s.wslBindFailed[ip] = true
				newlyFailed = append(newlyFailed, addr)
			}
			continue
		}
		delete(s.wslBindFailed, ip)
		s.wslListeners[ip] = ln
		newlyBound = append(newlyBound, addr)
		go func(l net.Listener) { _ = s.httpSrv.Serve(l) }(ln)
	}
	noAdapters := len(s.wslListeners) == 0 && len(ips) == 0
	needNoneLog := noAdapters && s.wslLastStatus != "none"
	if len(s.wslListeners) > 0 {
		s.wslLastStatus = "nat"
	} else if noAdapters {
		s.wslLastStatus = "none"
	}
	s.wslMu.Unlock()

	for _, addr := range newlyBound {
		s.appendLog("[WSL] 已绑定宿主机 WSL 虚拟网卡 %s（NAT 模式可直接互通）", addr)
	}
	for _, addr := range newlyFailed {
		s.appendLog("[WSL] 绑定虚拟网卡 %s 失败，将回退使用 127.0.0.1:%d", addr, s.actualPort)
	}
	if needNoneLog {
		s.appendLog("[WSL] 暂未检测到活跃的 WSL 虚拟网卡，当前仅监听 127.0.0.1:%d", s.actualPort)
	}
}

// EffectiveProxyURL returns the proxy URL best suited for both Windows and WSL processes.
func (s *Server) EffectiveProxyURL() string {
	if !s.wslSupported {
		return s.ProxyURL()
	}
	s.SyncWSLListeners()
	cfg := s.store.Get()
	if !cfg.WSLCompat || s.wslMirroredFn() {
		return s.ProxyURL()
	}

	s.wslMu.Lock()
	boundCount := len(s.wslListeners)
	probedIP := s.wslProbedIP
	s.wslMu.Unlock()

	if boundCount != 1 {
		if distro := strings.TrimSpace(s.wslDistroFn()); distro != "" {
			s.appendLog("[WSL] 正在动态探测发行版 %s 的宿主机网关地址...", distro)
			if gwIP := strings.TrimSpace(s.wslGatewayProbeFn(distro)); gwIP != "" && upstream.IsLocalInterfaceIP(gwIP) {
				s.wslMu.Lock()
				s.wslProbedIP = gwIP
				probedIP = gwIP
				s.wslMu.Unlock()
				s.SyncWSLListeners()
			}
		}
	}

	s.wslMu.Lock()
	ips := make([]string, 0, len(s.wslListeners))
	for ip := range s.wslListeners {
		ips = append(ips, ip)
	}
	s.wslMu.Unlock()
	sort.Strings(ips)

	if probedIP != "" {
		ordered := make([]string, 0, len(ips))
		for _, ip := range ips {
			if ip == probedIP {
				ordered = append(ordered, ip)
			}
		}
		for _, ip := range ips {
			if ip != probedIP {
				ordered = append(ordered, ip)
			}
		}
		ips = ordered
	}

	for _, ip := range ips {
		addr := net.JoinHostPort(ip, strconv.Itoa(s.actualPort))
		if upstream.CanDialTCP(addr, 250*time.Millisecond) {
			return fmt.Sprintf("http://%s", addr)
		}
		s.appendLog("[WSL] 本机试探 %s 未响应，已自动回退 127.0.0.1:%d", addr, s.actualPort)
	}
	return s.ProxyURL()
}

func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.wslMu.Lock()
	for ip, ln := range s.wslListeners {
		_ = ln.Close()
		delete(s.wslListeners, ip)
	}
	s.wslMu.Unlock()
	_ = s.innerLn.Close()
	_ = s.innerSrv.Shutdown(ctx)
	err := s.httpSrv.Shutdown(ctx)
	if s.logFile != nil {
		_ = s.logFile.Close()
	}
	return err
}

func (s *Server) Snapshot() StatusSnapshot {
	cfg := s.store.Get()
	route := upstream.Resolve(cfg, s.actualPort)
	mirrored := cfg.WSLCompat && s.wslMirroredFn()

	s.wslMu.Lock()
	wslAddrs := make([]string, 0, len(s.wslListeners))
	for ip := range s.wslListeners {
		wslAddrs = append(wslAddrs, net.JoinHostPort(ip, strconv.Itoa(s.actualPort)))
	}
	s.wslMu.Unlock()
	sort.Strings(wslAddrs)

	s.mu.RLock()
	defer s.mu.RUnlock()
	logsCopy := make([]string, len(s.recentLogs))
	copy(logsCopy, s.recentLogs)
	return StatusSnapshot{
		ListenAddr:    fmt.Sprintf("127.0.0.1:%d", s.actualPort),
		ListenPort:    s.actualPort,
		UpstreamRoute: route.Display(),
		CACertPath:    s.ca.CertPath,
		WSLCompat:     cfg.WSLCompat,
		WSLMirrored:   mirrored,
		WSLBindAddrs:  wslAddrs,
		DiagLevel:     s.diagLevel,
		DiagTitle:     s.diagTitle,
		DiagDetail:    s.diagDetail,
		RewriteCount:  s.rewriteCount,
		RecentLogs:    logsCopy,
	}
}

func (s *Server) AppendUserLog(msg string) {
	s.appendLog("%s", msg)
}

func (s *Server) appendLog(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), text)
	s.mu.Lock()
	s.recentLogs = append(s.recentLogs, line)
	if len(s.recentLogs) > 120 {
		s.recentLogs = s.recentLogs[len(s.recentLogs)-120:]
	}
	if s.logFile != nil {
		_, _ = fmt.Fprintln(s.logFile, time.Now().Format("2006-01-02 15:04:05")+" "+text)
	}
	s.mu.Unlock()
	if s.onLog != nil {
		s.onLog(line)
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
}

func (s *Server) setDiagnosis(level DiagLevel, title, detail string) {
	s.mu.Lock()
	s.diagLevel = level
	s.diagTitle = title
	s.diagDetail = detail
	s.mu.Unlock()
	if s.onUpdate != nil {
		s.onUpdate()
	}
}

func (s *Server) shouldHandleHost(hostPort string) bool {
	h := strings.ToLower(strings.TrimSpace(hostPort))
	if parsed, _, err := net.SplitHostPort(h); err == nil {
		h = parsed
	}
	return strings.EqualFold(h, vault.S(vault.KHostPrimary)) ||
		strings.EqualFold(h, vault.S(vault.KHostFallback))
}

func (s *Server) handleEntryHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	targetAddr := r.Host
	if !strings.Contains(targetAddr, ":") {
		targetAddr += ":443"
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if s.shouldHandleHost(targetAddr) {
		clientConn, brw, err := hj.Hijack()
		if err != nil {
			return
		}
		_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		var baseConn net.Conn = clientConn
		if brw != nil && brw.Reader.Buffered() > 0 {
			peeked, _ := brw.Reader.Peek(brw.Reader.Buffered())
			baseConn = &bufferedConn{Conn: clientConn, buf: append([]byte(nil), peeked...)}
		}
		hostOnly, _, _ := net.SplitHostPort(targetAddr)
		tlsConn := tls.Server(baseConn, &tls.Config{
			NextProtos: []string{"http/1.1"},
			GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
				name := hello.ServerName
				if name == "" {
					name = hostOnly
				}
				return s.ca.GetCertificateForHost(name)
			},
		})
		if err := tlsConn.Handshake(); err != nil {
			s.appendLog("[接入] 客户端本地证书握手失败（可尝试勾选“宽松证书模式”后重连）")
			_ = tlsConn.Close()
			return
		}
		s.noticeMainConnected(r.RemoteAddr)
		if !s.innerLn.Enqueue(tlsConn) {
			_ = tlsConn.Close()
		}
		return
	}

	cfg := s.store.Get()
	route := upstream.Resolve(cfg, s.actualPort)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	upConn, err := upstream.DialTunnel(ctx, route, targetAddr)
	cancel()
	if err != nil {
		s.appendLog("[网络] 上游隧道连接失败（%s），请检查代理是否正常运行", route.Display())
		w.WriteHeader(http.StatusBadGateway)
		return
	}

	clientConn, brw, err := hj.Hijack()
	if err != nil {
		upConn.Close()
		return
	}
	_, _ = io.WriteString(clientConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
	if brw != nil && brw.Reader.Buffered() > 0 {
		peeked, _ := brw.Reader.Peek(brw.Reader.Buffered())
		_, _ = upConn.Write(peeked)
	}
	s.noticeAuthTunnel()

	go func() {
		_, _ = io.Copy(upConn, clientConn)
		_ = upConn.Close()
	}()
	go func() {
		_, _ = io.Copy(clientConn, upConn)
		_ = clientConn.Close()
	}()
}

func (s *Server) noticeMainConnected(remoteAddr string) {
	s.mu.Lock()
	shouldLog := time.Since(s.lastMainNotice) > 15*time.Second
	if shouldLog {
		s.lastMainNotice = time.Now()
	}
	s.mu.Unlock()
	if shouldLog {
		host := remoteAddr
		if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
			host = h
		}
		if ip := net.ParseIP(host); ip != nil && !upstream.IsLocalInterfaceIP(host) {
			s.appendLog("[接入] WSL 客户端已连入宿主机网关 (%s)，加密转发通道建立成功", host)
			return
		}
		s.appendLog("[接入] 客户端已连入本地网关，加密转发通道建立成功")
	}
}

func (s *Server) noticeAuthTunnel() {
	s.mu.Lock()
	shouldLog := time.Since(s.lastAuthNotice) > 15*time.Second
	if shouldLog {
		s.lastAuthNotice = time.Now()
	}
	s.mu.Unlock()
	if shouldLog {
		s.appendLog("[认证] 检测到客户端登录/辅助请求，已按上游通道直通转发")
	}
}

func (s *Server) handleInnerHTTP(w http.ResponseWriter, r *http.Request) {
	targetHost := r.Host
	if targetHost == "" {
		targetHost = vault.S(vault.KHostPrimary)
	}
	targetAddr := targetHost
	if !strings.Contains(targetAddr, ":") {
		targetAddr += ":443"
	}
	serverName, _, _ := net.SplitHostPort(targetAddr)

	uri := r.URL.RequestURI()
	isInit := rewrite.IsInitPath(uri)
	kind := rewrite.ClassifyRoute(uri)

	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, "https://"+targetHost+uri, r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	copyHeaders(outReq.Header, r.Header)
	stripHopHeaders(outReq.Header)
	if isInit {
		outReq.Header.Set("Accept-Encoding", "gzip, deflate")
	}

	cfg := s.store.Get()
	route := upstream.Resolve(cfg, s.actualPort)

	tr := &http.Transport{
		DisableKeepAlives:  true,
		DisableCompression: true,
		DialTLSContext: func(ctx context.Context, _network, addr string) (net.Conn, error) {
			rawConn, dialErr := upstream.DialTunnel(ctx, route, targetAddr)
			if dialErr != nil {
				return nil, dialErr
			}
			var tcfg *tls.Config
			if s.tlsCfg != nil {
				tcfg = s.tlsCfg.Clone()
			} else {
				tcfg = &tls.Config{}
			}
			if tcfg.ServerName == "" {
				tcfg.ServerName = serverName
			}
			tcfg.NextProtos = []string{"http/1.1"}
			tlsClient := tls.Client(rawConn, tcfg)
			if hsErr := tlsClient.HandshakeContext(ctx); hsErr != nil {
				rawConn.Close()
				return nil, hsErr
			}
			return tlsClient, nil
		},
	}

	upResp, err := tr.RoundTrip(outReq)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.appendLog("[网络] 向上游转发请求失败（%s），请检查代理网络或节点连通性", route.Display())
		}
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer upResp.Body.Close()

	if isInit {
		if upResp.StatusCode == http.StatusOK {
			rawBody, readErr := io.ReadAll(io.LimitReader(upResp.Body, 10*1024*1024))
			if readErr != nil {
				s.appendLog("[校验] 读取云端资格响应失败，已中止本次请求")
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			plainBytes, decErr := rewrite.Decompress(rawBody, upResp.Header.Get("Content-Encoding"))
			if decErr == nil {
				if res, procErr := rewrite.ProcessPayload(plainBytes); procErr == nil {
					s.recordInitStatus(res)
					copyHeaders(w.Header(), upResp.Header)
					stripHopHeaders(w.Header())
					w.Header().Del("Content-Encoding")
					w.Header().Set("Content-Length", fmt.Sprintf("%d", len(res.PatchedBytes)))
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(res.PatchedBytes)
					return
				}
			}
			s.appendLog("[校验] 收到资格响应但格式非预期，已原样透传")
			copyHeaders(w.Header(), upResp.Header)
			stripHopHeaders(w.Header())
			w.WriteHeader(upResp.StatusCode)
			_, _ = w.Write(rawBody)
			return
		}
		s.appendLog("[校验] 云端资格校验接口返回异常 (HTTP %d)", upResp.StatusCode)
	}

	copyHeaders(w.Header(), upResp.Header)
	stripHopHeaders(w.Header())
	w.WriteHeader(upResp.StatusCode)

	ct := strings.ToLower(upResp.Header.Get("Content-Type"))
	isStream := strings.Contains(ct, "text/event-stream") || rewrite.IsStreamPath(uri)

	if isStream {
		if kind == "chat" {
			s.recordChatStatus(upResp.StatusCode)
		}
		flusher, _ := w.(http.Flusher)
		buf := make([]byte, 4096)
		for {
			n, rErr := upResp.Body.Read(buf)
			if n > 0 {
				_, _ = w.Write(buf[:n])
				if flusher != nil {
					flusher.Flush()
				}
			}
			if rErr != nil {
				break
			}
		}
		return
	}

	_, _ = io.Copy(w, upResp.Body)
	if kind != "" && !isInit {
		s.recordSimpleEvent(kind, upResp.StatusCode)
	}
}

func (s *Server) recordInitStatus(res *rewrite.Result) {
	s.appendLog("[校验] 收到云端资格校验响应（原始明文 %d 字节）", res.RawSize)

	if res.Changed {
		s.mu.Lock()
		s.rewriteCount++
		cnt := s.rewriteCount
		s.mu.Unlock()

		var actions []string
		if res.RemovedCount > 0 {
			actions = append(actions, fmt.Sprintf("剥离 %d 条拦截项", res.RemovedCount))
		}
		if res.AddedAllow {
			actions = append(actions, "补齐免费档位放行配置")
		}
		actionStr := strings.Join(actions, " + ")
		if actionStr == "" {
			actionStr = "修正响应结构"
		}
		s.appendLog("[改写] 第 %d 次改写成功：%s（%d 字节 -> %d 字节），已回传客户端", cnt, actionStr, res.RawSize, res.PatchedSize)
	} else {
		s.appendLog("[改写] 响应中未发现地区或资格拦截项，无需改写，已原样放行")
	}

	if res.HasTier {
		s.setDiagnosis(DiagSuccess, "已就绪 · 资格拦截已改写放行", "检测到已有可用服务档位，客户端已跳过拦截页进入主界面")
		s.appendLog("[结果] 账号具备现有可用档位，客户端将跳过新手开通直接进入主界面")
	} else {
		s.setDiagnosis(DiagPending, "改写放行中 · 等待云端开通结果", "已改写本地资格响应，正在观察后续云端开通与模型权限校验")
		s.appendLog("[结果] 账号暂无现有档位，客户端即将向云端申请初始化开通，请观察后续日志...")
	}
}

func (s *Server) recordChatStatus(status int) {
	switch {
	case status == http.StatusOK:
		s.appendLog("[对话] 云端流式对话通道建立成功 (200)")
	case status == http.StatusForbidden || status == http.StatusUnauthorized:
		s.setDiagnosis(DiagRejected, "对话请求被云端拒绝", "请检查当前账号权限或切换可用账号")
		s.appendLog("[对话] 云端拒绝对话请求 (HTTP %d)，请检查账号权限或更换账号", status)
	case status == http.StatusTooManyRequests:
		s.appendLog("[对话] 触发云端频控或配额上限 (HTTP 429)，请稍后再试")
	case status >= 400:
		s.appendLog("[对话] 云端对话服务返回异常 (HTTP %d)", status)
	}
}

func (s *Server) recordSimpleEvent(kind string, status int) {
	switch kind {
	case "onboard":
		if status == http.StatusOK {
			s.appendLog("[开通] 云端账号初始化开通成功 (200)")
		} else if status == http.StatusForbidden || status == http.StatusUnauthorized {
			s.setDiagnosis(DiagRejected, "云端初始化受限", "当前账号无法完成云端开通，建议更换可用账号")
			s.appendLog("[开通] 云端拒绝初始化开通 (HTTP %d)：账号在服务端受限，需更换可用账号", status)
		} else if status >= 400 {
			s.appendLog("[开通] 云端初始化请求异常 (HTTP %d)", status)
		}
	case "profile":
		if status == http.StatusOK {
			s.appendLog("[同步] 客户端拉取账号基础信息成功 (200)")
		} else if status >= 400 {
			s.appendLog("[同步] 客户端拉取账号基础信息失败 (HTTP %d)", status)
		}
	case "models":
		if status == http.StatusOK {
			s.setDiagnosis(DiagSuccess, "已就绪 · 服务完全可用", "云端模型与权限校验已通过，可以正常进行对话")
			s.appendLog("[模型] 云端可用模型列表校验通过 (200)，登录前置流程全部完成，可正常对话")
		} else if status == http.StatusForbidden || status == http.StatusUnauthorized {
			s.setDiagnosis(DiagRejected, "云端权限受限", "当前账号未获云端放行，建议更换可用账号")
			s.appendLog("[模型] 云端拒绝返回模型列表 (HTTP %d)：账号权限受限或未绑定有效项目，需换号", status)
		} else if status >= 400 {
			s.appendLog("[模型] 拉取可用模型列表异常 (HTTP %d)", status)
		}
	case "chat":
		s.recordChatStatus(status)
	}
}
