//go:build windows

package main

import (
	"testing"
	"unsafe"
)

func TestWindowPlacementStructSize(t *testing.T) {
	// Win32 WINDOWPLACEMENT is always 44 bytes (3 uint32 + 2 POINT + 1 RECT).
	if sz := unsafe.Sizeof(windowPlacement{}); sz != 44 {
		t.Fatalf("sizeof(windowPlacement) = %d, want 44", sz)
	}
}
