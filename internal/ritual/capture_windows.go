//go:build windows

package ritual

import (
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	rtUser32 = windows.NewLazySystemDLL("user32.dll")
	rtGdi32  = windows.NewLazySystemDLL("gdi32.dll")

	pGetForegroundWindow = rtUser32.NewProc("GetForegroundWindow")
	pGetClientRect       = rtUser32.NewProc("GetClientRect")
	pClientToScreen      = rtUser32.NewProc("ClientToScreen")
	pGetDC               = rtUser32.NewProc("GetDC")
	pReleaseDC           = rtUser32.NewProc("ReleaseDC")

	pCreateCompatibleDC     = rtGdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = rtGdi32.NewProc("CreateCompatibleBitmap")
	pSelectObject           = rtGdi32.NewProc("SelectObject")
	pBitBlt                 = rtGdi32.NewProc("BitBlt")
	pGetDIBits              = rtGdi32.NewProc("GetDIBits")
	pDeleteObject           = rtGdi32.NewProc("DeleteObject")
	pDeleteDC               = rtGdi32.NewProc("DeleteDC")
)

const (
	srccopy       = 0x00CC0020
	biRGB         = 0
	dibRGBColors  = 0
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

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

// CaptureForegroundClient passively captures the client rectangle of the
// currently focused window via DWM-composited desktop BitBlt (works in
// Borderless Windowed and Windowed modes across any monitor/resolution/DPI).
func CaptureForegroundClient() (img *image.RGBA, originX, originY int, ok bool) {
	hwnd, _, _ := pGetForegroundWindow.Call()
	if hwnd == 0 {
		return nil, 0, 0, false
	}
	var rc winRect
	r, _, _ := pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if r == 0 {
		return nil, 0, 0, false
	}
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w < 640 || h < 400 {
		return nil, 0, 0, false
	}

	var pt winPoint
	pClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))

	screenDC, _, _ := pGetDC.Call(0)
	if screenDC == 0 {
		return nil, 0, 0, false
	}
	defer pReleaseDC.Call(0, screenDC)

	memDC, _, _ := pCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, 0, 0, false
	}
	defer pDeleteDC.Call(memDC)

	bmp, _, _ := pCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, 0, 0, false
	}
	defer pDeleteObject.Call(bmp)

	old, _, _ := pSelectObject.Call(memDC, bmp)
	defer pSelectObject.Call(memDC, old)

	blt, _, _ := pBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, uintptr(pt.X), uintptr(pt.Y), srccopy)
	if blt == 0 {
		return nil, 0, 0, false
	}

	var bi bitmapInfo
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = int32(w)
	bi.Header.Height = -int32(h) // top-down
	bi.Header.Planes = 1
	bi.Header.BitCount = 32
	bi.Header.Compression = biRGB

	buf := make([]byte, w*h*4)
	lines, _, _ := pGetDIBits.Call(
		memDC,
		bmp,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if lines == 0 {
		return nil, 0, 0, false
	}

	rgba := &image.RGBA{
		Pix:    buf,
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}
	// Convert BGRA -> RGBA and force opaque alpha.
	for i := 0; i < len(buf); i += 4 {
		buf[i], buf[i+2] = buf[i+2], buf[i]
		buf[i+3] = 255
	}
	return rgba, int(pt.X), int(pt.Y), true
}
