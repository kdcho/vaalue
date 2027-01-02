package gui

import (
	"io/fs"
	"testing"

	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/modules"
)

func TestModuleTogglingAndLazyGating(t *testing.T) {
	app, cfgPath := newSetupApp(t, "")

	var lastRitualOn *bool
	app.AttachRitualHooks(
		nil, nil, nil,
		func(cfg *config.Config, _ string) {
			v := cfg.IsRitualEnabled(modules.DefaultOptionalEnabled())
			lastRitualOn = &v
		},
		nil,
	)

	snap := app.GetState()
	if snap.BuildFlavor != modules.BuildFlavor() {
		t.Fatalf("BuildFlavor = %q, want %q", snap.BuildFlavor, modules.BuildFlavor())
	}
	if len(snap.Modules) != 3 {
		t.Fatalf("expected 3 modules in snapshot, got %d", len(snap.Modules))
	}

	// Core module cannot be disabled.
	if _, err := app.SetModuleEnabled(modules.IDPriceCheck, false); err == nil {
		t.Fatal("expected error when disabling core pricecheck module")
	}

	// Disable market module -> persists and blocks GetMarket.
	snap, err := app.SetModuleEnabled(modules.IDMarket, false)
	if err != nil {
		t.Fatalf("SetModuleEnabled(market, false): %v", err)
	}
	if app.IsModuleEnabled(modules.IDMarket) {
		t.Fatal("market module should be disabled")
	}
	if _, err := app.GetMarket(false); err == nil {
		t.Fatal("expected GetMarket to error when market module is disabled")
	}

	// Disable ritual module -> persists and notifies ritualReload hook.
	snap, err = app.SetModuleEnabled(modules.IDRitual, false)
	if err != nil {
		t.Fatalf("SetModuleEnabled(ritual, false): %v", err)
	}
	if app.IsModuleEnabled(modules.IDRitual) {
		t.Fatal("ritual module should be disabled")
	}
	if lastRitualOn == nil || *lastRitualOn {
		t.Fatalf("expected ritualReload hook with enabled=false, got %v", lastRitualOn)
	}

	// Re-enable ritual module -> notifies ritualReload hook with enabled=true.
	snap, err = app.SetModuleEnabled(modules.IDRitual, true)
	if err != nil {
		t.Fatalf("SetModuleEnabled(ritual, true): %v", err)
	}
	if !app.IsModuleEnabled(modules.IDRitual) {
		t.Fatal("ritual module should be enabled")
	}
	if lastRitualOn == nil || !*lastRitualOn {
		t.Fatalf("expected ritualReload hook with enabled=true, got %v", lastRitualOn)
	}

	// Verify persisted config on disk.
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if reloaded.IsMarketEnabled(true) {
		t.Fatal("expected market=false persisted in config.toml")
	}
	if !reloaded.IsRitualEnabled(false) {
		t.Fatal("expected ritual=true persisted in config.toml")
	}
	_ = snap
}

func TestAssetsSeparation(t *testing.T) {
	assets, err := Assets()
	if err != nil {
		t.Fatalf("Assets(): %v", err)
	}
	if _, err := fs.Stat(assets, "index.html"); err != nil {
		t.Fatalf("expected index.html in Assets(): %v", err)
	}
}
