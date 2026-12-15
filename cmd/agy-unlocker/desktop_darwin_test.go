//go:build darwin

package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agy-unlocker/internal/config"
)

func TestWriteMacOSAppBundle(t *testing.T) {
	appsDir := t.TempDir()
	fakeExe := filepath.Join(appsDir, "agy launcher's bin")
	fakeBody := []byte("fake-macho-binary-content")
	if err := os.WriteFile(fakeExe, fakeBody, 0o755); err != nil {
		t.Fatalf("write fake exe: %v", err)
	}

	appDir, err := writeMacOSAppBundle(appsDir, fakeExe, config.LogoPNG())
	if err != nil {
		t.Fatalf("writeMacOSAppBundle failed: %v", err)
	}
	if filepath.Base(appDir) != "AgyLauncher.app" {
		t.Fatalf("unexpected bundle dir: %s", appDir)
	}

	plistRaw, err := os.ReadFile(filepath.Join(appDir, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("read Info.plist: %v", err)
	}
	if !strings.Contains(string(plistRaw), "<string>agy-launcher</string>") {
		t.Fatalf("Info.plist should point CFBundleExecutable to agy-launcher:\n%s", string(plistRaw))
	}

	icns, err := os.ReadFile(filepath.Join(appDir, "Contents", "Resources", "AppIcon.icns"))
	if err != nil {
		t.Fatalf("read AppIcon.icns: %v", err)
	}
	if len(icns) < 24 || string(icns[0:4]) != "icns" || string(icns[8:12]) != "ic08" {
		t.Fatalf("invalid ICNS header: %x", icns[:16])
	}
	if binary.BigEndian.Uint32(icns[4:8]) != uint32(len(icns)) {
		t.Fatalf("ICNS total length mismatch")
	}
	if !bytes.Equal(icns[16:], config.LogoPNG()) {
		t.Fatalf("ICNS payload does not match embedded PNG")
	}

	binPath := filepath.Join(appDir, "Contents", "MacOS", "agy-launcher")
	gotBin, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("read bundled binary: %v", err)
	}
	if !bytes.Equal(gotBin, fakeBody) {
		t.Fatalf("bundled binary mismatch")
	}
	fi, err := os.Stat(binPath)
	if err != nil {
		t.Fatalf("stat bundled binary: %v", err)
	}
	if fi.Mode()&0o111 == 0 {
		t.Fatalf("bundled binary is not executable: mode=%v", fi.Mode())
	}

	// Re-installing from the already-bundled binary must succeed in-place.
	if _, err := writeMacOSAppBundle(appsDir, binPath, config.LogoPNG()); err != nil {
		t.Fatalf("in-place reinstall failed: %v", err)
	}
}
