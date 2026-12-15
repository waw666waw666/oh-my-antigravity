//go:build darwin

package upstream

import (
	"context"
	"net/url"
	"os/exec"
	"time"
)

func systemProxySourceName() string {
	return "macOS 系统代理"
}

// ReadSystemProxy queries macOS system proxy settings via `scutil --proxy`.
func ReadSystemProxy() *url.URL {
	return readMacOSSystemProxy()
}

func readMacOSSystemProxy() *url.URL {
	if _, err := exec.LookPath("scutil"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
	if err != nil {
		return nil
	}
	return parseScutilProxy(string(out))
}
