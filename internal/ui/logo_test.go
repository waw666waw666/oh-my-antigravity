//go:build windows

package ui

import (
	"testing"

	"agy-unlocker/internal/config"
)

func TestRenderLogoBGRA_CompositesCleanly(t *testing.T) {
	bgR := uint8(colCanvas & 0xFF)
	bgG := uint8((colCanvas >> 8) & 0xFF)
	bgB := uint8((colCanvas >> 16) & 0xFF)

	for _, sz := range []int{38, 57, 76} {
		bgra, err := renderLogoBGRA(config.LogoPNG(), sz, bgR, bgG, bgB)
		if err != nil {
			t.Fatalf("renderLogoBGRA(%d) failed: %v", sz, err)
		}
		if len(bgra) != sz*sz*4 {
			t.Fatalf("unexpected byte length for size %d: got %d", sz, len(bgra))
		}
		// Top-left corner is transparent in source logo, so it must match canvas background.
		if bgra[0] != bgB || bgra[1] != bgG || bgra[2] != bgR || bgra[3] != 255 {
			t.Fatalf("size %d corner pixel = BGRA(%d,%d,%d,%d), want (%d,%d,%d,255)",
				sz, bgra[0], bgra[1], bgra[2], bgra[3], bgB, bgG, bgR)
		}
		// Ensure foreground pixels differ from background.
		diff := false
		for i := 0; i < len(bgra); i += 4 {
			if bgra[i] != bgB || bgra[i+1] != bgG || bgra[i+2] != bgR {
				diff = true
				break
			}
		}
		if !diff {
			t.Fatalf("size %d rendered solid background with no logo pixels", sz)
		}
	}
}
