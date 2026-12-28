package main

import (
	"path/filepath"
	"testing"
)

func TestWindowStateSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "window_state.json")

	// Multi-monitor coordinates can be negative (e.g., monitor positioned left of primary).
	want := windowState{
		Left:      -1600,
		Top:       80,
		Right:     -360,
		Bottom:    900,
		Maximized: true,
	}
	if err := saveWindowState(p, want); err != nil {
		t.Fatalf("saveWindowState: %v", err)
	}

	got, ok := loadWindowState(p)
	if !ok || got == nil {
		t.Fatal("loadWindowState returned ok=false")
	}
	if *got != want {
		t.Fatalf("loaded = %+v, want %+v", *got, want)
	}

	// Reject degenerate bounds.
	if err := saveWindowState(p, windowState{Left: 0, Top: 0, Right: 100, Bottom: 100}); err == nil {
		t.Fatal("expected error saving tiny bounds")
	}
}
