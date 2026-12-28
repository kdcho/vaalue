//go:build windows

package sysutil

import (
	"log"

	"golang.org/x/sys/windows"
)

// SetHighPriority raises the process priority class to HIGH_PRIORITY_CLASS so
// PoE2's 100% CPU spikes during zone loads or heavy combat never starve Go's
// WebSocket/HTTP snipe goroutines.
func SetHighPriority() {
	h := windows.CurrentProcess()
	if err := windows.SetPriorityClass(h, windows.HIGH_PRIORITY_CLASS); err != nil {
		log.Printf("sysutil: failed to set HIGH_PRIORITY_CLASS: %v", err)
	}
}
