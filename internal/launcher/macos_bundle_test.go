package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractPlistBundleExec(t *testing.T) {
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>Antigravity</string>
	<key>CFBundleExecutable</key>
	<string>AntigravityBin</string>
</dict>
</plist>`
	if got := extractPlistBundleExec(plist); got != "AntigravityBin" {
		t.Fatalf("got %q, want AntigravityBin", got)
	}
	if got := extractPlistBundleExec(`<key>CFBundleExecutable</key><string>../evil</string>`); got != "" {
		t.Fatalf("expected path-traversal value to be rejected, got %q", got)
	}
}

func TestResolveMacOSAppBinary(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "Antigravity.app")
	macDir := filepath.Join(appDir, "Contents", "MacOS")
	if err := os.MkdirAll(macDir, 0o755); err != nil {
		t.Fatal(err)
	}
	customBin := filepath.Join(macDir, "ElectronMain")
	if err := os.WriteFile(customBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(appDir, "Contents", "Info.plist")
	plist := `<plist><dict><key>CFBundleExecutable</key><string>ElectronMain</string></dict></plist>`
	if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := resolveMacOSAppBinary(appDir + string(filepath.Separator)); got != customBin {
		t.Fatalf("with Info.plist: got %q, want %q", got, customBin)
	}

	// Fallback without Info.plist uses bundle name / Antigravity
	if err := os.Remove(plistPath); err != nil {
		t.Fatal(err)
	}
	fallbackBin := filepath.Join(macDir, "Antigravity")
	if err := os.WriteFile(fallbackBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveMacOSAppBinary(appDir); got != fallbackBin {
		t.Fatalf("fallback: got %q, want %q", got, fallbackBin)
	}

	// Non-.app path passes through unchanged
	if got := resolveMacOSAppBinary(fallbackBin); got != fallbackBin {
		t.Fatalf("direct path: got %q, want %q", got, fallbackBin)
	}
}
