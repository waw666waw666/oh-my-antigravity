//go:build !windows

package launcher

import "testing"

func TestParseSingletonLockPID(t *testing.T) {
	if got := parseSingletonLockPID("ubuntu-desktop-12345"); got != 12345 {
		t.Fatalf("expected 12345, got %d", got)
	}
	if got := parseSingletonLockPID("my-host-name-99"); got != 99 {
		t.Fatalf("expected 99, got %d", got)
	}
	if got := parseSingletonLockPID("invalid"); got != 0 {
		t.Fatalf("expected 0, got %d", got)
	}
}
