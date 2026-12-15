//go:build !windows

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"agy-unlocker/internal/cert"
	"agy-unlocker/internal/config"
	"agy-unlocker/internal/launcher"
	"agy-unlocker/internal/proxy"
	"agy-unlocker/internal/upstream"
)

func main() {
	cleanedArgs, hadPSN := stripMacOSLaunchArgs(os.Args)
	os.Args = cleanedArgs

	platformLabel := "Linux Desktop"
	clientHint := "Linux Antigravity executable path (e.g. /usr/bin/antigravity or *.AppImage)"
	clientExample := "/path/to/antigravity"
	if runtime.GOOS == "darwin" {
		platformLabel = "macOS"
		clientHint = "macOS Antigravity app or binary path (e.g. /Applications/Antigravity.app)"
		clientExample = "/Applications/Antigravity.app"
	}

	var (
		clientPath     = flag.String("client", "", clientHint)
		upstreamArg    = flag.String("upstream", "", "Upstream proxy: auto, direct, http://host:port, or socks5://host:port")
		listenPort     = flag.Int("port", 0, "Preferred local listen port (default 50100, auto-fallback on conflict)")
		relaxedCert    = flag.Bool("relaxed-cert", false, "Enable relaxed TLS certificate mode")
		noCompat       = flag.Bool("no-compat", false, "Disable standard compatibility channel flag")
		proxyOnly      = flag.Bool("proxy-only", false, "Start local gateway only without launching Antigravity")
		runProbe       = flag.Bool("probe", false, "Probe upstream TLS latency on startup")
		installDesktop = flag.Bool("install-desktop", false, "Install desktop shortcut (Linux .desktop / macOS ~/Applications/AgyLauncher.app)")
		installApp     = flag.Bool("install-app", false, "Install macOS ~/Applications/AgyLauncher.app shortcut (alias of --install-desktop)")
		noTerminal     = flag.Bool("no-terminal", false, "Run directly without auto-opening macOS Terminal window when launched from .app")
		selfTest       = flag.Bool("self-test", false, "Run non-interactive self-check and exit 0")
		dataDir        = flag.String("data-dir", "", "Custom data directory (portable ./data also supported)")
	)
	flag.Parse()

	if *selfTest {
		if err := runSelfTest(*dataDir); err != nil {
			fmt.Fprintln(os.Stderr, "SELF_TEST_FAILED:", err)
			os.Exit(1)
		}
		fmt.Println("SELF_TEST_OK")
		return
	}

	if *installDesktop || *installApp {
		entryPath, err := writeDesktopShortcut()
		if err != nil {
			fmt.Fprintln(os.Stderr, "创建桌面快捷方式失败:", err)
			os.Exit(1)
		}
		fmt.Println("已创建桌面快捷方式:", entryPath)
		return
	}

	if relaunchInMacOSTerminalIfNeeded(*dataDir, hadPSN, *noTerminal, *proxyOnly, cleanedArgs[1:]) {
		return
	}

	fmt.Println("======================================================")
	fmt.Printf("  Antigravity 启动助手 v2.4 (%s)\n", platformLabel)
	fmt.Println("  学AI和技术加QQ群：971026075")
	fmt.Println("======================================================")

	store, err := config.LoadOrInit(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "初始化配置目录失败:", err)
		os.Exit(1)
	}

	cfg := store.Get()
	changed := false
	if s := strings.TrimSpace(*clientPath); s != "" {
		cfg.ClientPath = s
		changed = true
	}
	if s := strings.TrimSpace(*upstreamArg); s != "" {
		switch strings.ToLower(s) {
		case "auto":
			cfg.UpstreamMode = config.UpstreamAuto
		case "direct":
			cfg.UpstreamMode = config.UpstreamDirect
		default:
			cfg.UpstreamMode = config.UpstreamManual
			cfg.ManualUpstream = s
		}
		changed = true
	}
	if *listenPort > 0 && *listenPort <= 65535 {
		cfg.ListenPort = *listenPort
		changed = true
	}
	if *relaxedCert {
		cfg.RelaxedCert = true
		changed = true
	}
	if *noCompat {
		cfg.CompatChannel = false
		changed = true
	}
	if changed {
		_ = store.Save(cfg)
	}

	ca, err := cert.EnsureCA(store.CertsDir())
	if err != nil {
		fmt.Fprintln(os.Stderr, "初始化本地安全证书失败:", err)
		os.Exit(1)
	}

	gw, err := proxy.Start(proxy.Options{
		Store: store,
		CA:    ca,
		OnLog: func(line string) {
			fmt.Println(line)
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "启动本地转发服务失败:", err)
		os.Exit(1)
	}
	defer gw.Close()

	fmt.Printf("数据目录: %s\n", store.DataDir())

	if *runProbe {
		route := upstream.Resolve(cfg, gw.Port())
		gw.AppendUserLog("[测速] 开始经由 " + route.Display() + " 检测云端加密连接...")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		dur, pErr := upstream.ProbeRemoteTLS(ctx, route)
		cancel()
		if pErr != nil {
			gw.AppendUserLog("[测速] 云端连接失败，请检查上游代理是否开启")
		} else {
			gw.AppendUserLog(fmt.Sprintf("[测速] 云端握手成功，耗时 %d ms，网络通道畅通", dur.Milliseconds()))
		}
	}

	proxyURL := gw.EffectiveProxyURL()
	if *proxyOnly {
		gw.AppendUserLog("[模式] 当前为仅代理模式 (--proxy-only)，请在终端执行以下环境变量后启动 Antigravity：")
		for _, line := range launcher.BuildShellExports(proxyURL, ca.CertPath, cfg) {
			fmt.Println("  " + line)
		}
	} else {
		exePath := launcher.DetectClientExe(cfg.ClientPath)
		if exePath == "" {
			gw.AppendUserLog(fmt.Sprintf("[启动] 未自动找到 %s 版 Antigravity 可执行文件，请使用 --client %s 指定路径", platformLabel, clientExample))
			fmt.Println("也可手动在终端执行以下环境变量后启动客户端：")
			for _, line := range launcher.BuildShellExports(proxyURL, ca.CertPath, cfg) {
				fmt.Println("  " + line)
			}
		} else {
			if cfg.ClientPath == "" {
				cfg.ClientPath = exePath
				_ = store.Save(cfg)
			}
			if launcher.IsClientRunning() {
				gw.AppendUserLog("[警告] 检测到 Antigravity 已在运行；如旧窗口不是由本助手拉起，请先完全退出旧窗口再重试")
			}
			certLabel := "标准本地证书"
			if cfg.RelaxedCert {
				certLabel = "宽松证书模式"
			}
			gw.AppendUserLog(fmt.Sprintf("[启动] 正在注入本地转发通道 (%s, %s) 并拉起客户端: %s", proxyURL, certLabel, exePath))
			if err := launcher.Launch(exePath, proxyURL, ca.CertPath, cfg); err != nil {
				gw.AppendUserLog("[启动] 拉起客户端失败：" + err.Error())
			} else {
				gw.AppendUserLog("[启动] 客户端已启动，保持当前终端运行即可持续接管（按 Ctrl+C 退出）")
			}
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	fmt.Println("\n[退出] 正在关闭本地转发服务...")
}

func runSelfTest(customDir string) error {
	store, err := config.LoadOrInit(customDir)
	if err != nil {
		return err
	}
	ca, err := cert.EnsureCA(store.CertsDir())
	if err != nil {
		return err
	}
	if _, err := ca.GetCertificateForHost("example.com"); err != nil {
		return err
	}
	gw, err := proxy.Start(proxy.Options{Store: store, CA: ca})
	if err != nil {
		return err
	}
	defer gw.Close()
	if gw.Port() <= 0 {
		return fmt.Errorf("invalid listen port %d", gw.Port())
	}
	return nil
}
