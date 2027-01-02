//go:build windows

package ritual

import (
	"fmt"
	"log"
	"math"
	"runtime"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ovKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassExW         = rtUser32.NewProc("RegisterClassExW")
	pCreateWindowExW          = rtUser32.NewProc("CreateWindowExW")
	pDestroyWindow            = rtUser32.NewProc("DestroyWindow")
	pDefWindowProcW           = rtUser32.NewProc("DefWindowProcW")
	pShowWindow               = rtUser32.NewProc("ShowWindow")
	pSetWindowPos             = rtUser32.NewProc("SetWindowPos")
	pSetWindowDisplayAffinity = rtUser32.NewProc("SetWindowDisplayAffinity")
	pUpdateLayeredWindow      = rtUser32.NewProc("UpdateLayeredWindow")
	pGetMessageW          = rtUser32.NewProc("GetMessageW")
	pTranslateMessage     = rtUser32.NewProc("TranslateMessage")
	pDispatchMessageW     = rtUser32.NewProc("DispatchMessageW")
	pPostMessageW         = rtUser32.NewProc("PostMessageW")
	pPostQuitMessage      = rtUser32.NewProc("PostQuitMessage")

	pCreateDIBSection     = rtGdi32.NewProc("CreateDIBSection")
	pCreateFontW          = rtGdi32.NewProc("CreateFontW")
	pCreateSolidBrush     = rtGdi32.NewProc("CreateSolidBrush")
	pCreatePen            = rtGdi32.NewProc("CreatePen")
	pRoundRect            = rtGdi32.NewProc("RoundRect")
	pSetTextColor         = rtGdi32.NewProc("SetTextColor")
	pSetBkMode            = rtGdi32.NewProc("SetBkMode")
	pTextOutW             = rtGdi32.NewProc("TextOutW")
	pGetTextExtentPoint32 = rtGdi32.NewProc("GetTextExtentPoint32W")

	pGetModuleHandleW = ovKernel32.NewProc("GetModuleHandleW")
)

const (
	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExLayered     = 0x00080000
	wsExTransparent = 0x00000020
	wsExNoActivate  = 0x08000000
	wsExToolWindow  = 0x00000080

	swHide           = 0
	swShowNoActivate = 4
	swpNoActivate         = 0x0010
	swpShowWindow         = 0x0040
	wdaExcludeFromCapture = 0x00000011

	wmDestroy = 0x0002
	wmApp     = 0x8000
	wmShow    = wmApp + 20
	wmHide    = wmApp + 21
	wmCloseOv = wmApp + 22

	ulwAlpha    = 0x00000002
	acSrcOver   = 0
	acSrcAlpha  = 1
	transparent = 1
	psSolid     = 0
	fwBold      = 700
)

var hwndTopmost = ^uintptr(0)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type winSize struct {
	CX, CY int32
}

type blendFunction struct {
	BlendOp             uint8
	BlendFlags          uint8
	SourceConstantAlpha uint8
	AlphaFormat         uint8
}

// Badge describes one overlay pill drawn over a matched Ritual grid cell.
type Badge struct {
	X, Y      int // bottom-right anchored inside overlay coordinates
	CellW     int
	CellH     int
	Text      string
	Dimmed    bool
	HighValue bool
	Ambiguous bool
}

type pendingFrame struct {
	screenX int
	screenY int
	width   int
	height  int
	badges  []Badge
}

// Overlay is a passive, click-through, per-pixel-alpha Win32 layered window
// that paints compact price badges directly onto matched Ritual grid cells.
type Overlay struct {
	mu      sync.Mutex
	hwnd    uintptr
	frame   *pendingFrame
	visible bool
	ready   chan error
	done    chan struct{}
}

var (
	ovGlobalMu    sync.RWMutex
	ovGlobal      *Overlay
	ovClassOnce   sync.Once
	ovClassName   *uint16
	ovWndProcPtr  uintptr
)

// NewOverlay creates the hidden Win32 overlay window on a dedicated OS thread.
func NewOverlay() (*Overlay, error) {
	o := &Overlay{
		ready: make(chan error, 1),
		done:  make(chan struct{}),
	}
	ovGlobalMu.Lock()
	ovGlobal = o
	ovGlobalMu.Unlock()

	go o.run()
	if err := <-o.ready; err != nil {
		return nil, err
	}
	return o, nil
}

// ShowPositions updates the overlay position and renders badges over the grid.
func (o *Overlay) ShowPositions(screenX, screenY, width, height int, badges []Badge) {
	if o == nil || width <= 0 || height <= 0 {
		return
	}
	cp := make([]Badge, len(badges))
	copy(cp, badges)
	o.mu.Lock()
	o.frame = &pendingFrame{
		screenX: screenX,
		screenY: screenY,
		width:   width,
		height:  height,
		badges:  cp,
	}
	hwnd := o.hwnd
	o.mu.Unlock()
	if hwnd != 0 {
		pPostMessageW.Call(hwnd, wmShow, 0, 0)
	}
}

// Hide conceals the overlay without destroying its window handle.
func (o *Overlay) Hide() {
	if o == nil {
		return
	}
	o.mu.Lock()
	hwnd := o.hwnd
	wasVis := o.visible
	o.mu.Unlock()
	if hwnd != 0 && wasVis {
		pPostMessageW.Call(hwnd, wmHide, 0, 0)
	}
}

// Close destroys the overlay window and waits for its thread to exit.
func (o *Overlay) Close() {
	if o == nil {
		return
	}
	o.mu.Lock()
	hwnd := o.hwnd
	o.mu.Unlock()
	if hwnd != 0 {
		pPostMessageW.Call(hwnd, wmCloseOv, 0, 0)
	}
	<-o.done
}

func (o *Overlay) run() {
	defer close(o.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	ovClassOnce.Do(func() {
		ovClassName, _ = windows.UTF16PtrFromString("VaalueRitualOverlay")
		ovWndProcPtr = windows.NewCallback(ritualWndProc)
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   ovWndProcPtr,
			HInstance:     hInst,
			LpszClassName: ovClassName,
		}
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	className := ovClassName

	exStyle := uintptr(wsExTopmost | wsExLayered | wsExTransparent | wsExNoActivate | wsExToolWindow)
	hwnd, _, err := pCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		wsPopup,
		0, 0, 100, 100,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		o.ready <- fmt.Errorf("CreateWindowExW failed: %v", err)
		return
	}
	// Exclude the overlay from DWM/BitBlt desktop captures (Windows 10 2004+)
	// so repeated Ritual scans never capture our own price badges and oscillate.
	if ok, _, affErr := pSetWindowDisplayAffinity.Call(hwnd, wdaExcludeFromCapture); ok == 0 {
		log.Printf("ritual overlay: SetWindowDisplayAffinity(WDA_EXCLUDEFROMCAPTURE) failed: %v", affErr)
	}
	o.mu.Lock()
	o.hwnd = hwnd
	o.mu.Unlock()
	o.ready <- nil

	var msg winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func ritualWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	ovGlobalMu.RLock()
	o := ovGlobal
	ovGlobalMu.RUnlock()

	switch msg {
	case wmShow:
		if o != nil {
			o.paintFrame(hwnd)
		}
		return 0
	case wmHide:
		pShowWindow.Call(hwnd, swHide)
		if o != nil {
			o.mu.Lock()
			o.visible = false
			o.mu.Unlock()
		}
		return 0
	case wmCloseOv:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (o *Overlay) paintFrame(hwnd uintptr) {
	o.mu.Lock()
	f := o.frame
	o.mu.Unlock()
	if f == nil || f.width <= 0 || f.height <= 0 {
		pShowWindow.Call(hwnd, swHide)
		return
	}

	screenDC, _, _ := pGetDC.Call(0)
	if screenDC == 0 {
		return
	}
	defer pReleaseDC.Call(0, screenDC)

	memDC, _, _ := pCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return
	}
	defer pDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = int32(f.width)
	bi.Header.Height = -int32(f.height)
	bi.Header.Planes = 1
	bi.Header.BitCount = 32
	bi.Header.Compression = biRGB

	var bits unsafe.Pointer
	hDib, _, _ := pCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hDib == 0 || bits == nil {
		return
	}
	defer pDeleteObject.Call(hDib)

	oldBmp, _, _ := pSelectObject.Call(memDC, hDib)
	defer pSelectObject.Call(memDC, oldBmp)

	// Zero-clear buffer (fully transparent everywhere outside pills).
	nBytes := f.width * f.height * 4
	pix := unsafe.Slice((*byte)(bits), nBytes)
	clear(pix)

	// Font scaled gently with overlay height (~9 rows).
	fontSize := int32(math.Round(float64(f.height) / 30.0))
	if fontSize < 11 {
		fontSize = 11
	}
	if fontSize > 20 {
		fontSize = 20
	}
	fontName := utf16.Encode([]rune("Segoe UI\x00"))
	hFont, _, _ := pCreateFontW.Call(
		uintptr(-fontSize), 0, 0, 0, fwBold, 0, 0, 0,
		1, 0, 0, 4, 0,
		uintptr(unsafe.Pointer(&fontName[0])),
	)
	if hFont != 0 {
		oldF, _, _ := pSelectObject.Call(memDC, hFont)
		defer func() {
			pSelectObject.Call(memDC, oldF)
			pDeleteObject.Call(hFont)
		}()
	}
	pSetBkMode.Call(memDC, transparent)

	for _, b := range f.badges {
		if b.Text == "" {
			continue
		}
		drawBadgePill(memDC, pix, f.width, f.height, b)
	}

	pSetWindowPos.Call(hwnd, hwndTopmost, uintptr(f.screenX), uintptr(f.screenY), uintptr(f.width), uintptr(f.height), swpNoActivate|swpShowWindow)

	dstPt := winPoint{X: int32(f.screenX), Y: int32(f.screenY)}
	srcPt := winPoint{X: 0, Y: 0}
	sz := winSize{CX: int32(f.width), CY: int32(f.height)}
	bf := blendFunction{BlendOp: acSrcOver, SourceConstantAlpha: 255, AlphaFormat: acSrcAlpha}
	pUpdateLayeredWindow.Call(
		hwnd,
		screenDC,
		uintptr(unsafe.Pointer(&dstPt)),
		uintptr(unsafe.Pointer(&sz)),
		memDC,
		uintptr(unsafe.Pointer(&srcPt)),
		0,
		uintptr(unsafe.Pointer(&bf)),
		ulwAlpha,
	)
	pShowWindow.Call(hwnd, swShowNoActivate)

	o.mu.Lock()
	o.visible = true
	o.mu.Unlock()
}

func badgeColors(b Badge) (bg, border, text uint32, alpha uint8) {
	alpha = 230
	switch {
	case b.HighValue:
		return rgbCOLORREF(36, 26, 8), rgbCOLORREF(235, 190, 74), rgbCOLORREF(255, 224, 118), 242
	case b.Ambiguous:
		return rgbCOLORREF(32, 24, 12), rgbCOLORREF(210, 150, 62), rgbCOLORREF(245, 200, 122), alpha
	case b.Dimmed:
		return rgbCOLORREF(14, 16, 20), rgbCOLORREF(72, 78, 92), rgbCOLORREF(152, 160, 174), 148
	default:
		return rgbCOLORREF(14, 24, 20), rgbCOLORREF(92, 196, 134), rgbCOLORREF(162, 244, 192), alpha
	}
}

func drawBadgePill(memDC uintptr, pix []byte, frameW, frameH int, b Badge) {
	u16 := utf16.Encode([]rune(b.Text))
	var sz winSize
	pGetTextExtentPoint32.Call(memDC, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)), uintptr(unsafe.Pointer(&sz)))

	const padX, padY int32 = 5, 2
	pw, ph := sz.CX+padX*2, sz.CY+padY*2
	px0 := max(int32(1), int32(b.X)-pw-2)
	py0 := max(int32(1), int32(b.Y)-ph-2)
	px1, py1 := px0+pw, py0+ph
	if int(px1) >= frameW {
		px1 = int32(frameW - 1)
		px0 = px1 - pw
	}
	if int(py1) >= frameH {
		py1 = int32(frameH - 1)
		py0 = py1 - ph
	}

	bgCol, borderCol, textCol, pillAlpha := badgeColors(b)

	// Record sentinel alpha=1 via GDI paint then post-process exact alpha inside pill rect.
	hBrush, _, _ := pCreateSolidBrush.Call(uintptr(bgCol))
	hPen, _, _ := pCreatePen.Call(psSolid, 1, uintptr(borderCol))
	oldB, _, _ := pSelectObject.Call(memDC, hBrush)
	oldP, _, _ := pSelectObject.Call(memDC, hPen)
	pRoundRect.Call(memDC, uintptr(px0), uintptr(py0), uintptr(px1), uintptr(py1), 6, 6)
	pSelectObject.Call(memDC, oldB)
	pSelectObject.Call(memDC, oldP)
	pDeleteObject.Call(hBrush)
	pDeleteObject.Call(hPen)

	pSetTextColor.Call(memDC, uintptr(textCol))
	pTextOutW.Call(memDC, uintptr(px0+padX), uintptr(py0+padY), uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)))

	premultiplyPillAlpha(pix, frameW, frameH, px0, py0, px1, py1, pillAlpha)
}

func premultiplyPillAlpha(pix []byte, frameW, frameH int, x0, y0, x1, y1 int32, alpha uint8) {
	aF := float32(alpha) / 255.0
	for y := int(y0); y <= int(y1); y++ {
		if y < 0 || y >= frameH {
			continue
		}
		rowOff := y * frameW * 4
		for x := int(x0); x <= int(x1); x++ {
			if x < 0 || x >= frameW {
				continue
			}
			o := rowOff + x*4
			if pix[o] == 0 && pix[o+1] == 0 && pix[o+2] == 0 {
				continue
			}
			pix[o] = uint8(float32(pix[o]) * aF)
			pix[o+1] = uint8(float32(pix[o+1]) * aF)
			pix[o+2] = uint8(float32(pix[o+2]) * aF)
			pix[o+3] = alpha
		}
	}
}

func rgbCOLORREF(r, g, b uint8) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}
