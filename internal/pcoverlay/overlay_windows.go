//go:build windows

package pcoverlay

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/pricecheck"
	"github.com/go-ole/go-ole"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

var (
	pcUser32   = windows.NewLazySystemDLL("user32.dll")
	pcGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	pcKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassExW     = pcUser32.NewProc("RegisterClassExW")
	pCreateWindowExW      = pcUser32.NewProc("CreateWindowExW")
	pDefWindowProcW       = pcUser32.NewProc("DefWindowProcW")
	pShowWindow           = pcUser32.NewProc("ShowWindow")
	pSetWindowPos         = pcUser32.NewProc("SetWindowPos")
	pSetForegroundWindow  = pcUser32.NewProc("SetForegroundWindow")
	pGetForegroundWindow  = pcUser32.NewProc("GetForegroundWindow")
	pGetWindowRect        = pcUser32.NewProc("GetWindowRect")
	pGetMessageW          = pcUser32.NewProc("GetMessageW")
	pTranslateMessage     = pcUser32.NewProc("TranslateMessage")
	pDispatchMessageW     = pcUser32.NewProc("DispatchMessageW")
	pPostMessageW         = pcUser32.NewProc("PostMessageW")
	pPostQuitMessage      = pcUser32.NewProc("PostQuitMessage")
	pMonitorFromPoint     = pcUser32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW      = pcUser32.NewProc("GetMonitorInfoW")
	pSetWindowRgn         = pcUser32.NewProc("SetWindowRgn")
	pCreateRoundRectRgn   = pcGdi32.NewProc("CreateRoundRectRgn")
	pGetModuleHandleW     = pcKernel32.NewProc("GetModuleHandleW")
)

const (
	wsPopup          = 0x80000000
	wsClipChildren   = 0x02000000
	wsExTopmost      = 0x00000008
	wsExToolWindow   = 0x00000080
	swHide           = 0
	swShow           = 5
	swpNoActivate    = 0x0010
	swpNoZOrder      = 0x0004
	waInactive       = 0
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmActivate       = 0x0006
	wmApp            = 0x8000
	wmAppShow        = wmApp + 10
	wmAppHide        = wmApp + 11
	wmAppExpand      = wmApp + 12
	monitorNearest   = 2

	compactWidth          = 660
	expandedWidth         = 1020
	overlayHeight         = 1040
	overlayHeightFraction = 0.92
	cornerRadius          = 14
)

var hwndTopmost = ^uintptr(0)

type rectT struct{ Left, Top, Right, Bottom int32 }
type pointT struct{ X, Y int32 }
type msgT struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      pointT
}
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}
type monitorInfo struct {
	cbSize    uint32
	rcMonitor rectT
	rcWork    rectT
	dwFlags   uint32
}

type showRequest struct {
	prepared   pricecheck.PreparedCheck
	cursorX    int
	cursorY    int
	autoSearch bool
}

// Overlay manages the persistent, pre-warmed interactive WebView2 popup window.
type Overlay struct {
	bridge *bridgeServer
	cb     Callbacks

	hwnd     uintptr
	chromium *edge.Chromium
	ready    chan error
	done     chan struct{}

	mu           sync.Mutex
	pending      *showRequest
	visible      bool
	pinned       bool
	expanded     bool
	shownAt      time.Time
	prevFgHwnd   uintptr
	lastCursorX  int
	lastCursorY  int
	debounceMs      int
	autoSearch      bool
	fontScale       int
	theme           string
	uiStyle         string
	overlayKeepDark bool
}

var (
	activeOvMu sync.RWMutex
	activeOv   *Overlay
)

// New starts the loopback bridge and pre-warms the hidden interactive WebView2
// overlay window on its dedicated STA thread.
func New(assets fs.FS, cb Callbacks) (*Overlay, error) {
	ov := &Overlay{
		cb:         cb,
		ready:      make(chan error, 1),
		done:       make(chan struct{}),
		debounceMs: 450,
		autoSearch: true,
		fontScale:  100,
		theme:      "dark",
		uiStyle:    "vaal",
	}

	cb.OnHide = ov.Hide
	cb.OnPin = ov.SetPinned
	cb.OnExpand = ov.SetExpanded

	bs, err := startBridge(assets, cb)
	if err != nil {
		return nil, err
	}
	ov.bridge = bs
	ov.cb = cb

	activeOvMu.Lock()
	activeOv = ov
	activeOvMu.Unlock()

	go ov.run()
	if err := <-ov.ready; err != nil {
		bs.close()
		return nil, err
	}
	return ov, nil
}

// UpdateSettings updates runtime preferences forwarded to the overlay frontend.
func (o *Overlay) UpdateSettings(autoSearch bool, debounceMs, fontScale int, theme, uiStyle string, keepDark bool) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.autoSearch = autoSearch
	if debounceMs > 0 {
		o.debounceMs = debounceMs
	}
	if fontScale >= 85 && fontScale <= 150 {
		o.fontScale = fontScale
	}
	if theme == "light" {
		o.theme = "light"
	} else {
		o.theme = "dark"
	}
	o.uiStyle = config.NormalizeUIStyle(uiStyle)
	o.overlayKeepDark = keepDark
	o.mu.Unlock()
}

func (o *Overlay) effectiveThemeLocked() string {
	if o.overlayKeepDark {
		return "dark"
	}
	if o.theme == "light" {
		return "light"
	}
	return "dark"
}

// Show displays the pre-warmed overlay next to (cursorX, cursorY) and loads prep.
func (o *Overlay) Show(prep pricecheck.PreparedCheck, cursorX, cursorY int, autoSearch bool) {
	if o == nil || o.hwnd == 0 {
		return
	}
	o.mu.Lock()
	o.pending = &showRequest{
		prepared:   prep,
		cursorX:    cursorX,
		cursorY:    cursorY,
		autoSearch: autoSearch,
	}
	o.mu.Unlock()
	pPostMessageW.Call(o.hwnd, wmAppShow, 0, 0)
}

// Hide dismisses the overlay and returns focus to the previously focused PoE2 window.
func (o *Overlay) Hide() {
	if o == nil || o.hwnd == 0 {
		return
	}
	pPostMessageW.Call(o.hwnd, wmAppHide, 0, 0)
}

// SetPinned toggles whether focus-loss auto-hides the overlay.
func (o *Overlay) SetPinned(pinned bool) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.pinned = pinned
	o.mu.Unlock()
}

// SetExpanded toggles between compact width (560px) and expanded width (900px)
// when hovering a listing row to show the full PoE2 roll-diff card.
func (o *Overlay) SetExpanded(expanded bool) {
	if o == nil || o.hwnd == 0 {
		return
	}
	var flag uintptr
	if expanded {
		flag = 1
	}
	pPostMessageW.Call(o.hwnd, wmAppExpand, flag, 0)
}

// Close tears down the overlay window, WebView2 controller, and loopback server.
func (o *Overlay) Close() {
	if o == nil {
		return
	}
	if o.hwnd != 0 {
		pPostMessageW.Call(o.hwnd, wmDestroy, 0, 0)
		<-o.done
	}
	if o.bridge != nil {
		o.bridge.close()
	}
	activeOvMu.Lock()
	if activeOv == o {
		activeOv = nil
	}
	activeOvMu.Unlock()
}

func (o *Overlay) run() {
	defer close(o.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_ = ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	defer ole.CoUninitialize()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("VaaluePriceCheckOverlay")

	wc := wndClassExW{
		lpfnWndProc:   windows.NewCallback(ovWndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if atom, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		o.ready <- fmt.Errorf("RegisterClassExW: %v", err)
		return
	}

	exStyle := uintptr(wsExTopmost | wsExToolWindow)
	hwnd, _, err := pCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		uintptr(wsPopup|wsClipChildren),
		0, 0, compactWidth, overlayHeight,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		o.ready <- fmt.Errorf("CreateWindowExW: %v", err)
		return
	}
	o.hwnd = hwnd

	// Dedicated WebView2 user-data directory so it never locks Wails's profile.
	dataDir := filepath.Join(os.TempDir(), "vaalue-pcoverlay-wv2")
	_ = os.MkdirAll(dataDir, 0700)

	ch := edge.NewChromium()
	ch.DataPath = dataDir
	ch.SetErrorCallback(func(e error) {
		log.Printf("pcoverlay webview2 error: %v", e)
	})
	if !ch.Embed(hwnd) {
		o.ready <- fmt.Errorf("failed to embed WebView2 into price-check overlay")
		return
	}
	ch.SetBackgroundColour(12, 14, 19, 255)
	ch.Resize()
	ch.Navigate(o.bridge.url)
	_ = ch.Hide()
	o.chromium = ch

	o.ready <- nil

	var msg msgT
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func ovWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeOvMu.RLock()
	ov := activeOv
	activeOvMu.RUnlock()

	if ov != nil {
		switch msg {
		case wmAppShow:
			ov.handleShow(hwnd)
			return 0
		case wmAppHide:
			ov.handleHide(hwnd)
			return 0
		case wmAppExpand:
			ov.handleExpand(hwnd, wParam != 0)
			return 0
		case wmSize:
			if ov.chromium != nil {
				ov.chromium.Resize()
			}
			return 0
		case wmActivate:
			if (wParam & 0xFFFF) == waInactive {
				ov.mu.Lock()
				shouldAutoHide := ov.visible && !ov.pinned && time.Since(ov.shownAt) > 280*time.Millisecond
				ov.mu.Unlock()
				if shouldAutoHide {
					ov.handleHide(hwnd)
				}
			}
			return 0
		case wmDestroy:
			if ov.chromium != nil {
				ov.chromium.ShuttingDown()
			}
			pPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (o *Overlay) handleShow(hwnd uintptr) {
	o.mu.Lock()
	req := o.pending
	o.pending = nil
	if !o.visible {
		fg, _, _ := pGetForegroundWindow.Call()
		if fg != 0 && fg != hwnd {
			o.prevFgHwnd = fg
		}
	}
	o.expanded = false
	debounce := o.debounceMs
	filterAutoSearch := o.autoSearch
	fontScale := o.fontScale
	if fontScale <= 0 {
		fontScale = 100
	}
	effTheme := o.effectiveThemeLocked()
	uiStyle := config.NormalizeUIStyle(o.uiStyle)
	o.mu.Unlock()
	if req == nil {
		return
	}

	x, y, w, h := placeOverlayNearCursor(req.cursorX, req.cursorY, compactWidth, 0)
	o.mu.Lock()
	o.lastCursorX = req.cursorX
	o.lastCursorY = req.cursorY
	o.visible = true
	o.shownAt = time.Now()
	o.mu.Unlock()

	pSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0)
	applyRoundedRegion(hwnd, w, h)
	pShowWindow.Call(hwnd, swShow)
	pSetForegroundWindow.Call(hwnd)

	if o.chromium != nil {
		if effTheme == "light" {
			o.chromium.SetBackgroundColour(228, 231, 236, 255)
		} else {
			o.chromium.SetBackgroundColour(12, 14, 18, 255)
		}
		o.chromium.Resize()
		_ = o.chromium.Show()
		o.chromium.Focus()

		payload := map[string]any{
			"prepared":   req.prepared,
			"autoSearch": req.autoSearch,
			"settings": map[string]any{
				"autoSearch": filterAutoSearch,
				"debounceMs": debounce,
				"fontScale":  fontScale,
				"theme":      effTheme,
				"uiStyle":    uiStyle,
			},
		}
		if o.cb.RateLimits != nil {
			payload["rateLimits"] = o.cb.RateLimits()
		}
		if raw, err := json.Marshal(payload); err == nil {
			o.chromium.Eval(fmt.Sprintf("window.__pcOverlayLoad && window.__pcOverlayLoad(%s);", string(raw)))
		}
	}
}

func (o *Overlay) handleHide(hwnd uintptr) {
	o.mu.Lock()
	wasVisible := o.visible
	o.visible = false
	o.expanded = false
	prev := o.prevFgHwnd
	o.mu.Unlock()

	if !wasVisible {
		return
	}
	if o.chromium != nil {
		_ = o.chromium.Hide()
	}
	pShowWindow.Call(hwnd, swHide)
	if prev != 0 && prev != hwnd {
		pSetForegroundWindow.Call(prev)
	}
}

func (o *Overlay) handleExpand(hwnd uintptr, expand bool) {
	o.mu.Lock()
	if !o.visible || o.expanded == expand {
		o.mu.Unlock()
		return
	}
	o.expanded = expand
	cx, cy := o.lastCursorX, o.lastCursorY
	o.mu.Unlock()

	var rc rectT
	pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	targetW := int32(compactWidth)
	if expand {
		targetW = int32(expandedWidth)
	}
	h := rc.Bottom - rc.Top
	if h <= 0 {
		h = overlayHeight
	}
	work := monitorWorkArea(cx, cy)
	x := rc.Left
	if x+targetW > work.Right-8 {
		x = work.Right - targetW - 8
	}
	if x < work.Left+8 {
		x = work.Left + 8
	}
	if work.Right-work.Left-16 < targetW {
		targetW = work.Right - work.Left - 16
	}

	pSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(rc.Top), uintptr(targetW), uintptr(h), swpNoActivate)
	applyRoundedRegion(hwnd, targetW, h)
	if o.chromium != nil {
		o.chromium.Resize()
	}
}

func applyRoundedRegion(hwnd uintptr, w, h int32) {
	if rgn, _, _ := pCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(h+1), cornerRadius, cornerRadius); rgn != 0 {
		pSetWindowRgn.Call(hwnd, rgn, 1)
	}
}

func monitorWorkArea(cx, cy int) rectT {
	// Pack POINT into a single 64-bit register argument on amd64 Windows.
	ptVal := uintptr(uint32(int32(cx))) | (uintptr(uint32(int32(cy))) << 32)
	hmon, _, _ := pMonitorFromPoint.Call(ptVal, monitorNearest)
	var mi monitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	if hmon != 0 {
		if ok, _, _ := pGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			return mi.rcWork
		}
	}
	return rectT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
}

func placeOverlayNearCursor(cx, cy int, w, h int32) (int32, int32, int32, int32) {
	work := monitorWorkArea(cx, cy)
	workH := work.Bottom - work.Top
	availW := work.Right - work.Left - 16
	availH := workH - 16
	if h <= 0 {
		h = int32(float64(workH) * overlayHeightFraction)
		if h < overlayHeight {
			h = overlayHeight
		}
	}
	if w > availW && availW > 320 {
		w = availW
	}
	if h > availH && availH > 320 {
		h = availH
	}

	// Prefer slightly to the right of cursor so item remains visible; flip left if near right edge.
	x := int32(cx) + 28
	if x+w > work.Right-12 {
		x = int32(cx) - w - 28
	}
	if x < work.Left+12 {
		x = work.Left + 12
	}
	y := int32(cy) - 80
	if y+h > work.Bottom-12 {
		y = work.Bottom - h - 12
	}
	if y < work.Top+12 {
		y = work.Top + 12
	}
	return x, y, w, h
}
