package gui

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/pricecheck"
	"github.com/kdcho/vaalue/internal/tradedata"
	"github.com/atotto/clipboard"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// PriceCheckService returns the underlying pricecheck.Service (used by the
// interactive WebView2 overlay loopback bridge in Phase 6).
func (a *App) PriceCheckService() *pricecheck.Service { return a.priceCheck }

// CurrentConfig returns a snapshot pointer of the active config.
func (a *App) CurrentConfig() *config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// AttachPriceCheckHooks wires platform-specific hotkey & interactive overlay
// callbacks (implemented in cmd/vaalue on Windows).
func (a *App) AttachPriceCheckHooks(
	onShow func(prepared pricecheck.PreparedCheck, cursorX, cursorY int, autoSearch bool),
	onReload func(*config.Config),
	onClose func(),
) {
	a.pcShow = onShow
	a.pcReload = onReload
	a.pcCloser = onClose
}

// HandleHotkeyPriceCheck is called by the global Windows hotkey listener when
// the user triggers a price check over Path of Exile 2.
func (a *App) HandleHotkeyPriceCheck(rawClipboard string, cursorX, cursorY int) {
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	prep, err := a.priceCheck.PrepareFromClipboard(ctx, rawClipboard)
	if err != nil {
		log.Printf("hotkey price check parse failed: %v", err)
		return
	}

	a.mu.Lock()
	overlayEnabled := true
	if a.cfg != nil {
		overlayEnabled = a.cfg.PriceCheck.IsOverlayEnabled()
	}
	a.mu.Unlock()

	isUnique := prep.Spec.Item != nil && strings.EqualFold(strings.TrimSpace(prep.Spec.Item.Rarity), "Unique")
	showOverlay := overlayEnabled && a.pcShow != nil

	// Push into the main desktop app's Price Check tab too. Only auto-search
	// here when the overlay won't already execute the query and broadcast results.
	if a.wailsCtx != nil {
		wailsruntime.EventsEmit(a.wailsCtx, "pricecheck:prepared", map[string]any{
			"prepared":   prep,
			"autoSearch": isUnique && !showOverlay,
		})
	}
	if showOverlay {
		a.pcShow(prep, cursorX, cursorY, isUnique)
	}
}

func (a *App) syncTradeDataBackground() {
	if a.priceCheck == nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.runCtx, 25*time.Second)
	defer cancel()
	if err := a.priceCheck.SyncTradeData(ctx, false); err != nil {
		log.Printf("trade data sync deferred (using cache/builtin): %v", err)
		return
	}
	st := a.priceCheck.TradeDataStatus()
	log.Printf("trade data ready: source=%s stats=%d items=%d", st.Source, st.StatCount, st.ItemCount)
	a.mu.Lock()
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
}

// SyncTradeDataNow forces a fresh sync of GGG /api/trade/data/{stats,items,static}.
func (a *App) SyncTradeDataNow() (tradedata.Status, error) {
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if err := a.priceCheck.SyncTradeData(reqCtx, true); err != nil {
		a.setStatus("✗ Trade data sync failed: " + err.Error())
		return a.priceCheck.TradeDataStatus(), err
	}
	st := a.priceCheck.TradeDataStatus()
	a.setStatus(fmt.Sprintf("✓ Synced %d PoE2 stats & %d items from GGG", st.StatCount, st.ItemCount))
	return st, nil
}

// PriceCheckClipboard parses raw item text (or reads the OS clipboard if raw is
// empty) and returns a pre-filled PreparedCheck with zero GGG API calls.
func (a *App) PriceCheckClipboard(raw string) (pricecheck.PreparedCheck, error) {
	if strings.TrimSpace(raw) == "" {
		txt, err := clipboard.ReadAll()
		if err != nil {
			return pricecheck.PreparedCheck{}, fmt.Errorf("reading clipboard: %w", err)
		}
		raw = txt
	}
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	prep, err := a.priceCheck.PrepareFromClipboard(ctx, raw)
	if err != nil {
		return pricecheck.PreparedCheck{}, err
	}
	return prep, nil
}

// RunPriceCheck executes a live authenticated PoE2 trade query (or serves from
// the 60s cache) and emits updated history & rate limits to the main UI.
func (a *App) RunPriceCheck(spec pricecheck.FilterSpec) (pricecheck.CheckResult, error) {
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	res, err := a.priceCheck.ExecuteQuery(reqCtx, spec)
	if err != nil {
		return pricecheck.CheckResult{}, err
	}
	a.emitPriceCheckUpdates(&res)
	return res, nil
}

// LoadMorePriceCheck fetches the next batch of up to 10 listings for spec.
func (a *App) LoadMorePriceCheck(spec pricecheck.FilterSpec) (pricecheck.CheckResult, error) {
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	res, err := a.priceCheck.LoadMore(reqCtx, spec)
	if err != nil {
		return pricecheck.CheckResult{}, err
	}
	a.emitPriceCheckUpdates(&res)
	return res, nil
}

// RelaxPriceCheck lowers all checked numeric min bounds by pct%.
func (a *App) RelaxPriceCheck(spec pricecheck.FilterSpec, pct int) (pricecheck.PreparedCheck, error) {
	mut := pricecheck.RelaxSpec(spec, pct)
	built, err := pricecheck.BuildTradeQuery(mut)
	if err != nil {
		return pricecheck.PreparedCheck{}, err
	}
	return pricecheck.PreparedCheck{Spec: mut, TradeURL: built.TradeURL}, nil
}

// DropWeakestPriceCheck unchecks the lowest-importance active mod filter.
func (a *App) DropWeakestPriceCheck(spec pricecheck.FilterSpec) (pricecheck.PreparedCheck, error) {
	mut, ok := pricecheck.DropWeakestMod(spec)
	if !ok {
		return pricecheck.PreparedCheck{}, fmt.Errorf("no enabled mod filters left to drop")
	}
	built, err := pricecheck.BuildTradeQuery(mut)
	if err != nil {
		return pricecheck.PreparedCheck{}, err
	}
	return pricecheck.PreparedCheck{Spec: mut, TradeURL: built.TradeURL}, nil
}

// CleanBasePriceCheck strips all mods to price-check the raw crafting base.
func (a *App) CleanBasePriceCheck(spec pricecheck.FilterSpec) (pricecheck.PreparedCheck, error) {
	mut := pricecheck.CleanBaseSpec(spec)
	built, err := pricecheck.BuildTradeQuery(mut)
	if err != nil {
		return pricecheck.PreparedCheck{}, err
	}
	return pricecheck.PreparedCheck{Spec: mut, TradeURL: built.TradeURL}, nil
}

// GetPriceCheckHistory returns the rolling Session Loot Tracker summary.
func (a *App) GetPriceCheckHistory() pricecheck.HistorySummary {
	if a.priceCheck == nil {
		return pricecheck.HistorySummary{}
	}
	return a.priceCheck.History().Summary()
}

// RemovePriceCheckHistory deletes one entry from session history.
func (a *App) RemovePriceCheckHistory(id string) pricecheck.HistorySummary {
	if a.priceCheck == nil {
		return pricecheck.HistorySummary{}
	}
	sum := a.priceCheck.History().Remove(id)
	if a.wailsCtx != nil {
		wailsruntime.EventsEmit(a.wailsCtx, "pricecheck:history", sum)
	}
	return sum
}

// ClearPriceCheckHistory wipes the session loot tracker.
func (a *App) ClearPriceCheckHistory() pricecheck.HistorySummary {
	if a.priceCheck == nil {
		return pricecheck.HistorySummary{}
	}
	sum := a.priceCheck.History().Clear()
	if a.wailsCtx != nil {
		wailsruntime.EventsEmit(a.wailsCtx, "pricecheck:history", sum)
	}
	return sum
}

// GetRateLimits returns live GGG rate-limit window snapshots across all policies.
func (a *App) GetRateLimits() []api.PolicySnapshot {
	if a.localAPI == nil {
		return nil
	}
	return a.localAPI.RateLimitSnapshot()
}

// EmitPriceCheckResult pushes a completed overlay check into the main app so
// both the main workbench and Session Loot Tracker stay in sync.
func (a *App) EmitPriceCheckResult(res *pricecheck.CheckResult) {
	a.emitPriceCheckUpdates(res)
}

func (a *App) emitPriceCheckUpdates(res *pricecheck.CheckResult) {
	if a.wailsCtx == nil {
		return
	}
	if res != nil {
		wailsruntime.EventsEmit(a.wailsCtx, "pricecheck:result", res)
	}
	if a.priceCheck != nil {
		wailsruntime.EventsEmit(a.wailsCtx, "pricecheck:history", a.priceCheck.History().Summary())
	}
	a.mu.Lock()
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
}
