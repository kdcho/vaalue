//go:build windows

package main

import (
	"log"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowTitle           = "Vaalue"
	swHide                = 0
	swShowNormal          = 1
	swShowMinimized       = 2
	swShowMaximized       = 3
	wpfRestoreToMaximized = 0x0002
	monitorDefaultToNull  = 0x00000000
)

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type windowPlacement struct {
	Length         uint32
	Flags          uint32
	ShowCmd        uint32
	MinPosition    winPoint
	MaxPosition    winPoint
	NormalPosition winRect
}

var (
	wsUser32                = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows         = wsUser32.NewProc("EnumWindows")
	procGetWindowThreadPID  = wsUser32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW      = wsUser32.NewProc("GetWindowTextW")
	procGetWindowPlacement  = wsUser32.NewProc("GetWindowPlacement")
	procSetWindowPlacement  = wsUser32.NewProc("SetWindowPlacement")
	procMonitorFromRect     = wsUser32.NewProc("MonitorFromRect")
)

// findOwnWindow locates the top-level HWND belonging to this process whose
// title matches wantTitle, avoiding collisions with unrelated windows.
func findOwnWindow(wantTitle string) uintptr {
	myPID := uint32(os.Getpid())
	var found uintptr
	buf := make([]uint16, 256)

	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var pid uint32
		procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != myPID {
			return 1 // continue
		}
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 && windows.UTF16ToString(buf[:n]) == wantTitle {
			found = hwnd
			return 0 // stop
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

func waitOwnWindow(wantTitle string, maxWait time.Duration) uintptr {
	deadline := time.Now().Add(maxWait)
	for {
		if hwnd := findOwnWindow(wantTitle); hwnd != 0 {
			return hwnd
		}
		if time.Now().After(deadline) {
			return 0
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// isWindowStateOnScreen verifies that the saved rectangle intersects at least
// one currently connected monitor (so unplugging a second screen never strands
// the window off-screen).
func isWindowStateOnScreen(st *windowState) bool {
	if st == nil || !st.valid() {
		return false
	}
	rc := winRect{Left: st.Left, Top: st.Top, Right: st.Right, Bottom: st.Bottom}
	hmon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&rc)), monitorDefaultToNull)
	return hmon != 0
}

// applyWindowPlacementHidden positions and sizes the hidden HWND on its saved
// monitor before Wails reveals it, avoiding any flash on the primary display.
func applyWindowPlacementHidden(st *windowState) bool {
	if !isWindowStateOnScreen(st) {
		return false
	}
	hwnd := waitOwnWindow(windowTitle, 2*time.Second)
	if hwnd == 0 {
		return false
	}
	wp := windowPlacement{
		Length:  uint32(unsafe.Sizeof(windowPlacement{})),
		ShowCmd: swHide,
		NormalPosition: winRect{
			Left:   st.Left,
			Top:    st.Top,
			Right:  st.Right,
			Bottom: st.Bottom,
		},
	}
	r, _, _ := procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
	return r != 0
}

// confirmWindowPlacementAfterShow re-applies the saved normal rect once after
// showing if mixed-DPI scaling across monitors shifted the window size/offset.
func confirmWindowPlacementAfterShow(st *windowState) {
	if st == nil || st.Maximized || !isWindowStateOnScreen(st) {
		return
	}
	hwnd := findOwnWindow(windowTitle)
	if hwnd == 0 {
		return
	}
	var cur windowPlacement
	cur.Length = uint32(unsafe.Sizeof(cur))
	if r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&cur))); r == 0 {
		return
	}
	want := winRect{Left: st.Left, Top: st.Top, Right: st.Right, Bottom: st.Bottom}
	if cur.NormalPosition == want {
		return
	}
	cur.ShowCmd = swShowNormal
	cur.NormalPosition = want
	procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&cur)))
}

// captureAndSaveWindowState snapshots the live window's monitor, position,
// size, and maximized state right before closing.
func captureAndSaveWindowState(path string) {
	hwnd := findOwnWindow(windowTitle)
	if hwnd == 0 {
		return
	}
	var wp windowPlacement
	wp.Length = uint32(unsafe.Sizeof(wp))
	if r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp))); r == 0 {
		return
	}
	maximized := wp.ShowCmd == swShowMaximized ||
		(wp.ShowCmd == swShowMinimized && (wp.Flags&wpfRestoreToMaximized) != 0)

	st := windowState{
		Left:      wp.NormalPosition.Left,
		Top:       wp.NormalPosition.Top,
		Right:     wp.NormalPosition.Right,
		Bottom:    wp.NormalPosition.Bottom,
		Maximized: maximized,
	}
	if err := saveWindowState(path, st); err != nil {
		log.Printf("window state save failed: %v", err)
	}
}
