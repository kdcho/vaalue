package gui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kdcho/vaalue/internal/config"
)

const maxLogTailBytes = 256 * 1024 // cap disk reads so huge logs stay instant

// GetLogs returns the last N lines from the local vaalue.log.
func (a *App) GetLogs(lines int) (string, error) {
	if lines <= 0 {
		lines = 250
	}
	if lines > 1000 {
		lines = 1000
	}
	return tailFileLines(a.localLogPath(), lines)
}

// OpenLogFile opens the local vaalue.log in the configured editor.
func (a *App) OpenLogFile() (string, error) {
	a.mu.Lock()
	editor := ""
	if a.cfg != nil {
		editor = a.cfg.Editor
	}
	a.mu.Unlock()

	logPath := a.localLogPath()
	if _, err := os.Stat(logPath); err != nil {
		return "", fmt.Errorf("log file not found at %s", logPath)
	}
	label, err := config.OpenInEditor(editor, logPath)
	if err != nil {
		a.setStatus("✗ " + err.Error())
		return "", err
	}
	msg := fmt.Sprintf("✓ Opened %s in %s", filepath.Base(logPath), label)
	a.setStatus(msg)
	return msg, nil
}

func (a *App) localLogPath() string {
	return filepath.Join(filepath.Dir(a.cfgPath), "vaalue.log")
}

func tailFileLines(path string, maxLines int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "(no log entries yet)", nil
		}
		return "", err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := fi.Size()
	if size == 0 {
		return "(log is empty)", nil
	}

	offset := int64(0)
	truncated := false
	if size > maxLogTailBytes {
		offset = size - maxLogTailBytes
		truncated = true
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if truncated {
		if nl := strings.IndexByte(text, '\n'); nl >= 0 {
			text = text[nl+1:]
		}
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return "(log is empty)", nil
	}
	all := strings.Split(text, "\n")
	if maxLines > 0 && len(all) > maxLines {
		all = all[len(all)-maxLines:]
	}
	return strings.Join(all, "\n"), nil
}
