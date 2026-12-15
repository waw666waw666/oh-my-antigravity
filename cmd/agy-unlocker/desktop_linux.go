//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"agy-unlocker/internal/config"
)

func relaunchInMacOSTerminalIfNeeded(_ string, _, _, _ bool, _ []string) bool {
	return false
}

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
	appsDir := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		return "", err
	}
	iconDir := filepath.Join(home, ".local", "share", "icons", "hicolor", "256x256", "apps")
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		return "", err
	}
	iconPath := filepath.Join(iconDir, "agy-launcher.png")
	if err := os.WriteFile(iconPath, config.LogoPNG(), 0o644); err != nil {
		return "", err
	}
	entryPath := filepath.Join(appsDir, "agy-launcher.desktop")
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Antigravity 启动助手
Comment=Antigravity Desktop Launcher & Local Gateway
Exec="%s"
Icon=%s
Terminal=true
Categories=Development;Utility;
`, exe, iconPath)
	if err := os.WriteFile(entryPath, []byte(content), 0o644); err != nil {
		return "", err
	}
	return entryPath, nil
}
