//go:build !windows

package upstream

import (
	"context"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func systemProxySourceName() string {
	return "Linux 桌面系统代理"
}

// ReadSystemProxy inspects GNOME (gsettings) or KDE (kioslaverc) manual system proxy settings on Linux.
func ReadSystemProxy() *url.URL {
	if u := readGnomeSystemProxy(); u != nil {
		return u
	}
	return readKDESystemProxy()
}

func readGnomeSystemProxy() *url.URL {
	if _, err := exec.LookPath("gsettings"); err != nil {
		return nil
	}
	mode := gsettingsGet("org.gnome.system.proxy", "mode")
	if !strings.EqualFold(mode, "manual") {
		return nil
	}
	for _, spec := range []struct {
		schema string
		scheme string
	}{
		{"org.gnome.system.proxy.https", "http"},
		{"org.gnome.system.proxy.http", "http"},
		{"org.gnome.system.proxy.socks", "socks5"},
	} {
		host := gsettingsGet(spec.schema, "host")
		portStr := gsettingsGet(spec.schema, "port")
		port, err := strconv.Atoi(portStr)
		if host != "" && err == nil && port > 0 && port <= 65535 {
			if u := normalizeProxyURL(net.JoinHostPort(host, strconv.Itoa(port)), spec.scheme); u != nil {
				return u
			}
		}
	}
	return nil
}

func gsettingsGet(schema, key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gsettings", "get", schema, key).Output()
	if err != nil {
		return ""
	}
	return strings.Trim(strings.TrimSpace(string(out)), "'\"")
}

func readKDESystemProxy() *url.URL {
	cfgDir := os.Getenv("XDG_CONFIG_HOME")
	if cfgDir == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
		cfgDir = filepath.Join(home, ".config")
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "kioslaverc"))
	if err != nil {
		return nil
	}
	return parseKDEKioslaverc(string(raw))
}

func parseKDEKioslaverc(content string) *url.URL {
	inProxy := false
	proxyType := ""
	vals := make(map[string]string)
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.TrimSpace(line[1 : len(line)-1])
			inProxy = strings.Contains(strings.ToLower(sec), "proxy settings")
			continue
		}
		if !inProxy {
			continue
		}
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		if k == "proxytype" {
			proxyType = v
		} else {
			vals[k] = v
		}
	}
	// KDE ProxyType=1 indicates manual proxy configuration.
	if proxyType != "1" {
		return nil
	}
	for _, entry := range []struct {
		key    string
		scheme string
	}{
		{"httpsproxy", "http"},
		{"httpproxy", "http"},
		{"socksproxy", "socks5"},
	} {
		raw := strings.TrimSpace(vals[entry.key])
		if raw == "" {
			continue
		}
		// KDE may store "http://host 7890" (space-separated port) or "http://host:7890".
		parts := strings.Fields(raw)
		if len(parts) == 2 {
			raw = strings.TrimRight(parts[0], "/") + ":" + parts[1]
		}
		if u := normalizeProxyURL(raw, entry.scheme); u != nil {
			return u
		}
	}
	return nil
}
