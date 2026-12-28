package gui

import (
	"context"
	"fmt"
	"time"

	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/ritual"
)

// RitualSettingsDTO carries editable [ritual] settings for the Settings tab.
type RitualSettingsDTO struct {
	Enabled    bool    `json:"enabled"`
	Hotkey     string  `json:"hotkey"`
	AutoDetect bool    `json:"autoDetect"`
	DimEnabled bool    `json:"dimEnabled"`
	DimBelowEx float64 `json:"dimBelowEx"`
}

// AttachRitualHooks wires platform-specific Ritual overlay scan & close callbacks.
func (a *App) AttachRitualHooks(
	onScan func(),
	onSync func(ctx context.Context, force bool) (ritual.CatalogStatus, error),
	onStatus func() ritual.CatalogStatus,
	onReload func(*config.Config, string),
	onClose func(),
) {
	a.ritualScan = onScan
	a.ritualSync = onSync
	a.ritualStatus = onStatus
	a.ritualReload = onReload
	a.ritualCloser = onClose
}

// HandleHotkeyRitual runs an on-demand Ritual FAVOURS scan when the user hits
// the Ritual hotkey over Path of Exile 2.
func (a *App) HandleHotkeyRitual() {
	if a.ritualScan != nil {
		a.ritualScan()
	}
}

// SyncRitualCatalogNow refreshes Currency, Omen, and Unique prices and downloads
// any missing icon templates for the Ritual overlay.
func (a *App) SyncRitualCatalogNow() (ritual.CatalogStatus, error) {
	if a.ritualSync == nil {
		return ritual.CatalogStatus{}, fmt.Errorf("ritual overlay service unavailable")
	}
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	st, err := a.ritualSync(reqCtx, true)
	if err != nil {
		a.setStatus("✗ Ritual catalog sync failed: " + err.Error())
		return st, err
	}
	a.setStatus(fmt.Sprintf("✓ Ritual catalog ready: %d items, %d icons", st.ItemCount, st.IconCount))
	a.mu.Lock()
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
	return st, nil
}
