package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kdcho/vaalue/internal/config"
)

func newSetupApp(t *testing.T, extra string) (*App, string) {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := `user_agent = "Mozilla/5.0 Firefox/163.0"
` + extra
	if err := os.WriteFile(cfgPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(cfgPath)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	app.Startup(nil)
	t.Cleanup(func() { app.Shutdown(nil) })
	return app, cfgPath
}

func validSetup() SetupDTO {
	return SetupDTO{
		PriceCheckEnabled: true, PriceCheckHotkey: "Ctrl+E",
		RitualEnabled: false, RitualHotkey: "F7",
		HideoutEnabled: true, HideoutHotkey: "Alt+H",
		OverlayEnabled: false, DefaultStatus: "any",
	}
}

func TestSetupNotShownForExistingConfig(t *testing.T) {
	app, _ := newSetupApp(t, "")
	if app.GetState().SetupNeeded {
		t.Fatal("a config without setup_done must not start the wizard")
	}
}

func TestFinishSetup(t *testing.T) {
	app, cfgPath := newSetupApp(t, "setup_done = false\n")
	if !app.GetState().SetupNeeded {
		t.Fatal("setup_done = false must start the wizard")
	}

	// Picking a theme inside the wizard saves the config but must not end setup.
	snap, err := app.SetTheme("light")
	if err != nil {
		t.Fatal(err)
	}
	if !snap.SetupNeeded {
		t.Fatal("SetTheme ended setup")
	}
	if snap, err = app.SaveSettings(snap.Settings); err != nil || !snap.SetupNeeded {
		t.Fatalf("SaveSettings ended setup: needed=%v err=%v", snap.SetupNeeded, err)
	}

	snap, err = app.FinishSetup(validSetup())
	if err != nil {
		t.Fatalf("FinishSetup: %v", err)
	}
	s := snap.Settings
	if snap.SetupNeeded || s.PriceCheck.Hotkey != "Ctrl+E" || s.PriceCheck.OverlayEnabled ||
		s.PriceCheck.DefaultStatus != "any" || s.Ritual.Enabled || s.Ritual.Hotkey != "F7" ||
		!s.HideoutHotkeyEnabled || s.HideoutHotkey != "Alt+H" || s.Theme != "light" {
		t.Fatalf("unexpected state after setup: needed=%v settings=%+v", snap.SetupNeeded, s)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil || cfg.NeedsSetup() {
		t.Fatalf("setup_done not persisted: err=%v", err)
	}
}

func TestSkipSetupKeepsSettings(t *testing.T) {
	app, _ := newSetupApp(t, "setup_done = false\nhideout_hotkey = \"F8\"\n")
	snap, err := app.SkipSetup()
	if err != nil {
		t.Fatal(err)
	}
	if snap.SetupNeeded || snap.Settings.HideoutHotkey != "F8" || snap.Settings.PriceCheck.Hotkey != "Ctrl+D" {
		t.Fatalf("unexpected state after skip: %+v", snap.Settings)
	}
}

func TestCheckSetupHotkeys(t *testing.T) {
	app, _ := newSetupApp(t, "setup_done = false\n")
	for name, tc := range map[string]struct {
		edit func(*SetupDTO)
		ok   bool
	}{
		"valid":               {func(*SetupDTO) {}, true},
		"duplicate":           {func(s *SetupDTO) { s.HideoutHotkey = "control + e" }, false},
		"duplicate but off":   {func(s *SetupDTO) { s.RitualHotkey = "Ctrl+E" }, true},
		"bare letter":         {func(s *SetupDTO) { s.HideoutHotkey = "H" }, false},
		"shift letter":        {func(s *SetupDTO) { s.HideoutHotkey = "Shift+H" }, false},
		"bare function key":   {func(s *SetupDTO) { s.HideoutHotkey = "F5" }, true},
		"no primary key":      {func(s *SetupDTO) { s.PriceCheckHotkey = "Ctrl+" }, false},
		"unsupported key":     {func(s *SetupDTO) { s.PriceCheckHotkey = "Ctrl+Enter" }, false},
		"unsupported but off": {func(s *SetupDTO) { s.RitualHotkey = "Enter" }, true},
	} {
		in := validSetup()
		tc.edit(&in)
		if err := app.CheckSetupHotkeys(in); (err == nil) != tc.ok {
			t.Errorf("%s: err=%v, want ok=%v", name, err, tc.ok)
		}
	}

	in := validSetup()
	in.HideoutHotkey = in.PriceCheckHotkey
	if snap, err := app.FinishSetup(in); err == nil || !snap.SetupNeeded {
		t.Fatalf("FinishSetup accepted duplicate hotkeys: needed=%v err=%v", snap.SetupNeeded, err)
	}
}
