package upstream

import (
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DetectWSLHostIPs returns unique active IPv4 addresses bound to WSL virtual adapters on Windows.
func DetectWSLHostIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if !strings.Contains(strings.ToLower(iface.Name), "wsl") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsUnspecified() {
				continue
			}
			s := ip4.String()
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

// IsWSLMirroredMode reports whether %USERPROFILE%\.wslconfig configures mirrored networking.
func IsWSLMirroredMode() bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(home, ".wslconfig"))
	if err != nil {
		return false
	}
	return ParseWSLMirroredConfig(string(raw))
}

// ParseWSLMirroredConfig checks [wsl2] INI content for networkingMode = mirrored.
func ParseWSLMirroredConfig(content string) bool {
	inWsl2 := false
	for _, rawLine := range strings.Split(content, "\n") {
		line := rawLine
		if idx := strings.IndexAny(line, "#;"); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.TrimSpace(line[1 : len(line)-1])
			inWsl2 = strings.EqualFold(sec, "wsl2")
			continue
		}
		if !inWsl2 {
			continue
		}
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(kv[0]), "networkingMode") {
			return strings.EqualFold(strings.TrimSpace(kv[1]), "mirrored")
		}
	}
	return false
}

// CanDialTCP performs a brief local dial check to verify an address is reachable from Windows.
func CanDialTCP(addr string, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
