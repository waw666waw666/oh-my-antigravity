//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"

	"agy-unlocker/internal/cert"
	"agy-unlocker/internal/config"
	"agy-unlocker/internal/launcher"
	"agy-unlocker/internal/proxy"
	"agy-unlocker/internal/ui"
)

func main() {
	var (
		trayMode    = flag.Bool("tray", false, "Start minimized to system tray")
		quickLaunch = flag.Bool("quick-launch", false, "Start in tray and immediately launch Antigravity")
		selfTest    = flag.Bool("self-test", false, "Run non-interactive self-check and exit 0")
		dataDir     = flag.String("data-dir", "", "Custom data directory (for portable/test runs)")
	)
	flag.Parse()

	ui.EnablePerMonitorDPI()

	if *selfTest {
		if err := runSelfTest(*dataDir); err != nil {
			fmt.Fprintln(os.Stderr, "SELF_TEST_FAILED:", err)
			os.Exit(1)
		}
		fmt.Println("SELF_TEST_OK")
		return
	}

	_, ok := ui.EnsureSingleInstance(ui.MainWindowClass, *quickLaunch)
	if !ok {
		// Existing instance was signaled to restore its window.
		return
	}

	store, err := config.LoadOrInit(*dataDir)
	if err != nil {
		os.Exit(1)
	}
	ca, err := cert.EnsureCA(store.CertsDir())
	if err != nil {
		os.Exit(1)
	}

	var desktopApp *ui.App
	gw, err := proxy.Start(proxy.Options{
		Store: store,
		CA:    ca,
		OnStateChanged: func() {
			if desktopApp != nil {
				desktopApp.NotifyRefresh()
			}
		},
	})
	if err != nil {
		os.Exit(1)
	}
	defer gw.Close()

	if *quickLaunch {
		cfg := store.Get()
		exePath := launcher.DetectClientExe(cfg.ClientPath)
		if exePath != "" {
			_ = launcher.Launch(exePath, gw.EffectiveProxyURL(), ca.CertPath, cfg)
		}
	}

	desktopApp = ui.NewApp(store, gw, *trayMode || *quickLaunch)
	if err := desktopApp.Run(); err != nil {
		os.Exit(1)
	}
}

func runSelfTest(customDir string) error {
	icon := ui.LoadEmbeddedAppIcon()
	if icon == 0 {
		return fmt.Errorf("failed to load embedded icon resource")
	}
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
