package upstream

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// parseScutilProxy parses the dictionary text produced by macOS `scutil --proxy`.
// Preference order matches Windows/Linux: HTTPS -> HTTP -> SOCKS5.
func parseScutilProxy(content string) *url.URL {
	vals := make(map[string]string)
	depth := 0
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasSuffix(line, "{") {
			depth++
			continue
		}
		if line == "}" {
			if depth > 0 {
				depth--
			}
			continue
		}
		// Only inspect top-level dictionary entries (depth == 1); skip nested <array> blocks like ExceptionsList.
		if depth > 1 {
			continue
		}
		kv := strings.SplitN(line, ":", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.Trim(strings.TrimSpace(kv[1]), "\"'")
		if k != "" && v != "" {
			vals[k] = v
		}
	}

	candidates := []struct {
		enableKey string
		hostKey   string
		portKey   string
		scheme    string
	}{
		{"httpsenable", "httpsproxy", "httpsport", "http"},
		{"httpenable", "httpproxy", "httpport", "http"},
		{"socksenable", "socksproxy", "socksport", "socks5"},
	}

	for _, c := range candidates {
		if vals[c.enableKey] != "1" {
			continue
		}
		host := strings.TrimSpace(vals[c.hostKey])
		portStr := strings.TrimSpace(vals[c.portKey])
		port, err := strconv.Atoi(portStr)
		if host == "" || err != nil || port <= 0 || port > 65535 {
			continue
		}
		if u := normalizeProxyURL(net.JoinHostPort(host, strconv.Itoa(port)), c.scheme); u != nil {
			return u
		}
	}
	return nil
}
