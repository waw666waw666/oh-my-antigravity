//go:build windows

package upstream

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ProbeWSLGatewayIP queries the WSL distro's /proc/net/route to dynamically discover the Windows host gateway IP.
func ProbeWSLGatewayIP(distro string, timeout time.Duration) string {
	distro = strings.TrimSpace(distro)
	if distro == "" {
		return ""
	}
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	wslExe := filepath.Join(sysRoot, "System32", "wsl.exe")
	if info, err := os.Stat(wslExe); err != nil || info.IsDir() {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, wslExe, "-d", distro, "--exec", "sh", "-c", "cat /proc/net/route 2>/dev/null")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	gw := ParseProcNetRouteGateway(string(out))
	if gw == "" || !IsLocalInterfaceIP(gw) {
		return ""
	}
	return gw
}
