package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ResolveEditor picks the executable used to open config.toml.
// If override is set, it is returned directly. Otherwise on Windows it prefers
// Notepad++ (PATH, Program Files, Program Files (x86)), falling back to
// notepad.exe.
func ResolveEditor(override string) (bin, label string) {
	if ov := strings.TrimSpace(override); ov != "" {
		return ov, filepath.Base(ov)
	}
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("notepad++.exe"); err == nil {
			return p, "Notepad++"
		}
		for _, candidate := range []string{
			`C:\Program Files\Notepad++\notepad++.exe`,
			`C:\Program Files (x86)\Notepad++\notepad++.exe`,
		} {
			if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
				return candidate, "Notepad++"
			}
		}
		return "notepad.exe", "Notepad"
	}
	if ed := os.Getenv("EDITOR"); ed != "" {
		return ed, filepath.Base(ed)
	}
	return "xdg-open", "default editor"
}

// OpenInEditor launches the resolved editor non-blockingly on filePath and
// returns the friendly editor name for status display.
func OpenInEditor(override, filePath string) (string, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	bin, label := ResolveEditor(override)
	cmd := exec.Command(bin, absPath)
	if err := cmd.Start(); err != nil {
		return label, fmt.Errorf("launching %s: %w", label, err)
	}
	// Detach cleanly so the editor outlives the launcher goroutine.
	go func() { _ = cmd.Wait() }()
	return label, nil
}
