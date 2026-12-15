//go:build darwin

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agy-unlocker/internal/config"
)

func writeDesktopShortcut() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, _ = filepath.Abs(exe)
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return writeMacOSAppBundle(filepath.Join(home, "Applications"), exe, config.LogoPNG())
}

// buildMacOSICNS wraps a 256x256 PNG into a valid Apple ICNS container ("ic08").
func buildMacOSICNS(pngBytes []byte) []byte {
	entryLen := uint32(8 + len(pngBytes))
	totalLen := uint32(8) + entryLen
	buf := make([]byte, totalLen)
	copy(buf[0:4], "icns")
	binary.BigEndian.PutUint32(buf[4:8], totalLen)
	copy(buf[8:12], "ic08")
	binary.BigEndian.PutUint32(buf[12:16], entryLen)
	copy(buf[16:], pngBytes)
	return buf
}

func writeMacOSAppBundle(appsDir, exePath string, pngBytes []byte) (string, error) {
	appDir := filepath.Join(appsDir, "AgyLauncher.app")
	contentsDir := filepath.Join(appDir, "Contents")
	macOSDir := filepath.Join(contentsDir, "MacOS")
	resDir := filepath.Join(contentsDir, "Resources")

	for _, dir := range []string{macOSDir, resDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}

	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleDisplayName</key>
  <string>Antigravity 启动助手</string>
  <key>CFBundleExecutable</key>
  <string>launch</string>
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
  <string>2.4.0</string>
  <key>CFBundleVersion</key>
  <string>2.4.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
`
	if err := os.WriteFile(filepath.Join(contentsDir, "Info.plist"), []byte(plist), 0o644); err != nil {
		return "", err
	}

	icns := buildMacOSICNS(pngBytes)
	if err := os.WriteFile(filepath.Join(resDir, "AppIcon.icns"), icns, 0o644); err != nil {
		return "", err
	}

	quotedExe := "'" + strings.ReplaceAll(exePath, "'", "'\\''") + "'"
	script := fmt.Sprintf(`#!/usr/bin/env bash
exec osascript - %s <<'EOF'
on run argv
  set binPath to item 1 of argv
  tell application "Terminal"
    activate
    do script (quoted form of binPath)
  end tell
end run
EOF
`, quotedExe)
	if err := os.WriteFile(filepath.Join(macOSDir, "launch"), []byte(script), 0o755); err != nil {
		return "", err
	}

	return appDir, nil
}
