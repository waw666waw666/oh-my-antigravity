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
	appDir, err := writeMacOSAppBundle(appsDir, fakeExe, config.LogoPNG())
	if err != nil {
		t.Fatalf("writeMacOSAppBundle failed: %v", err)
	}
	if filepath.Base(appDir) != "AgyLauncher.app" {
		t.Fatalf("unexpected bundle dir: %s", appDir)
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

	launchRaw, err := os.ReadFile(filepath.Join(appDir, "Contents", "MacOS", "launch"))
	if err != nil {
		t.Fatalf("read launch script: %v", err)
	}
	if !strings.Contains(string(launchRaw), "osascript") || !strings.Contains(string(launchRaw), "quoted form of binPath") {
		t.Fatalf("unexpected launch script:\n%s", string(launchRaw))
	}
}
