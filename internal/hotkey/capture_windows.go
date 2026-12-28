//go:build windows

package hotkey

import (
	"time"
	"unsafe"

	"github.com/kdcho/vaalue/internal/itemparse"
	"github.com/atotto/clipboard"
)

const (
	inputKeyboard   = 1
	keyeventfKeyUp  = 0x0002
	vkReturn        = 0x0D
	vkKeyA          = 0x41
	vkKeyC          = 0x43
	vkKeyV          = 0x56
)

// winKeyboardInput matches the 64-bit Windows INPUT struct layout (40 bytes)
// so SendInput succeeds reliably on amd64/arm64 Windows.
type winKeyboardInput struct {
	Type    uint32
	_pad0   uint32
	WVk     uint16
	WScan   uint16
	DwFlags uint32
	Time    uint32
	_pad1   uint32
	Extra   uintptr
	_pad2   [8]byte
}

func sendKeyCombo(ctrl, alt bool, vk uint16) {
	var events []winKeyboardInput
	push := func(k uint16, up bool) {
		var flags uint32
		if up {
			flags = keyeventfKeyUp
		}
		events = append(events, winKeyboardInput{
			Type:    inputKeyboard,
			WVk:     k,
			DwFlags: flags,
		})
	}

	ctrlHeld := isKeyDown(vkControl)
	altHeld := isKeyDown(vkMenu)
	shiftHeld := isKeyDown(vkShift)

	// Temporarily release Shift if user triggered via a Shift combo so PoE2
	// sees pure Ctrl+Alt+C / Ctrl+C.
	if shiftHeld {
		push(vkShift, true)
	}
	if ctrl && !ctrlHeld {
		push(vkControl, false)
	}
	if alt && !altHeld {
		push(vkMenu, false)
	}
	push(vk, false)
	push(vk, true)
	if alt && !altHeld {
		push(vkMenu, true)
	}
	if ctrl && !ctrlHeld {
		push(vkControl, true)
	}

	if len(events) > 0 {
		pSendInput.Call(
			uintptr(len(events)),
			uintptr(unsafe.Pointer(&events[0])),
			unsafe.Sizeof(events[0]),
		)
	}
}

// capturePoE2ItemClipboard sends a single Ctrl+Alt+C (falling back to Ctrl+C)
// to the focused PoE2 window, waits for the Windows clipboard sequence number
// to advance, validates PoE2 item text, and optionally restores the prior clipboard.
func capturePoE2ItemClipboard(restoreClipboard bool) (string, bool) {
	var prevClip string
	if restoreClipboard {
		prevClip, _ = clipboard.ReadAll()
	}

	// Short pause so the triggering key-down settles before copying.
	time.Sleep(25 * time.Millisecond)

	text, ok := tryCopyCombo(true, true, 180*time.Millisecond)
	if !ok {
		text, ok = tryCopyCombo(true, false, 150*time.Millisecond)
	}

	if restoreClipboard && prevClip != "" && (!ok || prevClip != text) {
		// Restore asynchronously after a brief beat so clipboard readers settle.
		go func(old string) {
			time.Sleep(40 * time.Millisecond)
			_ = clipboard.WriteAll(old)
		}(prevClip)
	}
	return text, ok
}

func tryCopyCombo(ctrl, alt bool, timeout time.Duration) (string, bool) {
	seqBefore, _, _ := pGetClipboardSequenceNumber.Call()
	sendKeyCombo(ctrl, alt, vkKeyC)

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		seqNow, _, _ := pGetClipboardSequenceNumber.Call()
		if seqNow != seqBefore {
			// Give clipboard owner a tiny moment to finalize text handle.
			time.Sleep(8 * time.Millisecond)
			txt, err := clipboard.ReadAll()
			if err == nil && itemparse.IsPoE2ItemText(txt) {
				return txt, true
			}
			return "", false
		}
	}
	return "", false
}

func sendRawKey(vk uint16) {
	events := []winKeyboardInput{
		{Type: inputKeyboard, WVk: vk, DwFlags: 0},
		{Type: inputKeyboard, WVk: vk, DwFlags: keyeventfKeyUp},
	}
	pSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
}

func releaseHeldModifiers() {
	var events []winKeyboardInput
	for _, vk := range []uint16{vkControl, vkMenu, vkShift} {
		if isKeyDown(uintptr(vk)) {
			events = append(events, winKeyboardInput{
				Type:    inputKeyboard,
				WVk:     vk,
				DwFlags: keyeventfKeyUp,
			})
		}
	}
	if len(events) > 0 {
		pSendInput.Call(
			uintptr(len(events)),
			uintptr(unsafe.Pointer(&events[0])),
			unsafe.Sizeof(events[0]),
		)
	}
}

// sendPoE2ChatCommand sends Enter -> <cmd via clipboard paste> -> Enter to the
// focused PoE2 window. Using Ctrl+V works reliably across all keyboard layouts
// (QWERTZ/AZERTY/QWERTY) so '/' is never mis-typed as '-' on non-US layouts.
func sendPoE2ChatCommand(cmd string, restoreClipboard bool) {
	var prevClip string
	if restoreClipboard {
		prevClip, _ = clipboard.ReadAll()
	}

	// Wait briefly for the triggering hotkey to settle, and release any held
	// modifiers so Alt+Enter never accidentally toggles PoE2 fullscreen.
	time.Sleep(25 * time.Millisecond)
	releaseHeldModifiers()

	if err := clipboard.WriteAll(cmd); err != nil {
		return
	}
	time.Sleep(15 * time.Millisecond)

	// Open PoE2 chat box.
	sendRawKey(vkReturn)
	time.Sleep(30 * time.Millisecond)

	// Clear any leftover chat input, paste command, and submit.
	sendKeyCombo(true, false, vkKeyA)
	time.Sleep(15 * time.Millisecond)
	sendKeyCombo(true, false, vkKeyV)
	time.Sleep(25 * time.Millisecond)
	sendRawKey(vkReturn)

	if restoreClipboard && prevClip != "" && prevClip != cmd {
		go func(old string) {
			time.Sleep(90 * time.Millisecond)
			_ = clipboard.WriteAll(old)
		}(prevClip)
	}
}
