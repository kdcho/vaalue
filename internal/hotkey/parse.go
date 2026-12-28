// Package hotkey listens for a configurable global hotkey strictly when Path of
// Exile 2 is the foreground window and safely captures hovered item text via
// Ctrl+Alt+C (with Ctrl+C fallback).
package hotkey

import (
	"fmt"
	"strconv"
	"strings"
)

// Modifier bitmask constants.
const (
	ModCtrl  uint32 = 1 << 0
	ModAlt   uint32 = 1 << 1
	ModShift uint32 = 1 << 2
)

// Combo is a parsed keyboard shortcut (e.g. Ctrl+D -> ModCtrl, 'D').
type Combo struct {
	Raw  string
	Mods uint32
	VK   uint32
}

// ParseCombo parses a human-readable hotkey string such as "Ctrl+D",
// "Alt+D", "Ctrl+Shift+C", or "F4" into Windows virtual-key + modifier flags.
func ParseCombo(raw string) (Combo, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Combo{}, fmt.Errorf("empty hotkey")
	}
	parts := strings.Split(s, "+")
	var mods uint32
	var vk uint32
	for _, p := range parts {
		tok := strings.ToUpper(strings.TrimSpace(p))
		if tok == "" {
			continue
		}
		switch tok {
		case "CTRL", "CONTROL":
			mods |= ModCtrl
		case "ALT", "MENU":
			mods |= ModAlt
		case "SHIFT":
			mods |= ModShift
		default:
			if vk != 0 {
				return Combo{}, fmt.Errorf("hotkey %q has multiple primary keys", raw)
			}
			code, ok := parseVirtualKey(tok)
			if !ok {
				return Combo{}, fmt.Errorf("unsupported hotkey token %q in %q", p, raw)
			}
			vk = code
		}
	}
	if vk == 0 {
		return Combo{}, fmt.Errorf("hotkey %q missing a primary key", raw)
	}
	return Combo{Raw: s, Mods: mods, VK: vk}, nil
}

func parseVirtualKey(tok string) (uint32, bool) {
	if len(tok) == 1 {
		ch := tok[0]
		if ch >= 'A' && ch <= 'Z' {
			return uint32(ch), true
		}
		if ch >= '0' && ch <= '9' {
			return uint32(ch), true
		}
	}
	if strings.HasPrefix(tok, "F") && len(tok) >= 2 {
		if n, err := strconv.Atoi(tok[1:]); err == nil && n >= 1 && n <= 24 {
			return uint32(0x70 + (n - 1)), true // VK_F1..VK_F24
		}
	}
	switch tok {
	case "SPACE":
		return 0x20, true
	case "TAB":
		return 0x09, true
	case "INSERT", "INS":
		return 0x2D, true
	case "HOME":
		return 0x24, true
	case "END":
		return 0x23, true
	case "PGUP", "PAGEUP":
		return 0x21, true
	case "PGDN", "PAGEDOWN":
		return 0x22, true
	}
	return 0, false
}
