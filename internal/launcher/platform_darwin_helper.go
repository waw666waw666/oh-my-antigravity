package launcher

import (
	"os"
	"path/filepath"
	"strings"

	"agy-unlocker/internal/vault"
)

// resolveMacOSAppBinary converts a macOS .app bundle directory path into the
// executable path inside Contents/MacOS. Non-.app paths are returned unchanged.
func resolveMacOSAppBinary(candidate string) string {
	clean := strings.TrimRight(strings.TrimSpace(candidate), "/\\")
	if clean == "" {
		return ""
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".app") {
		return clean
	}
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return clean
	}

	macOSDir := filepath.Join(clean, "Contents", "MacOS")
	var names []string
	if raw, err := os.ReadFile(filepath.Join(clean, "Contents", "Info.plist")); err == nil {
		if execName := extractPlistBundleExec(string(raw)); execName != "" {
			names = append(names, execName)
		}
	}
	base := filepath.Base(clean)
	if len(base) > 4 {
		names = append(names, base[:len(base)-4])
	}
	names = append(names, vault.S(vault.KClientDirName), vault.S(vault.KClientLinuxBin))

	seen := make(map[string]bool, len(names))
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		p := filepath.Join(macOSDir, n)
		if fi, statErr := os.Stat(p); statErr == nil && !fi.IsDir() {
			return p
		}
	}
	return clean
}

// extractPlistBundleExec parses <key>CFBundleExecutable</key><string>...</string>
// from an XML macOS Info.plist without external dependencies.
func extractPlistBundleExec(plistXML string) string {
	const keyTag = "<key>CFBundleExecutable</key>"
	idx := strings.Index(plistXML, keyTag)
	if idx < 0 {
		return ""
	}
	rest := plistXML[idx+len(keyTag):]
	openIdx := strings.Index(rest, "<string>")
	if openIdx < 0 {
		return ""
	}
	rest = rest[openIdx+len("<string>"):]
	closeIdx := strings.Index(rest, "</string>")
	if closeIdx < 0 {
		return ""
	}
	val := strings.TrimSpace(rest[:closeIdx])
	if val == "" || strings.ContainsAny(val, `/\`) {
		return ""
	}
	return val
}
