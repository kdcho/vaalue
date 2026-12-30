package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateDefault(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")

	cfg, err := LoadOrCreate(p)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if cfg.EffectiveTheme() != "dark" || cfg.EffectiveFontScale() != 100 {
		t.Fatalf("unexpected defaults: theme=%q scale=%d", cfg.EffectiveTheme(), cfg.EffectiveFontScale())
	}
	if cfg.PriceCheck.EffectiveHotkey() != "Ctrl+D" || cfg.Ritual.EffectiveHotkey() != "F6" {
		t.Fatalf("unexpected hotkey defaults: pc=%q ritual=%q", cfg.PriceCheck.EffectiveHotkey(), cfg.Ritual.EffectiveHotkey())
	}
	if !cfg.NeedsSetup() {
		t.Fatal("a new config must start the setup wizard")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("expected default config.toml on disk: %v", err)
	}
}

func TestResolveEditorOverride(t *testing.T) {
	bin, label := ResolveEditor(`C:\Tools\code.exe`)
	if bin != `C:\Tools\code.exe` || label != "code.exe" {
		t.Fatalf("ResolveEditor override = (%q, %q)", bin, label)
	}
	bin, label = ResolveEditor("")
	if bin == "" || label == "" {
		t.Fatalf("ResolveEditor default returned empty: (%q, %q)", bin, label)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	en := false
	orig := &Config{
		Editor:               `C:\Program Files\Notepad++\notepad++.exe`,
		FontScale:            115,
		Theme:                "light",
		OverlayKeepDark:      true,
		HideoutHotkeyEnabled: &en,
		HideoutHotkey:        "F7",
	}

	if err := Save(p, orig); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.FontScale != 115 || got.EffectiveTheme() != "light" || !got.OverlayKeepDark {
		t.Fatalf("round-trip mismatch: %+v", got)
	}
	if got.IsHideoutHotkeyEnabled() || got.EffectiveHideoutHotkey() != "F7" {
		t.Fatalf("hideout hotkey mismatch: %+v", got)
	}
}
