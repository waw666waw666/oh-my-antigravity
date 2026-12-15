package config

import (
	"bytes"
	"image/png"
	"testing"
)

func TestLogoPNG_Valid256RGBA(t *testing.T) {
	raw := LogoPNG()
	if len(raw) == 0 {
		t.Fatal("LogoPNG returned empty slice")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode(LogoPNG()) failed: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("expected 256x256 logo, got %dx%d", b.Dx(), b.Dy())
	}
	_, _, _, cornerA := img.At(0, 0).RGBA()
	if cornerA != 0 {
		t.Fatalf("expected transparent top-left corner, got alpha=%d", cornerA)
	}
	hasOpaquePixel := false
	for y := 0; y < b.Dy() && !hasOpaquePixel; y++ {
		for x := 0; x < b.Dx(); x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a > 0x8000 {
				hasOpaquePixel = true
				break
			}
		}
	}
	if !hasOpaquePixel {
		t.Fatal("expected non-transparent foreground pixels in logo")
	}
}
