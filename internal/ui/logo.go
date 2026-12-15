//go:build windows

package ui

import (
	"bytes"
	"image"
	_ "image/png"
	"math"
	"unsafe"

	"agy-unlocker/internal/config"
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// renderLogoBGRA decodes pngBytes, area-resamples it in premultiplied alpha to size x size,
// and composites it onto the given solid background color as top-down 32-bit BGRA bytes.
func renderLogoBGRA(pngBytes []byte, size int, bgR, bgG, bgB uint8) ([]byte, error) {
	if size <= 0 {
		return nil, nil
	}
	img, _, err := image.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}

	b := img.Bounds()
	srcW := b.Dx()
	srcH := b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, nil
	}

	totalSrc := srcW * srcH
	pr := make([]float64, totalSrc)
	pg := make([]float64, totalSrc)
	pb := make([]float64, totalSrc)
	pa := make([]float64, totalSrc)

	for sy := 0; sy < srcH; sy++ {
		for sx := 0; sx < srcW; sx++ {
			r16, g16, b16, a16 := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
			idx := sy*srcW + sx
			a := float64(a16) / 65535.0
			pa[idx] = a
			pr[idx] = (float64(r16) / 65535.0) * 255.0
			pg[idx] = (float64(g16) / 65535.0) * 255.0
			pb[idx] = (float64(b16) / 65535.0) * 255.0
		}
	}

	out := make([]byte, size*size*4)
	sxScale := float64(srcW) / float64(size)
	syScale := float64(srcH) / float64(size)

	for dy := 0; dy < size; dy++ {
		sy0 := float64(dy) * syScale
		sy1 := float64(dy+1) * syScale
		iy0 := int(math.Floor(sy0))
		if iy0 < 0 {
			iy0 = 0
		}
		iy1 := int(math.Floor(sy1 - 1e-9))
		if iy1 >= srcH {
			iy1 = srcH - 1
		}
		if iy1 < iy0 {
			iy1 = iy0
		}

		for dx := 0; dx < size; dx++ {
			sx0 := float64(dx) * sxScale
			sx1 := float64(dx+1) * sxScale
			ix0 := int(math.Floor(sx0))
			if ix0 < 0 {
				ix0 = 0
			}
			ix1 := int(math.Floor(sx1 - 1e-9))
			if ix1 >= srcW {
				ix1 = srcW - 1
			}
			if ix1 < ix0 {
				ix1 = ix0
			}

			var accR, accG, accB, accA, accW float64
			for sy := iy0; sy <= iy1; sy++ {
				wy := math.Min(sy1, float64(sy+1)) - math.Max(sy0, float64(sy))
				if wy <= 0 {
					continue
				}
				rowOff := sy * srcW
				for sx := ix0; sx <= ix1; sx++ {
					wx := math.Min(sx1, float64(sx+1)) - math.Max(sx0, float64(sx))
					if wx <= 0 {
						continue
					}
					w := wx * wy
					sidx := rowOff + sx
					accR += pr[sidx] * w
					accG += pg[sidx] * w
					accB += pb[sidx] * w
					accA += pa[sidx] * w
					accW += w
				}
			}

			var r, g, bl float64
			if accW > 0 {
				a := accA / accW
				if a > 1.0 {
					a = 1.0
				}
				invA := 1.0 - a
				r = (accR / accW) + float64(bgR)*invA
				g = (accG / accW) + float64(bgG)*invA
				bl = (accB / accW) + float64(bgB)*invA
			} else {
				r, g, bl = float64(bgR), float64(bgG), float64(bgB)
			}

			clampByte := func(v float64) byte {
				iv := int(math.Round(v))
				if iv < 0 {
					return 0
				}
				if iv > 255 {
					return 255
				}
				return byte(iv)
			}

			do := (dy*size + dx) * 4
			out[do] = clampByte(bl)
			out[do+1] = clampByte(g)
			out[do+2] = clampByte(r)
			out[do+3] = 255
		}
	}
	return out, nil
}

func createLogoBitmap(size int) uintptr {
	if size <= 0 {
		return 0
	}
	bgR := uint8(colCanvas & 0xFF)
	bgG := uint8((colCanvas >> 8) & 0xFF)
	bgB := uint8((colCanvas >> 16) & 0xFF)

	bgra, err := renderLogoBGRA(config.LogoPNG(), size, bgR, bgG, bgB)
	if err != nil || len(bgra) == 0 {
		return 0
	}

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return 0
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hbmp, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(size), uintptr(size))
	if hbmp == 0 {
		return 0
	}

	bmi := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:    int32(size),
			Height:   -int32(size), // top-down DIB
			Planes:   1,
			BitCount: 32,
		},
	}
	rows, _, _ := procSetDIBits.Call(
		hdcScreen,
		hbmp,
		0,
		uintptr(size),
		uintptr(unsafe.Pointer(&bgra[0])),
		uintptr(unsafe.Pointer(&bmi)),
		0,
	)
	if rows == 0 {
		_, _, _ = procDeleteObject.Call(hbmp)
		return 0
	}
	return hbmp
}

func (a *App) ensureLogoBitmap() (uintptr, int32) {
	sz := a.px(38)
	if a.logoBmp != 0 && a.logoSize == sz {
		return a.logoBmp, a.logoSize
	}
	if a.logoBmp != 0 {
		_, _, _ = procDeleteObject.Call(a.logoBmp)
		a.logoBmp = 0
		a.logoSize = 0
	}
	hbmp := createLogoBitmap(int(sz))
	if hbmp == 0 {
		return 0, 0
	}
	a.logoBmp = hbmp
	a.logoSize = sz
	return a.logoBmp, a.logoSize
}

func (a *App) drawHeaderLogo(hdc uintptr) {
	hbmp, sz := a.ensureLogoBitmap()
	if hbmp == 0 || sz <= 0 {
		drawRoundBox(hdc, a.px(18), a.px(16), a.px(23), a.px(54), a.px(4), colBtnPrimary, colBtnPrimary)
		return
	}
	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return
	}
	oldBmp, _, _ := procSelectObject.Call(memDC, hbmp)
	_, _, _ = procBitBlt.Call(
		hdc,
		uintptr(a.px(18)),
		uintptr(a.px(16)),
		uintptr(sz),
		uintptr(sz),
		memDC,
		0,
		0,
		srcCopy,
	)
	_, _, _ = procSelectObject.Call(memDC, oldBmp)
	_, _, _ = procDeleteDC.Call(memDC)
}
