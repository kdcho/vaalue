package gui

import (
	"fmt"
	"strings"

	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/hotkey"
)

// SetupDTO carries the choices made in the first-start setup wizard. Appearance
// is not part of it: those controls save as soon as they are clicked.
type SetupDTO struct {
	PriceCheckEnabled bool   `json:"priceCheckEnabled"`
	PriceCheckHotkey  string `json:"priceCheckHotkey"`
	MarketEnabled     bool   `json:"marketEnabled"`
	RitualEnabled     bool   `json:"ritualEnabled"`
	RitualHotkey      string `json:"ritualHotkey"`
	HideoutEnabled    bool   `json:"hideoutEnabled"`
	HideoutHotkey     string `json:"hideoutHotkey"`
	OverlayEnabled    bool   `json:"overlayEnabled"`
	DefaultStatus     string `json:"defaultStatus"`
}

// CheckSetupHotkeys reports the first problem with the enabled hotkeys: one that
// can't be parsed, one that would block typing in game chat, or a duplicate.
func (a *App) CheckSetupHotkeys(in SetupDTO) error {
	type key struct{ mods, vk uint32 }
	seen := map[key]string{}
	for _, h := range []struct {
		name    string
		combo   string
		enabled bool
	}{
		{"Price Check", in.PriceCheckHotkey, in.PriceCheckEnabled},
		{"Ritual scan", in.RitualHotkey, in.RitualEnabled},
		{"Quick /hideout", in.HideoutHotkey, in.HideoutEnabled},
	} {
		if !h.enabled {
			continue
		}
		c, err := hotkey.ParseCombo(h.combo)
		if err != nil {
			return fmt.Errorf("%s: %w", h.name, err)
		}
		typed := (c.VK >= 'A' && c.VK <= 'Z') || (c.VK >= '0' && c.VK <= '9') || c.VK == 0x20 || c.VK == 0x09
		if typed && c.Mods&(hotkey.ModCtrl|hotkey.ModAlt) == 0 {
			return fmt.Errorf("%s: %s would block typing in game chat, so add Ctrl or Alt", h.name, c.Raw)
		}
		k := key{c.Mods, c.VK}
		if other, dup := seen[k]; dup {
			return fmt.Errorf("%s and %s both use %s", other, h.name, c.Raw)
		}
		seen[k] = h.name
	}
	return nil
}

// FinishSetup saves the wizard's choices, marks setup as done and hot-reloads.
func (a *App) FinishSetup(in SetupDTO) (StateSnapshot, error) {
	if err := a.CheckSetupHotkeys(in); err != nil {
		return a.GetState(), err
	}
	return a.saveSetup("✓ Setup finished", func(cfg *config.Config) {
		cfg.PriceCheck.Enabled = &in.PriceCheckEnabled
		cfg.PriceCheck.OverlayEnabled = &in.OverlayEnabled
		cfg.Modules.Market = &in.MarketEnabled
		cfg.Modules.Ritual = &in.RitualEnabled
		cfg.Ritual.Enabled = &in.RitualEnabled
		cfg.HideoutHotkeyEnabled = &in.HideoutEnabled
		for _, f := range []struct {
			dst *string
			val string
		}{
			{&cfg.PriceCheck.Hotkey, in.PriceCheckHotkey},
			{&cfg.PriceCheck.DefaultStatus, in.DefaultStatus},
			{&cfg.Ritual.Hotkey, in.RitualHotkey},
			{&cfg.HideoutHotkey, in.HideoutHotkey},
		} {
			if v := strings.TrimSpace(f.val); v != "" {
				*f.dst = v
			}
		}
	})
}

// SkipSetup marks setup as done without changing any other setting.
func (a *App) SkipSetup() (StateSnapshot, error) {
	return a.saveSetup("Setup skipped. You can run it again from Settings", nil)
}

func (a *App) saveSetup(status string, apply func(*config.Config)) (StateSnapshot, error) {
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		return a.GetState(), err
	}
	if apply != nil {
		apply(cfg)
	}
	done := true
	cfg.SetupDone = &done
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return a.GetState(), err
	}
	return a.reloadLockedAndEmit(status)
}
