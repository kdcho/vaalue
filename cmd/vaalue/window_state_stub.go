//go:build !windows

package main

func isWindowStateOnScreen(st *windowState) bool     { return false }
func applyWindowPlacementHidden(st *windowState) bool { return false }
func confirmWindowPlacementAfterShow(st *windowState) {}
func captureAndSaveWindowState(path string)           {}
