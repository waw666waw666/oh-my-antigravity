package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// stripMacOSLaunchArgs removes macOS LaunchServices process serial number flags
// (e.g. "-psn_0_123456") before flag.Parse so Finder-launched .app bundles never
// abort with an unknown-flag error.
func stripMacOSLaunchArgs(args []string) ([]string, bool) {
	if len(args) == 0 {
		return args, false
	}
	out := make([]string, 0, len(args))
	out = append(out, args[0])
	hadPSN := false
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "-psn_") {
			hadPSN = true
			continue
		}
		out = append(out, arg)
	}
	return out, hadPSN
}

// isInsideMacOSAppBundle reports whether exePath lives inside <Name>.app/Contents/MacOS/.
func isInsideMacOSAppBundle(exePath string) bool {
	if strings.TrimSpace(exePath) == "" {
		return false
	}
	norm := strings.ReplaceAll(filepath.Clean(exePath), "\\", "/")
	parts := strings.Split(norm, "/")
	for i := 0; i+3 < len(parts); i++ {
		if strings.HasSuffix(strings.ToLower(parts[i]), ".app") &&
			parts[i+1] == "Contents" &&
			parts[i+2] == "MacOS" {
			return true
		}
	}
	return false
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// buildMacOSTerminalCommand builds a local .command launcher script executed by
// Terminal.app when AgyLauncher.app is double-clicked in Finder/Launchpad.
func buildMacOSTerminalCommand(exePath string, args []string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("export AGY_IN_TERMINAL=1\n")
	b.WriteString("exec ")
	b.WriteString(shellSingleQuote(exePath))
	for _, arg := range args {
		b.WriteByte(' ')
		b.WriteString(shellSingleQuote(arg))
	}
	b.WriteByte('\n')
	return b.String()
}

// renderMacOSInfoPlist builds Info.plist for a self-contained AgyLauncher.app
// whose CFBundleExecutable points directly to the compiled Mach-O binary.
func renderMacOSInfoPlist(version string) string {
	if strings.TrimSpace(version) == "" {
		version = "2.4.1"
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleDisplayName</key>
  <string>Antigravity 启动助手</string>
  <key>CFBundleExecutable</key>
  <string>agy-launcher</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon.icns</string>
  <key>CFBundleIdentifier</key>
  <string>com.ohmyantigravity.launcher</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>AgyLauncher</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>%s</string>
  <key>CFBundleVersion</key>
  <string>%s</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
`, version, version)
}
