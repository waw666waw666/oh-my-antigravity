package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestStripMacOSLaunchArgs(t *testing.T) {
	cleaned, hadPSN := stripMacOSLaunchArgs([]string{"/Applications/AgyLauncher.app/Contents/MacOS/agy-launcher", "-psn_0_123456", "--probe"})
	if !hadPSN {
		t.Fatal("expected hadPSN=true")
	}
	want := []string{"/Applications/AgyLauncher.app/Contents/MacOS/agy-launcher", "--probe"}
	if !reflect.DeepEqual(cleaned, want) {
		t.Fatalf("got %v, want %v", cleaned, want)
	}

	cleaned2, hadPSN2 := stripMacOSLaunchArgs([]string{"./agy-launcher", "--proxy-only"})
	if hadPSN2 {
		t.Fatal("expected hadPSN=false")
	}
	if !reflect.DeepEqual(cleaned2, []string{"./agy-launcher", "--proxy-only"}) {
		t.Fatalf("unexpected cleaned args: %v", cleaned2)
	}
}

func TestIsInsideMacOSAppBundle(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/Applications/AgyLauncher.app/Contents/MacOS/agy-launcher", true},
		{"/Users/demo/Downloads/AgyLauncher.app/Contents/MacOS/agy-launcher", true},
		{"/Users/demo/Downloads/agy-launcher-darwin-arm64", false},
		{"/usr/local/bin/agy-launcher", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isInsideMacOSAppBundle(tc.path); got != tc.want {
			t.Errorf("isInsideMacOSAppBundle(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestBuildMacOSTerminalCommand(t *testing.T) {
	script := buildMacOSTerminalCommand("/Users/alice's mac/AgyLauncher.app/Contents/MacOS/agy-launcher", []string{"--probe", "--upstream", "http://127.0.0.1:7890"})
	mustContain := []string{
		"#!/bin/sh\n",
		"export AGY_IN_TERMINAL=1\n",
		`exec '/Users/alice'\''s mac/AgyLauncher.app/Contents/MacOS/agy-launcher' '--probe' '--upstream' 'http://127.0.0.1:7890'`,
	}
	for _, sub := range mustContain {
		if !strings.Contains(script, sub) {
			t.Fatalf("script missing %q:\n%s", sub, script)
		}
	}
}

func TestRenderMacOSInfoPlist(t *testing.T) {
	plist := renderMacOSInfoPlist("2.4.1")
	for _, want := range []string{
		"<key>CFBundleExecutable</key>\n  <string>agy-launcher</string>",
		"<key>CFBundleIconFile</key>\n  <string>AppIcon.icns</string>",
		"<key>CFBundleShortVersionString</key>\n  <string>2.4.1</string>",
		"<key>LSMinimumSystemVersion</key>\n  <string>12.0</string>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("Info.plist missing %q", want)
		}
	}
}
