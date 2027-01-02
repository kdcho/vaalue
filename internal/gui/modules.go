package gui

import (
	"fmt"
	"strings"

	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/modules"
)

// IsModuleEnabled reports whether the given module ID is currently active.
func (a *App) IsModuleEnabled(id string) bool {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	def := modules.DefaultOptionalEnabled()
	switch strings.ToLower(strings.TrimSpace(id)) {
	case modules.IDPriceCheck:
		return true
	case modules.IDMarket:
		return cfg.IsMarketEnabled(def)
	case modules.IDRitual:
		return cfg.IsRitualEnabled(def)
	default:
		return false
	}
}

// GetModules returns the catalog of core and optional feature modules with
// their current enabled state.
func (a *App) GetModules() []modules.ModuleInfo {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	return modules.Catalog(cfg)
}

// SetModuleEnabled enables or disables an optional module (market or ritual),
// persists the choice to config.toml, and lazily starts or stops its services.
func (a *App) SetModuleEnabled(id string, enabled bool) (StateSnapshot, error) {
	norm := strings.ToLower(strings.TrimSpace(id))
	if !modules.IsOptionalID(norm) {
		return a.GetState(), fmt.Errorf("module %q cannot be toggled", id)
	}
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		return a.GetState(), err
	}
	val := enabled
	label := norm
	switch norm {
	case modules.IDMarket:
		cfg.Modules.Market = &val
		label = "Market Discovery"
	case modules.IDRitual:
		cfg.Modules.Ritual = &val
		cfg.Ritual.Enabled = &val
		label = "Ritual Favours Overlay"
	}
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return a.GetState(), err
	}
	verb := "Disabled"
	if enabled {
		verb = "Enabled"
	}
	return a.reloadLockedAndEmit(fmt.Sprintf("✓ %s %s module", verb, label))
}
