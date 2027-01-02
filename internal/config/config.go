// Package config loads and validates the Vaalue TOML configuration.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the top-level TOML schema.
type Config struct {
	// Editor optionally overrides the program launched by the `E` hotkey to edit
	// config.toml. Empty defaults to Notepad++ (falling back to the OS default
	// editor / Notepad if Notepad++ isn't installed).
	Editor string `toml:"editor"`
	// FontScale sets the UI text scale percentage (85–150, default 100) for both
	// the main desktop window and the interactive Price Checker overlay.
	FontScale int `toml:"font_scale,omitempty"`
	// Theme selects the UI color mode: "dark" (default) or "light".
	Theme string `toml:"theme,omitempty"`
	// UIStyle selects the visual theme style: "vaal" (default, heart-logo
	// palette), "poe2" (Obsidian + Filigree), "apple" (Glass), or "clean" (Quiet).
	UIStyle string `toml:"ui_style,omitempty"`
	// UIGlassBackdrop selects the Glass backdrop source: "acrylic" (Windows, default,
	// native Windows 11 Acrylic translucency) or "studio" (Apple, built-in soft wash).
	UIGlassBackdrop string `toml:"ui_glass_backdrop,omitempty"`
	// OverlayKeepDark keeps the in-game Price Checker overlay in dark theme even
	// when the main desktop app uses the light theme.
	OverlayKeepDark bool `toml:"overlay_keep_dark,omitempty"`
	// ShowLogButton toggles visibility of the Log viewer button in the footer
	// status bar (hidden by default; enable in Settings when needed).
	ShowLogButton bool `toml:"show_log_button,omitempty"`
	// HideoutHotkeyEnabled enables the in-game PoE2-only quick /hideout macro
	// (defaults to true when omitted).
	HideoutHotkeyEnabled *bool `toml:"hideout_hotkey_enabled,omitempty"`
	// HideoutHotkey is the keybind that sends Enter -> "/hideout" -> Enter when
	// Path of Exile 2 is focused (defaults to "F5").
	HideoutHotkey string `toml:"hideout_hotkey,omitempty"`
	// SetupDone is false until the first-start setup wizard is finished or skipped.
	// Omitted (nil) means done, so configs from before the wizard don't start it.
	SetupDone  *bool      `toml:"setup_done,omitempty"`
	Modules    Modules    `toml:"modules"`
	PriceCheck PriceCheck `toml:"pricecheck"`
	Ritual     Ritual     `toml:"ritual"`
}

// Modules controls which optional feature modules are active. When a field is
// omitted (nil), the active build flavor's default applies (enabled in
// all-in-one builds, disabled in core-only builds).
type Modules struct {
	Market *bool `toml:"market,omitempty"`
	Ritual *bool `toml:"ritual,omitempty"`
}

// IsMarketEnabled reports whether the Market Discovery module is active.
func (c *Config) IsMarketEnabled(defaultOn bool) bool {
	if c == nil || c.Modules.Market == nil {
		return defaultOn
	}
	return *c.Modules.Market
}

// IsRitualEnabled reports whether the Ritual Favours Overlay module is active.
// Falls back to legacy [ritual].enabled when [modules].ritual is omitted.
func (c *Config) IsRitualEnabled(defaultOn bool) bool {
	if c == nil {
		return defaultOn
	}
	if c.Modules.Ritual != nil {
		return *c.Modules.Ritual
	}
	if c.Ritual.Enabled != nil {
		return *c.Ritual.Enabled
	}
	return defaultOn
}

// NeedsSetup reports whether the first-start setup wizard should open.
func (c *Config) NeedsSetup() bool {
	return c != nil && c.SetupDone != nil && !*c.SetupDone
}

// IsHideoutHotkeyEnabled reports whether the in-game /hideout hotkey is enabled (default true).
func (c *Config) IsHideoutHotkeyEnabled() bool {
	return c == nil || c.HideoutHotkeyEnabled == nil || *c.HideoutHotkeyEnabled
}

// EffectiveHideoutHotkey returns the configured /hideout hotkey (default "F5").
func (c *Config) EffectiveHideoutHotkey() string {
	if c != nil && strings.TrimSpace(c.HideoutHotkey) != "" {
		return strings.TrimSpace(c.HideoutHotkey)
	}
	return "F5"
}

// EffectiveTheme returns "light" or "dark" (default "dark").
func (c *Config) EffectiveTheme() string {
	if c != nil && strings.EqualFold(strings.TrimSpace(c.Theme), "light") {
		return "light"
	}
	return "dark"
}

// NormalizeUIStyle canonicalizes a UI style name ("vaal", "poe2", "apple", or "clean").
// Unknown or empty values give the default, "vaal". Legacy "glass" values map cleanly to "apple".
func NormalizeUIStyle(style string) string {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "apple", "glass":
		return "apple"
	case "clean":
		return "clean"
	case "poe2":
		return "poe2"
	default:
		return "vaal"
	}
}

// EffectiveUIStyle returns "vaal", "poe2", "apple", or "clean" (default "vaal").
func (c *Config) EffectiveUIStyle() string {
	if c == nil {
		return "vaal"
	}
	return NormalizeUIStyle(c.UIStyle)
}

// NormalizeUIGlassBackdrop canonicalizes the Glass backdrop mode ("acrylic" or "studio").
func NormalizeUIGlassBackdrop(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "studio":
		return "studio"
	default:
		return "acrylic"
	}
}

// EffectiveUIGlassBackdrop returns "acrylic" (default) or "studio".
func (c *Config) EffectiveUIGlassBackdrop() string {
	if c == nil {
		return "acrylic"
	}
	return NormalizeUIGlassBackdrop(c.UIGlassBackdrop)
}

// EffectiveFontScale returns the UI font scale percentage (clamped 85..150, default 100).
func (c *Config) EffectiveFontScale() int {
	if c == nil || c.FontScale <= 0 {
		return 100
	}
	if c.FontScale < 85 {
		return 85
	}
	if c.FontScale > 150 {
		return 150
	}
	return c.FontScale
}

// PriceCheck configures the integrated PoE2 Price Checker and interactive overlay.
type PriceCheck struct {
	Enabled          *bool  `toml:"enabled"`
	OverlayEnabled   *bool  `toml:"overlay_enabled"`
	Hotkey           string `toml:"hotkey"`
	AutoSearch       *bool  `toml:"auto_search"`
	DebounceMs       int    `toml:"debounce_ms"`
	DefaultStatus    string `toml:"default_status"` // "securable", "available", "online", "any"
	RollTolerancePct *int   `toml:"roll_tolerance_pct"`
	RestoreClipboard *bool  `toml:"restore_clipboard"`
	SaveHistory      *bool  `toml:"save_history"`
	NormalizeQuality *bool  `toml:"normalize_quality"`
}

func (p PriceCheck) IsEnabled() bool        { return p.Enabled == nil || *p.Enabled }
func (p PriceCheck) IsOverlayEnabled() bool { return p.OverlayEnabled == nil || *p.OverlayEnabled }
func (p PriceCheck) IsAutoSearch() bool     { return p.AutoSearch == nil || *p.AutoSearch }
func (p PriceCheck) ShouldRestoreClipboard() bool {
	return p.RestoreClipboard == nil || *p.RestoreClipboard
}
func (p PriceCheck) ShouldSaveHistory() bool      { return p.SaveHistory == nil || *p.SaveHistory }
func (p PriceCheck) ShouldNormalizeQuality() bool { return p.NormalizeQuality == nil || *p.NormalizeQuality }

func (p PriceCheck) EffectiveHotkey() string {
	if strings.TrimSpace(p.Hotkey) != "" {
		return strings.TrimSpace(p.Hotkey)
	}
	return "Ctrl+D"
}

func (p PriceCheck) EffectiveDebounceMs() int {
	if p.DebounceMs > 0 {
		return p.DebounceMs
	}
	return 450
}

func (p PriceCheck) EffectiveStatus() string {
	switch strings.ToLower(strings.TrimSpace(p.DefaultStatus)) {
	case "securable", "available", "online", "any":
		return strings.ToLower(strings.TrimSpace(p.DefaultStatus))
	default:
		return "securable"
	}
}

func (p PriceCheck) EffectiveTolerancePct() int {
	if p.RollTolerancePct == nil {
		return 15
	}
	v := *p.RollTolerancePct
	if v < 0 {
		return 0
	}
	if v > 60 {
		return 60
	}
	return v
}

// Ritual configures the passive screen-capture price overlay for the PoE2
// Ritual "FAVOURS" window (Currency, Omens, and Uniques).
type Ritual struct {
	Enabled    *bool    `toml:"enabled,omitempty"`
	Hotkey     string   `toml:"hotkey,omitempty"`
	AutoDetect *bool    `toml:"auto_detect,omitempty"`
	DimEnabled *bool    `toml:"dim_enabled,omitempty"`
	DimBelowEx *float64 `toml:"dim_below_ex,omitempty"`
}

func (r Ritual) IsEnabled() bool    { return r.Enabled == nil || *r.Enabled }
func (r Ritual) IsAutoDetect() bool { return r.AutoDetect != nil && *r.AutoDetect }
func (r Ritual) IsDimEnabled() bool { return r.DimEnabled == nil || *r.DimEnabled }

func (r Ritual) EffectiveHotkey() string {
	if strings.TrimSpace(r.Hotkey) != "" {
		return strings.TrimSpace(r.Hotkey)
	}
	return "F6"
}

func (r Ritual) EffectiveDimBelowEx() float64 {
	if r.DimBelowEx == nil {
		return 10
	}
	if *r.DimBelowEx < 0 {
		return 0
	}
	return *r.DimBelowEx
}

const defaultConfigTOML = `# Vaalue configuration (auto-generated on first launch).
# No Path of Exile login or manual credentials are required for price checking.

# Optional editor launched by the E hotkey to edit config.toml.
# Empty defaults to Notepad++ (falls back to Notepad if not installed).
editor = ""

# UI text scale percentage (85-150, default 100) for both main app & overlay.
font_scale = 100
# Color theme: "dark" (Obsidian Dark) or "light" (Warm Alabaster Light).
theme = "dark"
# Keep the in-game Price Checker overlay dark even when the main app uses light theme.
overlay_keep_dark = false
# Show the Log drawer button in the bottom status bar (hidden by default).
show_log_button = false
# In-game quick /hideout hotkey (PoE2 focused only; sends Enter -> /hideout -> Enter).
hideout_hotkey_enabled = true
hideout_hotkey = "F5"
# Set to false to see the first-start setup again on the next launch.
setup_done = false

# Integrated PoE2 Price Checker & interactive in-game overlay.
[pricecheck]
enabled = true
overlay_enabled = true
hotkey = "Ctrl+D"
auto_search = true
debounce_ms = 450
default_status = "securable"
roll_tolerance_pct = 15
normalize_quality = true
restore_clipboard = true
save_history = true

# Passive screen-capture price overlay for the PoE2 Ritual Favours window.
[ritual]
enabled = true
hotkey = "F6"
auto_detect = false
dim_enabled = true
dim_below_ex = 10
`

// Load reads a TOML config file.
func Load(path string) (*Config, error) {
	var c Config
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, fmt.Errorf("reading config %q: %w", path, err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) validate() error {
	return nil
}

// LoadOrCreate loads path if present, or writes a clean default config.toml on
// first launch so Vaalue starts with zero manual setup.
func LoadOrCreate(path string) (*Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0755)
		}
		if err := os.WriteFile(path, []byte(defaultConfigTOML), 0600); err != nil {
			return nil, fmt.Errorf("creating default config %q: %w", path, err)
		}
	}
	return Load(path)
}
