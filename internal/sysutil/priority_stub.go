//go:build !windows

package sysutil

// SetHighPriority is a no-op on non-Windows platforms.
func SetHighPriority() {}
