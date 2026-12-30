package gui

import (
	"path/filepath"
	"testing"

	"github.com/kdcho/vaalue/internal/config"
)

func TestCoreAppZeroConfigThemeAndSettings(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")

	// Launching with no config.toml auto-creates a clean default config.
	app, err := NewApp(cfgPath)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	app.Startup(nil)
	t.Cleanup(func() { app.Shutdown(nil) })

	snap := app.GetState()
	if snap.Settings.Theme != "dark" || snap.Settings.UIStyle != "vaal" || snap.Settings.UIGlassBackdrop != "acrylic" || snap.Settings.OverlayKeepDark {
		t.Fatalf("unexpected default theme settings: %+v", snap.Settings)
	}
	if snap.TradeSignedIn {
		t.Fatalf("expected Public Guest Mode by default")
	}

	snap, err = app.SetTheme("light")
	if err != nil {
		t.Fatalf("SetTheme(light): %v", err)
	}
	if snap.Settings.Theme != "light" {
		t.Fatalf("expected light theme in snapshot, got %q", snap.Settings.Theme)
	}
	reloaded, err := config.Load(cfgPath)
	if err != nil || reloaded.EffectiveTheme() != "light" {
		t.Fatalf("expected theme=light persisted, got err=%v theme=%q", err, reloaded.Theme)
	}

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"glass", "apple"},
		{"apple", "apple"},
		{"clean", "clean"},
		{"poe2", "poe2"},
		{"vaal", "vaal"},
		{"unknown", "vaal"},
	} {
		snap, err = app.SetUIStyle(tc.in)
		if err != nil {
			t.Fatalf("SetUIStyle(%s): %v", tc.in, err)
		}
		if snap.Settings.UIStyle != tc.want {
			t.Fatalf("expected %s uiStyle in snapshot for %q, got %q", tc.want, tc.in, snap.Settings.UIStyle)
		}
		reloaded, err = config.Load(cfgPath)
		if err != nil || reloaded.EffectiveUIStyle() != tc.want {
			t.Fatalf("expected ui_style=%s persisted for %q, got err=%v style=%q", tc.want, tc.in, err, reloaded.UIStyle)
		}
	}

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"studio", "studio"},
		{"acrylic", "acrylic"},
		{"invalid", "acrylic"},
	} {
		snap, err = app.SetUIGlassBackdrop(tc.in)
		if err != nil {
			t.Fatalf("SetUIGlassBackdrop(%s): %v", tc.in, err)
		}
		if snap.Settings.UIGlassBackdrop != tc.want {
			t.Fatalf("expected %s uiGlassBackdrop in snapshot for %q, got %q", tc.want, tc.in, snap.Settings.UIGlassBackdrop)
		}
		reloaded, err = config.Load(cfgPath)
		if err != nil || reloaded.EffectiveUIGlassBackdrop() != tc.want {
			t.Fatalf("expected ui_glass_backdrop=%s persisted for %q, got err=%v val=%q", tc.want, tc.in, err, reloaded.UIGlassBackdrop)
		}
	}

	s := snap.Settings
	s.OverlayKeepDark = true
	s.FontScale = 115
	s.UIStyle = "poe2"
	s.UIGlassBackdrop = "studio"
	snap, err = app.SaveSettings(s)
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if !snap.Settings.OverlayKeepDark || snap.Settings.FontScale != 115 || snap.Settings.UIStyle != "poe2" || snap.Settings.UIGlassBackdrop != "studio" {
		t.Fatalf("settings mismatch after save: %+v", snap.Settings)
	}
}
