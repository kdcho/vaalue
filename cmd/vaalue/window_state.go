package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// windowState persists the top-level window's normal (restored) rectangle in
// workspace coordinates plus whether it was maximized, so multi-monitor
// placement and size survive restarts.
type windowState struct {
	Left      int32 `json:"left"`
	Top       int32 `json:"top"`
	Right     int32 `json:"right"`
	Bottom    int32 `json:"bottom"`
	Maximized bool  `json:"maximized"`
}

func (s windowState) valid() bool {
	return (s.Right - s.Left) >= 300 && (s.Bottom - s.Top) >= 200
}

func loadWindowState(path string) (*windowState, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var st windowState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, false
	}
	if !st.valid() {
		return nil, false
	}
	return &st, true
}

func saveWindowState(path string, st windowState) error {
	if !st.valid() {
		return fmt.Errorf("refusing to save invalid window bounds: %+v", st)
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(path, data, 0600)
	}
	return nil
}
