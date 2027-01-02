package modules

import (
	"testing"

	"github.com/kdcho/vaalue/internal/config"
)

func TestCatalogDefaultsAndOverrides(t *testing.T) {
	cfg := &config.Config{}
	mods := Catalog(cfg)
	if len(mods) != 3 {
		t.Fatalf("expected 3 modules, got %d", len(mods))
	}
	if mods[0].ID != IDPriceCheck || !mods[0].Core || !mods[0].Enabled {
		t.Fatalf("pricecheck must always be core & enabled: %+v", mods[0])
	}
	def := DefaultOptionalEnabled()
	if mods[1].ID != IDMarket || mods[1].Enabled != def {
		t.Fatalf("market default mismatch: got %v want %v", mods[1].Enabled, def)
	}
	if mods[2].ID != IDRitual || mods[2].Enabled != def {
		t.Fatalf("ritual default mismatch: got %v want %v", mods[2].Enabled, def)
	}

	// Explicit overrides beat flavor defaults.
	off := false
	on := true
	cfg.Modules.Market = &off
	cfg.Modules.Ritual = &on
	mods = Catalog(cfg)
	if mods[1].Enabled {
		t.Fatal("expected market disabled by explicit override")
	}
	if !mods[2].Enabled {
		t.Fatal("expected ritual enabled by explicit override")
	}
}

func TestRitualLegacyFallback(t *testing.T) {
	off := false
	cfg := &config.Config{Ritual: config.Ritual{Enabled: &off}}
	if cfg.IsRitualEnabled(true) {
		t.Fatal("expected legacy [ritual].enabled=false to disable ritual when [modules].ritual is nil")
	}
	on := true
	cfg.Modules.Ritual = &on
	if !cfg.IsRitualEnabled(false) {
		t.Fatal("expected explicit [modules].ritual=true to override legacy [ritual].enabled")
	}
}
