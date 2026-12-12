package proxy_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agy-unlocker/internal/cert"
	"agy-unlocker/internal/config"
	"agy-unlocker/internal/proxy"
)

func TestGatewayEndToEndWithUpstreamProxy(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Setup mock upstream CA & HTTPS API server
	upCA, err := cert.EnsureCA(tmpDir + "/up-ca")
	if err != nil {
		t.Fatalf("EnsureCA upstream: %v", err)
	}
	upLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		NextProtos: []string{"http/1.1"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := hello.ServerName
			if name == "" {
				name = "daily-cloudcode-pa.googleapis.com"
			}
			return upCA.GetCertificateForHost(name)
		},
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	defer upLn.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1internal:loadCodeAssist", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var resp map[string]any
		if bytes.Contains(body, []byte("no-tier")) {
			resp = map[string]any{
				"allowedTiers": []any{map[string]any{"id": "standard-tier", "name": "Standard"}},
				"ineligibleTiers": []any{
					map[string]any{
						"reasonCode":    "NEW_UNKNOWN_CODE",
						"reasonMessage": "Not eligible in region",
						"tierId":        "free-tier",
					},
				},
			}
		} else {
			resp = map[string]any{
				"currentTier":  map[string]any{"id": "standard-tier", "name": "Standard"},
				"allowedTiers": []any{map[string]any{"id": "standard-tier", "name": "Standard"}},
				"ineligibleTiers": []any{
					map[string]any{
						"reasonCode":    "UNSUPPORTED_LOCATION",
						"reasonMessage": "Location restricted",
						"tierId":        "free-tier",
					},
				},
			}
		}
		raw, _ := json.Marshal(resp)
		var gz bytes.Buffer
		zw := gzip.NewWriter(&gz)
		_, _ = zw.Write(raw)
		_ = zw.Close()

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gz.Bytes())
	})
	mux.HandleFunc("/v1internal:fetchAvailableModels", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"status":"PERMISSION_DENIED"}}`, http.StatusForbidden)
	})
	mux.HandleFunc("/v1internal:streamGenerateContent", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"seq\":1}\n\n")
		if fl != nil {
			fl.Flush()
		}
		time.Sleep(25 * time.Millisecond)
		_, _ = io.WriteString(w, "data: {\"seq\":2}\n\n")
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"ok_tok"}`)
	})

	upHTTP := &http.Server{Handler: mux}
	go func() { _ = upHTTP.Serve(upLn) }()
	defer upHTTP.Close()

	// 2. Setup mock upstream HTTP CONNECT proxy (simulating user's local 7890 proxy)
	var connectHits atomic.Int32
	chainLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("chain listen: %v", err)
	}
	defer chainLn.Close()
	chainSrv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodConnect {
				http.Error(w, "connect only", http.StatusBadRequest)
				return
			}
			connectHits.Add(1)
			dst, err := net.Dial("tcp", upLn.Addr().String())
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			hj := w.(http.Hijacker)
			cConn, brw, _ := hj.Hijack()
			_, _ = io.WriteString(cConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			if brw.Reader.Buffered() > 0 {
				b, _ := brw.Reader.Peek(brw.Reader.Buffered())
				_, _ = dst.Write(b)
			}
			go func() { _, _ = io.Copy(dst, cConn); _ = dst.Close() }()
			go func() { _, _ = io.Copy(cConn, dst); _ = cConn.Close() }()
		}),
	}
	go func() { _ = chainSrv.Serve(chainLn) }()
	defer chainSrv.Close()

	// 3. Start local gateway pointing at mock upstream proxy
	store, err := config.LoadOrInit(tmpDir + "/data")
	if err != nil {
		t.Fatalf("LoadOrInit: %v", err)
	}
	cfg := store.Get()
	cfg.ListenPort = 0
	cfg.UpstreamMode = config.UpstreamManual
	cfg.ManualUpstream = "http://" + chainLn.Addr().String()
	_ = store.Save(cfg)

	localCA, err := cert.EnsureCA(store.CertsDir())
	if err != nil {
		t.Fatalf("EnsureCA local: %v", err)
	}
	upPool := x509.NewCertPool()
	upPool.AppendCertsFromPEM(upCA.CertPEM)

	gw, err := proxy.Start(proxy.Options{
		Store:       store,
		CA:          localCA,
		UpstreamTLS: &tls.Config{RootCAs: upPool},
	})
	if err != nil {
		t.Fatalf("proxy.Start: %v", err)
	}
	defer gw.Close()

	// 4. Client trusting localCA via AGY_CA_CERT semantics (HTTP/1.1 only)
	proxyU, _ := url.Parse(gw.ProxyURL())
	clientPool := x509.NewCertPool()
	if !clientPool.AppendCertsFromPEM(localCA.CertPEM) {
		t.Fatal("AppendCertsFromPEM localCA failed")
	}
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:        http.ProxyURL(proxyU),
			TLSNextProto: make(map[string]func(string, *tls.Conn) http.RoundTripper),
			TLSClientConfig: &tls.Config{
				RootCAs:    clientPool,
				NextProtos: []string{"http/1.1"},
			},
		},
	}

	// Case A: loadCodeAssist with currentTier="standard-tier"
	r1, err := client.Post("https://daily-cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("Post loadCodeAssist 1: %v", err)
	}
	b1, _ := io.ReadAll(r1.Body)
	r1.Body.Close()
	var m1 map[string]any
	if err := json.Unmarshal(b1, &m1); err != nil {
		t.Fatalf("Unmarshal 1: %v", err)
	}
	if _, hasInelig := m1["ineligibleTiers"]; hasInelig {
		t.Fatalf("expected ineligibleTiers removed, got %v", m1["ineligibleTiers"])
	}
	if gw.Snapshot().DiagLevel != proxy.DiagSuccess {
		t.Fatalf("expected DiagSuccess, got %s", gw.Snapshot().DiagLevel)
	}

	// Case B: loadCodeAssist without currentTier -> Pending, then 403 fetchAvailableModels -> Rejected
	r2, err := client.Post("https://daily-cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", "application/json", strings.NewReader(`{"m":"no-tier"}`))
	if err != nil {
		t.Fatalf("Post loadCodeAssist 2: %v", err)
	}
	_, _ = io.ReadAll(r2.Body)
	r2.Body.Close()
	if gw.Snapshot().DiagLevel != proxy.DiagPending {
		t.Fatalf("expected DiagPending, got %s", gw.Snapshot().DiagLevel)
	}

	r3, err := client.Post("https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("Post fetchAvailableModels: %v", err)
	}
	_, _ = io.ReadAll(r3.Body)
	r3.Body.Close()
	if r3.StatusCode != http.StatusForbidden || gw.Snapshot().DiagLevel != proxy.DiagRejected {
		t.Fatalf("expected 403 + DiagRejected, got status=%d diag=%s", r3.StatusCode, gw.Snapshot().DiagLevel)
	}

	// Case C: SSE streaming endpoint
	r4, err := client.Post("https://daily-cloudcode-pa.googleapis.com/v1internal:streamGenerateContent?alt=sse", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("Post SSE: %v", err)
	}
	sc := bufio.NewScanner(r4.Body)
	lines := 0
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data:") {
			lines++
		}
	}
	r4.Body.Close()
	if lines != 2 {
		t.Fatalf("expected 2 SSE data lines, got %d", lines)
	}

	// Case D: Non-intercepted host (oauth2.googleapis.com) must tunnel directly to upstream cert
	oauthClient := &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyU),
			TLSClientConfig: &tls.Config{RootCAs: upPool},
		},
	}
	r5, err := oauthClient.Post("https://oauth2.googleapis.com/token", "application/x-www-form-urlencoded", strings.NewReader("a=1"))
	if err != nil {
		t.Fatalf("oauth passthrough tunnel failed: %v", err)
	}
	b5, _ := io.ReadAll(r5.Body)
	r5.Body.Close()
	if !bytes.Contains(b5, []byte("ok_tok")) {
		t.Fatalf("unexpected oauth body: %s", b5)
	}

	// Case E: Non-CONNECT HTTP endpoint must reject with 405 (web dashboard removed)
	nonConnResp, err := http.Get(gw.ProxyURL() + "/")
	if err != nil || nonConnResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on plain HTTP GET, got err=%v resp=%v", err, nonConnResp)
	}
	nonConnResp.Body.Close()

	if connectHits.Load() < 5 {
		t.Fatalf("expected >=5 upstream CONNECT calls, got %d", connectHits.Load())
	}
}

func TestWSLSecondaryListenerAndDynamicToggle(t *testing.T) {
	tmpDir := t.TempDir()

	upCA, err := cert.EnsureCA(tmpDir + "/up-ca")
	if err != nil {
		t.Fatalf("EnsureCA upstream: %v", err)
	}
	upLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		NextProtos: []string{"http/1.1"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := hello.ServerName
			if name == "" {
				name = "daily-cloudcode-pa.googleapis.com"
			}
			return upCA.GetCertificateForHost(name)
		},
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	defer upLn.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/v1internal:loadCodeAssist", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"currentTier":{"id":"standard-tier"},"ineligibleTiers":[{"reasonCode":"UNSUPPORTED_LOCATION","tierId":"free-tier"}]}`)
	})
	upHTTP := &http.Server{Handler: mux}
	go func() { _ = upHTTP.Serve(upLn) }()
	defer upHTTP.Close()

	chainLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("chain listen: %v", err)
	}
	defer chainLn.Close()
	chainSrv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dst, err := net.Dial("tcp", upLn.Addr().String())
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			hj := w.(http.Hijacker)
			cConn, brw, _ := hj.Hijack()
			_, _ = io.WriteString(cConn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			if brw.Reader.Buffered() > 0 {
				b, _ := brw.Reader.Peek(brw.Reader.Buffered())
				_, _ = dst.Write(b)
			}
			go func() { _, _ = io.Copy(dst, cConn); _ = dst.Close() }()
			go func() { _, _ = io.Copy(cConn, dst); _ = cConn.Close() }()
		}),
	}
	go func() { _ = chainSrv.Serve(chainLn) }()
	defer chainSrv.Close()

	store, err := config.LoadOrInit(tmpDir + "/data")
	if err != nil {
		t.Fatalf("LoadOrInit: %v", err)
	}
	cfg := store.Get()
	cfg.ListenPort = 0
	cfg.UpstreamMode = config.UpstreamManual
	cfg.ManualUpstream = "http://" + chainLn.Addr().String()
	cfg.WSLCompat = true
	_ = store.Save(cfg)

	localCA, err := cert.EnsureCA(store.CertsDir())
	if err != nil {
		t.Fatalf("EnsureCA local: %v", err)
	}
	upPool := x509.NewCertPool()
	upPool.AppendCertsFromPEM(upCA.CertPEM)

	mirrored := false
	gw, err := proxy.Start(proxy.Options{
		Store:       store,
		CA:          localCA,
		UpstreamTLS: &tls.Config{RootCAs: upPool},
		WSLHostIPs:  func() []string { return []string{"127.0.0.2"} },
		WSLMirrored: func() bool { return mirrored },
	})
	if err != nil {
		t.Fatalf("proxy.Start: %v", err)
	}
	defer gw.Close()

	eff := gw.EffectiveProxyURL()
	if !strings.HasPrefix(eff, "http://127.0.0.2:") {
		t.Fatalf("expected WSL effective URL on 127.0.0.2, got %s", eff)
	}
	snap := gw.Snapshot()
	if len(snap.WSLBindAddrs) != 1 || !strings.HasPrefix(snap.WSLBindAddrs[0], "127.0.0.2:") {
		t.Fatalf("unexpected WSLBindAddrs: %v", snap.WSLBindAddrs)
	}

	// Send request through secondary WSL listener 127.0.0.2:<port>
	wslProxyU, _ := url.Parse(eff)
	clientPool := x509.NewCertPool()
	clientPool.AppendCertsFromPEM(localCA.CertPEM)
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:        http.ProxyURL(wslProxyU),
			TLSNextProto: make(map[string]func(string, *tls.Conn) http.RoundTripper),
			TLSClientConfig: &tls.Config{
				RootCAs:    clientPool,
				NextProtos: []string{"http/1.1"},
			},
		},
	}
	resp, err := client.Post("https://daily-cloudcode-pa.googleapis.com/v1internal:loadCodeAssist", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("WSL listener Post failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if bytes.Contains(body, []byte("ineligibleTiers")) {
		t.Fatalf("expected ineligibleTiers stripped via WSL listener, got %s", body)
	}

	// Mirrored mode keeps 127.0.0.1 and closes secondary NAT listeners
	mirrored = true
	if got := gw.EffectiveProxyURL(); got != gw.ProxyURL() {
		t.Fatalf("mirrored mode expected %s, got %s", gw.ProxyURL(), got)
	}
	if addrs := gw.Snapshot().WSLBindAddrs; len(addrs) != 0 {
		t.Fatalf("mirrored mode expected 0 NAT listeners, got %v", addrs)
	}

	// Non-mirrored re-enables 127.0.0.2, then toggling WSLCompat=false disables it cleanly
	mirrored = false
	if got := gw.EffectiveProxyURL(); !strings.HasPrefix(got, "http://127.0.0.2:") {
		t.Fatalf("expected 127.0.0.2 re-bound, got %s", got)
	}
	cfg = store.Get()
	cfg.WSLCompat = false
	_ = store.Save(cfg)
	if got := gw.EffectiveProxyURL(); got != gw.ProxyURL() {
		t.Fatalf("WSLCompat=false expected %s, got %s", gw.ProxyURL(), got)
	}
	if _, dialErr := net.DialTimeout("tcp", snap.WSLBindAddrs[0], 200*time.Millisecond); dialErr == nil {
		t.Fatalf("expected secondary WSL listener %s closed when WSLCompat=false", snap.WSLBindAddrs[0])
	}
}

func TestWSLColdBootAndMultiAdapterDisambiguation(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := config.LoadOrInit(tmpDir + "/data")
	if err != nil {
		t.Fatalf("LoadOrInit: %v", err)
	}
	cfg := store.Get()
	cfg.ListenPort = 0
	cfg.WSLCompat = true
	_ = store.Save(cfg)

	localCA, err := cert.EnsureCA(store.CertsDir())
	if err != nil {
		t.Fatalf("EnsureCA: %v", err)
	}

	// Case A: Cold boot / renamed adapter (WSLHostIPs empty), dynamic probe discovers 127.0.0.2
	hostIPs := []string{}
	probedGW := "127.0.0.2"
	gw, err := proxy.Start(proxy.Options{
		Store:           store,
		CA:              localCA,
		WSLHostIPs:      func() []string { return hostIPs },
		WSLMirrored:     func() bool { return false },
		WSLDistro:       func() string { return "AnyLinuxDistro" },
		WSLGatewayProbe: func(distro string) string { return probedGW },
	})
	if err != nil {
		t.Fatalf("proxy.Start: %v", err)
	}
	defer gw.Close()

	if got := gw.EffectiveProxyURL(); !strings.HasPrefix(got, "http://127.0.0.2:") {
		t.Fatalf("cold-boot dynamic probe expected 127.0.0.2, got %s", got)
	}

	// Case B: Multiple adapters (127.0.0.2 and 127.0.0.3), dynamic probe disambiguates to 127.0.0.3
	hostIPs = []string{"127.0.0.2", "127.0.0.3"}
	probedGW = "127.0.0.3"
	if got := gw.EffectiveProxyURL(); !strings.HasPrefix(got, "http://127.0.0.3:") {
		t.Fatalf("multi-adapter disambiguation expected 127.0.0.3, got %s", got)
	}
}
