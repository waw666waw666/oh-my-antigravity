package upstream

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"agy-unlocker/internal/vault"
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

// IsLocalInterfaceIP reports whether ipStr matches loopback or any active local interface IP.
func IsLocalInterfaceIP(ipStr string) bool {
	target := net.ParseIP(strings.TrimSpace(ipStr))
	if target == nil {
		return false
	}
	if target.IsLoopback() {
		return true
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP.Equal(target) {
				return true
			}
		}
	}
	return false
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
	return ParseWSLMirroredConfig(DecodeConfigText(raw))
}

// DecodeConfigText decodes UTF-8 (with optional BOM) or UTF-16 LE/BE text files created on Windows.
func DecodeConfigText(raw []byte) string {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return string(raw[3:])
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16Bytes(raw[2:], binary.LittleEndian)
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16Bytes(raw[2:], binary.BigEndian)
	}
	if len(raw) >= 4 && len(raw)%2 == 0 {
		nulOdd := 0
		for i := 1; i < len(raw) && i < 64; i += 2 {
			if raw[i] == 0 {
				nulOdd++
			}
		}
		if nulOdd >= 2 {
			return decodeUTF16Bytes(raw, binary.LittleEndian)
		}
	}
	return string(raw)
}

func decodeUTF16Bytes(b []byte, order binary.ByteOrder) string {
	n := len(b) / 2
	u16s := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16s[i] = order.Uint16(b[2*i : 2*i+2])
	}
	return string(utf16.Decode(u16s))
}

// ParseWSLMirroredConfig checks [wsl2] INI content for networkingMode = mirrored (last assignment wins).
func ParseWSLMirroredConfig(content string) bool {
	content = strings.TrimPrefix(content, "\ufeff")
	inWsl2 := false
	mirrored := false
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
			mirrored = strings.EqualFold(strings.TrimSpace(kv[1]), "mirrored")
		}
	}
	return mirrored
}

// DetectConfiguredWSLDistro returns the active WSL distro configured for the client, if any.
func DetectConfiguredWSLDistro() string {
	if envDistro := strings.TrimSpace(os.Getenv(vault.S(vault.KEnvWSLDistro))); envDistro != "" {
		return envDistro
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	statePath := filepath.Join(appData, vault.S(vault.KClientDirName), vault.S(vault.KWSLStateFile))
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return ""
	}
	var st struct {
		Distro string `json:"distro"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return ""
	}
	return strings.TrimSpace(st.Distro)
}

// ParseProcNetRouteGateway extracts the default IPv4 gateway from Linux /proc/net/route text.
func ParseProcNetRouteGateway(routeText string) string {
	lines := strings.Split(routeText, "\n")
	for i, line := range lines {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		if fields[1] != "00000000" || fields[2] == "00000000" || len(fields[2]) != 8 {
			continue
		}
		v, err := strconv.ParseUint(fields[2], 16, 32)
		if err != nil {
			continue
		}
		ip := net.IPv4(byte(v&0xFF), byte((v>>8)&0xFF), byte((v>>16)&0xFF), byte((v>>24)&0xFF))
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		return ip.String()
	}
	return ""
}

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

// CanDialTCP performs a brief local dial check to verify an address is reachable from Windows.
func CanDialTCP(addr string, timeout time.Duration) bool {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
