//go:build windows

package hotkey

import (
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	hkUser32   = windows.NewLazySystemDLL("user32.dll")
	hkKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pSetWindowsHookExW             = hkUser32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHookEx           = hkUser32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx                = hkUser32.NewProc("CallNextHookEx")
	pGetMessageW                   = hkUser32.NewProc("GetMessageW")
	pTranslateMessage              = hkUser32.NewProc("TranslateMessage")
	pDispatchMessageW              = hkUser32.NewProc("DispatchMessageW")
	pPostThreadMessageW            = hkUser32.NewProc("PostThreadMessageW")
	pGetAsyncKeyState              = hkUser32.NewProc("GetAsyncKeyState")
	pGetForegroundWindow           = hkUser32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcessId      = hkUser32.NewProc("GetWindowThreadProcessId")
	pGetClassNameW                 = hkUser32.NewProc("GetClassNameW")
	pGetCursorPos                  = hkUser32.NewProc("GetCursorPos")
	pGetClipboardSequenceNumber    = hkUser32.NewProc("GetClipboardSequenceNumber")
	pSendInput                     = hkUser32.NewProc("SendInput")
	pGetCurrentThreadId            = hkKernel32.NewProc("GetCurrentThreadId")
	pOpenProcess                   = hkKernel32.NewProc("OpenProcess")
	pCloseHandle                   = hkKernel32.NewProc("CloseHandle")
	pQueryFullProcessImageNameW    = hkKernel32.NewProc("QueryFullProcessImageNameW")
)

const (
	whKeyboardLL = 13
	wmKeyDown    = 0x0100
	wmSysKeyDown = 0x0104
	wmQuit       = 0x0012

	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12 // Alt

	llkhfInjected = 0x00000010

	processQueryLimitedInfo = 0x1000
)

type kbdLLHookStruct struct {
	VKCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type winPoint struct {
	X, Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

// Listener manages a PoE2-gated Windows low-level keyboard hook that triggers
// clipboard item capture only when Path of Exile 2 is focused.
type Listener struct {
	onCapture func(itemText string, cursorX, cursorY int)

	mu               sync.Mutex
	enabled          bool
	restoreClipboard bool
	combo            Combo
	hideoutEnabled   bool
	hideoutCombo     Combo
	ritualEnabled    bool
	ritualCombo      Combo
	onRitual         func()
	capturing        atomic.Bool
	sendingHideout   atomic.Bool
	lastFireNano     atomic.Int64
	lastHideoutNano  atomic.Int64
	lastRitualNano   atomic.Int64

	threadID uint32
	ready    chan error
	done     chan struct{}
}

var (
	activeHookMu sync.RWMutex
	activeHook   *Listener
)

// Start launches the background Win32 keyboard hook listener. It returns
// immediately once the hook is registered.
func Start(comboStr string, enabled, restoreClipboard bool, onCapture func(itemText string, cursorX, cursorY int)) (*Listener, error) {
	combo, err := ParseCombo(comboStr)
	if err != nil {
		combo, _ = ParseCombo("Ctrl+D")
	}
	l := &Listener{
		onCapture:        onCapture,
		enabled:          enabled,
		restoreClipboard: restoreClipboard,
		combo:            combo,
		ready:            make(chan error, 1),
		done:             make(chan struct{}),
	}
	activeHookMu.Lock()
	activeHook = l
	activeHookMu.Unlock()

	go l.run()
	if err := <-l.ready; err != nil {
		return nil, err
	}
	return l, nil
}

// Update hot-reloads the hotkey combo, enabled state, and clipboard restore flag.
func (l *Listener) Update(comboStr string, enabled, restoreClipboard bool) {
	if l == nil {
		return
	}
	combo, err := ParseCombo(comboStr)
	l.mu.Lock()
	l.enabled = enabled
	l.restoreClipboard = restoreClipboard
	if err == nil {
		l.combo = combo
	}
	l.mu.Unlock()
}

// UpdateHideout hot-reloads the PoE2-only /hideout chat command hotkey.
func (l *Listener) UpdateHideout(comboStr string, enabled, restoreClipboard bool) {
	if l == nil {
		return
	}
	combo, err := ParseCombo(comboStr)
	l.mu.Lock()
	l.hideoutEnabled = enabled
	l.restoreClipboard = restoreClipboard
	if err == nil {
		l.hideoutCombo = combo
	} else if l.hideoutCombo.VK == 0 {
		l.hideoutCombo, _ = ParseCombo("F5")
	}
	l.mu.Unlock()
}

// SetRitualHandler registers the callback fired when the PoE2-only Ritual scan hotkey is pressed.
func (l *Listener) SetRitualHandler(fn func()) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.onRitual = fn
	l.mu.Unlock()
}

// UpdateRitual hot-reloads the PoE2-only Ritual FAVOURS scan hotkey.
func (l *Listener) UpdateRitual(comboStr string, enabled bool) {
	if l == nil {
		return
	}
	combo, err := ParseCombo(comboStr)
	l.mu.Lock()
	l.ritualEnabled = enabled
	if err == nil {
		l.ritualCombo = combo
	} else if l.ritualCombo.VK == 0 {
		l.ritualCombo, _ = ParseCombo("F6")
	}
	l.mu.Unlock()
}

// Close unhooks the keyboard listener and stops its dedicated Win32 thread.
func (l *Listener) Close() {
	if l == nil {
		return
	}
	if tid := atomic.LoadUint32(&l.threadID); tid != 0 {
		pPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
	<-l.done
	activeHookMu.Lock()
	if activeHook == l {
		activeHook = nil
	}
	activeHookMu.Unlock()
}

func (l *Listener) run() {
	defer close(l.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	tid, _, _ := pGetCurrentThreadId.Call()
	atomic.StoreUint32(&l.threadID, uint32(tid))

	cb := windows.NewCallback(llKeyboardProc)
	hook, _, err := pSetWindowsHookExW.Call(whKeyboardLL, cb, 0, 0)
	if hook == 0 {
		l.ready <- fmt.Errorf("SetWindowsHookExW: %v", err)
		return
	}
	defer pUnhookWindowsHookEx.Call(hook)
	l.ready <- nil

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

func lParamToKbd(lParam uintptr) *kbdLLHookStruct {
	var ptr unsafe.Pointer
	*(*uintptr)(unsafe.Pointer(&ptr)) = lParam
	return (*kbdLLHookStruct)(ptr)
}

func llKeyboardProc(nCode int32, wParam, lParam uintptr) uintptr {
	if nCode == 0 && (wParam == wmKeyDown || wParam == wmSysKeyDown) {
		kb := lParamToKbd(lParam)
		// Ignore synthetic SendInput events (including our own Ctrl+Alt+C!).
		if kb.Flags&llkhfInjected == 0 {
			activeHookMu.RLock()
			l := activeHook
			activeHookMu.RUnlock()
			if l != nil && l.matches(kb.VKCode) {
				// Debounce key-repeat (350ms) and gate strictly on PoE2 foreground!
				nowNano := time.Now().UnixNano()
				if IsPoE2Foreground() {
					prev := l.lastFireNano.Load()
					if nowNano-prev > int64(350*time.Millisecond) && l.lastFireNano.CompareAndSwap(prev, nowNano) {
						var pt winPoint
						pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
						go l.triggerCapture(int(pt.X), int(pt.Y))
					}
					return 1 // swallow hotkey so PoE2 does not process it
				}
			}
			if l != nil && l.matchesHideout(kb.VKCode) {
				nowNano := time.Now().UnixNano()
				if IsPoE2Foreground() {
					prev := l.lastHideoutNano.Load()
					if nowNano-prev > int64(500*time.Millisecond) && l.lastHideoutNano.CompareAndSwap(prev, nowNano) {
						go l.triggerHideout()
					}
					return 1
				}
			}
			if l != nil && l.matchesRitual(kb.VKCode) {
				nowNano := time.Now().UnixNano()
				if IsPoE2Foreground() {
					prev := l.lastRitualNano.Load()
					if nowNano-prev > int64(400*time.Millisecond) && l.lastRitualNano.CompareAndSwap(prev, nowNano) {
						l.mu.Lock()
						fn := l.onRitual
						l.mu.Unlock()
						if fn != nil {
							go fn()
						}
					}
					return 1
				}
			}
		}
	}
	r, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return r
}

func (l *Listener) matches(vk uint32) bool {
	l.mu.Lock()
	en := l.enabled
	combo := l.combo
	l.mu.Unlock()
	if !en || vk != combo.VK {
		return false
	}
	var curMods uint32
	if isKeyDown(vkControl) {
		curMods |= ModCtrl
	}
	if isKeyDown(vkMenu) {
		curMods |= ModAlt
	}
	if isKeyDown(vkShift) {
		curMods |= ModShift
	}
	return curMods == combo.Mods
}

func (l *Listener) matchesHideout(vk uint32) bool {
	l.mu.Lock()
	en := l.hideoutEnabled
	combo := l.hideoutCombo
	l.mu.Unlock()
	if !en || combo.VK == 0 || vk != combo.VK {
		return false
	}
	var curMods uint32
	if isKeyDown(vkControl) {
		curMods |= ModCtrl
	}
	if isKeyDown(vkMenu) {
		curMods |= ModAlt
	}
	if isKeyDown(vkShift) {
		curMods |= ModShift
	}
	return curMods == combo.Mods
}

func (l *Listener) matchesRitual(vk uint32) bool {
	l.mu.Lock()
	en := l.ritualEnabled
	combo := l.ritualCombo
	l.mu.Unlock()
	if !en || combo.VK == 0 || vk != combo.VK {
		return false
	}
	var curMods uint32
	if isKeyDown(vkControl) {
		curMods |= ModCtrl
	}
	if isKeyDown(vkMenu) {
		curMods |= ModAlt
	}
	if isKeyDown(vkShift) {
		curMods |= ModShift
	}
	return curMods == combo.Mods
}

func (l *Listener) triggerHideout() {
	if !l.sendingHideout.CompareAndSwap(false, true) {
		return
	}
	defer l.sendingHideout.Store(false)

	l.mu.Lock()
	restore := l.restoreClipboard
	l.mu.Unlock()

	sendPoE2ChatCommand("/hideout", restore)
}

func isKeyDown(vk uintptr) bool {
	r, _, _ := pGetAsyncKeyState.Call(vk)
	return (uint16(r) & 0x8000) != 0
}

// IsPoE2Foreground reports whether the currently focused Windows application is
// Path of Exile 2 (Steam or Standalone).
func IsPoE2Foreground() bool {
	hwnd, _, _ := pGetForegroundWindow.Call()
	if hwnd == 0 {
		return false
	}

	// Fast check: PoE1/PoE2 game window class is "POEWindowClass".
	var clsBuf [128]uint16
	if n, _, _ := pGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf))); n > 0 {
		if windows.UTF16ToString(clsBuf[:n]) == "POEWindowClass" {
			return true
		}
	}

	// Process executable name check (handles Steam & Standalone variants).
	var pid uint32
	pGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return false
	}
	hProc, _, _ := pOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if hProc == 0 {
		return false
	}
	defer pCloseHandle.Call(hProc)

	var pathBuf [512]uint16
	size := uint32(len(pathBuf))
	ok, _, _ := pQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&pathBuf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size == 0 {
		return false
	}
	exe := strings.ToLower(filepath.Base(windows.UTF16ToString(pathBuf[:size])))
	return strings.HasPrefix(exe, "pathofexile") && strings.HasSuffix(exe, ".exe")
}

func (l *Listener) triggerCapture(cursorX, cursorY int) {
	if !l.capturing.CompareAndSwap(false, true) {
		return
	}
	defer l.capturing.Store(false)

	l.mu.Lock()
	restore := l.restoreClipboard
	l.mu.Unlock()

	text, ok := capturePoE2ItemClipboard(restore)
	if !ok {
		log.Printf("pricecheck hotkey: no PoE2 item text captured under cursor (%d,%d)", cursorX, cursorY)
		return
	}
	if l.onCapture != nil {
		l.onCapture(text, cursorX, cursorY)
	}
}
