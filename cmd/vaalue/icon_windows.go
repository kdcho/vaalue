//go:build windows

package main

import (
	_ "embed"
	"encoding/binary"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed icon.ico
var embeddedICO []byte

// applyWindowIcon decodes the 16px and 48px PNG frames from embeddedICO and
// applies them to the Wails top-level window (title bar, taskbar, and Alt+Tab).
func applyWindowIcon() {
	smallFrame := extractICOFrame(embeddedICO, 16)
	bigFrame := extractICOFrame(embeddedICO, 48)
	if len(smallFrame) == 0 || len(bigFrame) == 0 {
		return
	}

	user32 := windows.NewLazySystemDLL("user32.dll")
	pCreateIcon := user32.NewProc("CreateIconFromResourceEx")
	pSendMsg := user32.NewProc("SendMessageW")
	pSetClassLongPtr := user32.NewProc("SetClassLongPtrW")

	hSmall, _, _ := pCreateIcon.Call(
		uintptr(unsafe.Pointer(&smallFrame[0])),
		uintptr(len(smallFrame)),
		1, // TRUE = icon
		0x00030000,
		16, 16, 0,
	)
	hBig, _, _ := pCreateIcon.Call(
		uintptr(unsafe.Pointer(&bigFrame[0])),
		uintptr(len(bigFrame)),
		1,
		0x00030000,
		48, 48, 0,
	)
	if hSmall == 0 && hBig == 0 {
		return
	}

	const (
		wmSetIcon = 0x0080
		iconSmall = 0
		iconBig   = 1
	)
	gclpHIcon := ^uintptr(13)   // (int)-14 = GCLP_HICON
	gclpHIconSm := ^uintptr(33) // (int)-34 = GCLP_HICONSM

	// Retry briefly until Wails finishes creating our process's "Vaalue" HWND.
	go func() {
		for attempt := 0; attempt < 60; attempt++ {
			hwnd := findOwnWindow(windowTitle)
			if hwnd != 0 {
				if hSmall != 0 {
					pSetClassLongPtr.Call(hwnd, gclpHIconSm, hSmall)
					pSendMsg.Call(hwnd, wmSetIcon, iconSmall, hSmall)
				}
				if hBig != 0 {
					pSetClassLongPtr.Call(hwnd, gclpHIcon, hBig)
					pSendMsg.Call(hwnd, wmSetIcon, iconBig, hBig)
				}
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
}

type dwmMargins struct {
	Left   int32
	Right  int32
	Top    int32
	Bottom int32
}

// applyNativeWindowTheme immediately updates the Windows 10/11 titlebar dark/light
// mode, caption color, and Windows 11 Acrylic backdrop to match Vaalue's active
// theme without requiring a window refocus or restart.
func applyNativeWindowTheme(light, useAcrylic bool, uiStyle string) {
	dwmapi := windows.NewLazySystemDLL("dwmapi.dll")
	pDwmSetWindowAttribute := dwmapi.NewProc("DwmSetWindowAttribute")
	pDwmExtendFrame := dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	user32 := windows.NewLazySystemDLL("user32.dll")
	pSetWindowPos := user32.NewProc("SetWindowPos")

	const (
		dwmwaUseImmersiveDarkMode = 20
		dwmwaCaptionColor         = 35
		dwmwaTextColor            = 36
		dwmwaSystemBackdropType   = 38

		dwmwaColorDefault = 0xFFFFFFFF

		dwmsbtNone    uint32 = 1
		dwmsbtAcrylic uint32 = 3

		swpNoSize       = 0x0001
		swpNoMove       = 0x0002
		swpNoZOrder     = 0x0004
		swpNoActivate   = 0x0010
		swpFrameChanged = 0x0020
	)

	var darkMode uint32 = 1
	var captionCol uint32 = 0x00201714 // #141720 (BGR) matching dark --panel
	var textCol uint32 = 0x00F2E9E6    // #e6e9f2 (BGR) matching dark --text
	if light {
		darkMode = 0
		captionCol = 0x00F6FAFB // #fbfaf6 (BGR) matching light --panel
		textCol = 0x002A201C    // #1c202a (BGR) matching light --text
	}
	if uiStyle == "vaal" {
		// Continue the top edge of Vaal's --topbar-bg gradient into the titlebar.
		captionCol = 0x00191B1F // #1f1b19 (BGR)
		textCol = 0x00D5DFE6    // #e6dfd5 (BGR)
		if light {
			captionCol = 0x0088AECF // #cfae88 (BGR)
			textCol = 0x00101426    // #261410 (BGR)
		}
	}

	backdrop := dwmsbtNone
	margins := dwmMargins{0, 0, 0, 0}
	if useAcrylic {
		backdrop = dwmsbtAcrylic
		margins = dwmMargins{-1, -1, -1, -1}
		captionCol = dwmwaColorDefault
		textCol = dwmwaColorDefault
	}

	apply := func(hwnd uintptr) {
		_, _, _ = pDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkMode)), unsafe.Sizeof(darkMode))
		_, _, _ = pDwmExtendFrame.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
		_, _, _ = pDwmSetWindowAttribute.Call(hwnd, dwmwaSystemBackdropType, uintptr(unsafe.Pointer(&backdrop)), unsafe.Sizeof(backdrop))
		_, _, _ = pDwmSetWindowAttribute.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionCol)), unsafe.Sizeof(captionCol))
		_, _, _ = pDwmSetWindowAttribute.Call(hwnd, dwmwaTextColor, uintptr(unsafe.Pointer(&textCol)), unsafe.Sizeof(textCol))
		_, _, _ = pSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}

	if hwnd := findOwnWindow(windowTitle); hwnd != 0 {
		apply(hwnd)
		return
	}
	go func() {
		for attempt := 0; attempt < 40; attempt++ {
			if hwnd := findOwnWindow(windowTitle); hwnd != 0 {
				apply(hwnd)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
}

// extractICOFrame extracts the raw frame bytes matching wantSize (or the first
// available frame if an exact match isn't found) from a standard ICO file.
func extractICOFrame(ico []byte, wantSize int) []byte {
	if len(ico) < 6 {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	if len(ico) < 6+16*count {
		return nil
	}
	var fallback []byte
	for i := 0; i < count; i++ {
		ent := ico[6+16*i : 6+16*(i+1)]
		sz := int(ent[0])
		if sz == 0 {
			sz = 256
		}
		bytesInRes := int(binary.LittleEndian.Uint32(ent[8:12]))
		offset := int(binary.LittleEndian.Uint32(ent[12:16]))
		if offset < 0 || bytesInRes <= 0 || offset+bytesInRes > len(ico) {
			continue
		}
		frame := ico[offset : offset+bytesInRes]
		if fallback == nil {
			fallback = frame
		}
		if sz == wantSize {
			return frame
		}
	}
	return fallback
}
