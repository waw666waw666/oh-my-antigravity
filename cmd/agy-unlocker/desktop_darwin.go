//go:build darwin

package main

import (
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"agy-unlocker/internal/config"
)

func isCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// relaunchInMacOSTerminalIfNeeded opens a macOS Terminal window running this
// executable when double-clicked as AgyLauncher.app from Finder/Launchpad
// (non-TTY stdin/stdout), avoiding AppleScript TCC prompts and keeping live
// Chinese flow logs visible.
func relaunchInMacOSTerminalIfNeeded(customDataDir string, hadPSN, noTerminal, proxyOnly bool, forwardArgs []string) bool {
	if noTerminal || proxyOnly || os.Getenv("AGY_IN_TERMINAL") != "" {
		return false
	}
	if isCharDevice(os.Stdin) || isCharDevice(os.Stdout) {
		return false
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return false
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	exe, _ = filepath.Abs(exe)
	if !hadPSN && !isInsideMacOSAppBundle(exe) {
		return false
	}

	dataDir := customDataDir
	if dataDir == "" {
		dataDir, err = config.ResolveDataDir()
		if err != nil {
			return false
		}
	} else {
		if absDir, absErr := filepath.Abs(dataDir); absErr == nil {
			dataDir = absDir
		}
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			return false
		}
	}

	cmdFile := filepath.Join(dataDir, "launch.command")
	script := buildMacOSTerminalCommand(exe, forwardArgs)
	if err := os.WriteFile(cmdFile, []byte(script), 0o755); err != nil {
		return false
	}
	if err := exec.Command("open", "-a", "Terminal", cmdFile).Run(); err != nil {
		return false
	}
	return true
}

func writeDesktopShortcut() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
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

func copyExecutableFile(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if dstInfo, statErr := os.Stat(dst); statErr == nil && os.SameFile(srcInfo, dstInfo) {
		return os.Chmod(dst, 0o755)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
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

	plist := renderMacOSInfoPlist("2.4.1")
	if err := os.WriteFile(filepath.Join(contentsDir, "Info.plist"), []byte(plist), 0o644); err != nil {
		return "", err
	}

	icns := buildMacOSICNS(pngBytes)
	if err := os.WriteFile(filepath.Join(resDir, "AppIcon.icns"), icns, 0o644); err != nil {
		return "", err
	}

	dstBin := filepath.Join(macOSDir, "agy-launcher")
	if err := copyExecutableFile(exePath, dstBin); err != nil {
		return "", err
	}
	// Clean up legacy v2.4.0 shell wrapper if upgrading an existing ~/Applications/AgyLauncher.app.
	_ = os.Remove(filepath.Join(macOSDir, "launch"))

	return appDir, nil
}
