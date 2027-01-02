// Package modules defines Vaalue's feature module registry and build-flavor
// defaults. Core features (Price Checker, Settings, Appearance, Quick /hideout)
// are always active; optional modules (Market Discovery, Ritual Favours
// Overlay) can be opted in or out at first start, from the menu bar, or in
// Settings, and only allocate background resources when enabled.
package modules

// Module IDs used in config.toml ([modules]) and the UI.
const (
	IDPriceCheck = "pricecheck"
	IDMarket     = "market"
	IDRitual     = "ritual"
)

// Build flavors exposed to the frontend and Settings.
const (
	FlavorAllInOne = "all-in-one"
	FlavorCore     = "core"
)

// ModuleInfo describes a feature module and its current runtime state.
type ModuleInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	ResourceNote string `json:"resourceNote"`
	Core         bool   `json:"core"`
	Enabled      bool   `json:"enabled"`
	TabID        string `json:"tabId,omitempty"`
	SettingsSec  string `json:"settingsSec,omitempty"`
}

// StateProvider resolves whether an optional module is enabled in config.
type StateProvider interface {
	IsMarketEnabled(defaultOn bool) bool
	IsRitualEnabled(defaultOn bool) bool
}

// DefaultOptionalEnabled reports whether optional modules default to enabled
// when omitted from config.toml (true in all-in-one builds, false in core-only builds).
func DefaultOptionalEnabled() bool { return defaultOptionalEnabled }

// BuildFlavor returns "all-in-one" or "core" depending on build tags.
func BuildFlavor() string { return buildFlavor }

// IsOptionalID reports whether id is a user-toggleable optional module.
func IsOptionalID(id string) bool {
	return id == IDMarket || id == IDRitual
}

// Catalog returns the ordered list of modules with their current enabled state.
func Catalog(cfg StateProvider) []ModuleInfo {
	def := DefaultOptionalEnabled()
	marketOn := def
	ritualOn := def
	if cfg != nil {
		marketOn = cfg.IsMarketEnabled(def)
		ritualOn = cfg.IsRitualEnabled(def)
	}
	return []ModuleInfo{
		{
			ID:           IDPriceCheck,
			Name:         "Price Checker",
			Description:  "In-game item valuation overlay, affix filter workbench, and session loot history.",
			ResourceNote: "Core module — always active",
			Core:         true,
			Enabled:      true,
			TabID:        "pricecheck",
			SettingsSec:  "pricecheck",
		},
		{
			ID:           IDMarket,
			Name:         "Market Discovery",
			Description:  "Browse PoE2 Uniques prices, roll ranges, and curated crafting & magic base presets.",
			ResourceNote: "Fetches poe2scout.com snapshots only when enabled and opened",
			Core:         false,
			Enabled:      marketOn,
			TabID:        "market",
		},
		{
			ID:           IDRitual,
			Name:         "Ritual Favours Overlay",
			Description:  "Screen-capture price overlay for the in-game Ritual FAVOURS window (Currency, Omens, Uniques).",
			ResourceNote: "Runs overlay service, hotkey, and icon/price downloads only when enabled",
			Core:         false,
			Enabled:      ritualOn,
			SettingsSec:  "ritual",
		},
	}
}
