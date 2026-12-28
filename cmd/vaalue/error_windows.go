//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func showStartupError(msg string) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	msgBox := user32.NewProc("MessageBoxW")
	titlePtr, _ := windows.UTF16PtrFromString("Vaalue")
	msgPtr, _ := windows.UTF16PtrFromString(msg)
	const mbIconError = 0x00000010
	_, _, _ = msgBox.Call(0, uintptr(unsafe.Pointer(msgPtr)), uintptr(unsafe.Pointer(titlePtr)), mbIconError)
}
