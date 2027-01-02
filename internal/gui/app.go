// Package gui exposes the Wails v2 desktop application backend bound to the
// embedded HTML/CSS/JS frontend (Price Checker, Ritual Favours overlay, Market
// Discovery, Trade Connection, Theme & Settings).
package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/market"
	"github.com/kdcho/vaalue/internal/modules"
	"github.com/kdcho/vaalue/internal/pricecheck"
	"github.com/kdcho/vaalue/internal/ritual"
	"github.com/kdcho/vaalue/internal/tradebrowser"
	"github.com/kdcho/vaalue/internal/tradedata"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// PriceCheckSettingsDTO carries editable [pricecheck] settings for the Settings tab.
type PriceCheckSettingsDTO struct {
	Enabled          bool   `json:"enabled"`
	OverlayEnabled   bool   `json:"overlayEnabled"`
	Hotkey           string `json:"hotkey"`
	AutoSearch       bool   `json:"autoSearch"`
	DebounceMs       int    `json:"debounceMs"`
	DefaultStatus    string `json:"defaultStatus"`
	RollTolerancePct int    `json:"rollTolerancePct"`
	RestoreClipboard bool   `json:"restoreClipboard"`
	SaveHistory      bool   `json:"saveHistory"`
	NormalizeQuality bool   `json:"normalizeQuality"`
}

// SettingsDTO carries the editable settings shown in the Settings tab.
type SettingsDTO struct {
	Editor               string                `json:"editor"`
	FontScale            int                   `json:"fontScale"`
	Theme                string                `json:"theme"`
	UIStyle              string                `json:"uiStyle"`
	UIGlassBackdrop      string                `json:"uiGlassBackdrop"`
	OverlayKeepDark      bool                  `json:"overlayKeepDark"`
	ShowLogButton        bool                  `json:"showLogButton"`
	HideoutHotkeyEnabled bool                  `json:"hideoutHotkeyEnabled"`
	HideoutHotkey        string                `json:"hideoutHotkey"`
	PriceCheck           PriceCheckSettingsDTO `json:"priceCheck"`
	Ritual               RitualSettingsDTO     `json:"ritual"`
}

// StateSnapshot is the complete UI state pushed on startup and on every update.
type StateSnapshot struct {
	BuildFlavor       string                `json:"buildFlavor"`
	Modules           []modules.ModuleInfo  `json:"modules"`
	TradeSignedIn     bool                  `json:"tradeSignedIn"`
	TradeAuthNeeded   bool                  `json:"tradeAuthNeeded"`
	Rates             *market.ExchangeRates `json:"rates"`
	TradeSiteRates    *api.TradeSiteRates   `json:"tradeSiteRates"`
	TradeRatesLoading bool                  `json:"tradeRatesLoading"`
	RateLimits        []api.PolicySnapshot  `json:"rateLimits"`
	TradeData         tradedata.Status      `json:"tradeData"`
	Ritual            ritual.CatalogStatus  `json:"ritual"`
	Status            string                `json:"status"`
	Settings          SettingsDTO           `json:"settings"`
	ConfigPath        string                `json:"configPath"`
	SetupNeeded       bool                  `json:"setupNeeded"`
}

// App is the Wails-bound desktop controller.
type App struct {
	wailsCtx  context.Context
	runCtx    context.Context
	runCancel context.CancelFunc

	cfgPath            string
	tradeSiteRatesPath string
	localAPI           *api.Client
	tradeBrowser       *tradebrowser.Browser
	market             *market.Client
	tradeData          *tradedata.Store
	priceCheck         *pricecheck.Service
	pcCloser           func()
	pcReload           func(*config.Config)
	pcShow             func(prepared pricecheck.PreparedCheck, cursorX, cursorY int, autoSearch bool)
	ritualScan         func()
	ritualSync         func(ctx context.Context, force bool) (ritual.CatalogStatus, error)
	ritualStatus       func() ritual.CatalogStatus
	ritualReload       func(*config.Config, string)
	ritualCloser       func()

	mu                sync.Mutex
	cfg               *config.Config
	cfgModTime        time.Time
	rates             *market.ExchangeRates
	tradeSiteRates    *api.TradeSiteRates
	tradeRatesLoading bool
	tradeSignedIn     bool
	tradeAuthNeeded   bool
	status            string
}

// NewApp loads config.toml (auto-creating a clean default on first launch) and
// initializes the Price Checker and Market client.
func NewApp(cfgPath string) (*App, error) {
	cfg, err := config.LoadOrCreate(cfgPath)
	if err != nil {
		return nil, err
	}
	cfgDir := filepath.Dir(cfgPath)

	var modTime time.Time
	if fi, err := os.Stat(cfgPath); err == nil {
		modTime = fi.ModTime()
	}

	mkt := market.NewClient()
	tdStore := tradedata.NewStore(filepath.Join(cfgDir, "tradedata_cache.json"))
	tsrPath := filepath.Join(cfgDir, "trade_site_rates.json")
	apiClient := api.NewClient("")

	app := &App{
		cfgPath:            cfgPath,
		tradeSiteRatesPath: tsrPath,
		localAPI:           apiClient,
		market:             mkt,
		tradeData:          tdStore,
		cfg:                cfg,
		cfgModTime:         modTime,
		tradeSiteRates:     loadTradeSiteRates(tsrPath),
		status:             "Ready — hover an item in PoE2 and press " + cfg.PriceCheck.EffectiveHotkey(),
	}
	apiClient.SetAuthCallback(app.setTradeAuthNeeded)

	pcSvc := pricecheck.NewService(
		apiClient,
		tdStore,
		mkt,
		filepath.Join(cfgDir, "pricecheck_history.json"),
		cfg.PriceCheck.ShouldSaveHistory(),
	)
	app.priceCheck = pcSvc
	pcSvc.Configure(
		app.detectLeague(),
		cfg.PriceCheck.EffectiveStatus(),
		cfg.PriceCheck.EffectiveTolerancePct(),
		cfg.PriceCheck.ShouldSaveHistory(),
		cfg.PriceCheck.ShouldNormalizeQuality(),
	)
	return app, nil
}

// Startup is called by Wails once the WebView2 window is ready.
func (a *App) Startup(ctx context.Context) {
	a.wailsCtx = ctx
	a.runCtx, a.runCancel = context.WithCancel(context.Background())

	go a.watchConfig()
	if a.wailsCtx != nil {
		go a.pollRates()
		go a.syncTradeDataBackground()
	}
}

const ratesRefreshInterval = 10 * time.Minute

func (a *App) pollRates() {
	a.fetchAndEmitRates(false)
	ticker := time.NewTicker(ratesRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-a.runCtx.Done():
			return
		case <-ticker.C:
			a.fetchAndEmitRates(false)
		}
	}
}

func (a *App) fetchAndEmitRates(forceRefresh bool) {
	ctx, cancel := context.WithTimeout(a.runCtx, 15*time.Second)
	defer cancel()
	rates, err := a.market.GetRates(ctx, a.detectLeague(), forceRefresh)
	if err != nil {
		log.Printf("exchange rates fetch failed: %v", err)
		return
	}
	a.mu.Lock()
	cp := rates
	a.rates = &cp
	if a.priceCheck != nil && rates.League != "" {
		a.priceCheck.SetLeague(rates.League)
	}
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
}

// Shutdown cancels background tasks and tears down platform overlays.
func (a *App) Shutdown(ctx context.Context) {
	if a.ritualCloser != nil {
		a.ritualCloser()
	}
	if a.pcCloser != nil {
		a.pcCloser()
	}
	if a.tradeBrowser != nil {
		a.tradeBrowser.Close()
	}
	if a.runCancel != nil {
		a.runCancel()
	}
}

// AttachTradeBrowser wires the built-in Edge WebView2 trade browser transport
// into the API client so guest and optional signed-in requests flow through
// WebView2 natively.
func (a *App) AttachTradeBrowser(tb *tradebrowser.Browser) {
	if tb == nil {
		return
	}
	a.mu.Lock()
	a.tradeBrowser = tb
	a.tradeSignedIn = tb.SignedIn()
	a.mu.Unlock()
	if a.localAPI != nil {
		a.localAPI.SetHTTPTransport(tb)
	}
}

// SetTradeSignedIn updates the sign-in state when the built-in Trade Browser
// switches between Public Guest Mode and an authenticated Path of Exile account.
func (a *App) SetTradeSignedIn(signedIn bool) {
	a.mu.Lock()
	changed := a.tradeSignedIn != signedIn
	a.tradeSignedIn = signedIn
	if signedIn {
		a.tradeAuthNeeded = false
	}
	if changed {
		if signedIn {
			a.status = "✓ Signed in to pathofexile2.com (higher account rate limits active)"
		} else {
			a.status = "Using Public Guest Mode"
		}
	}
	snap := a.snapshotLocked()
	a.mu.Unlock()
	if changed {
		a.emitState(snap)
	}
}

func (a *App) setTradeAuthNeeded(needed bool) {
	a.mu.Lock()
	changed := a.tradeAuthNeeded != needed
	a.tradeAuthNeeded = needed
	snap := a.snapshotLocked()
	a.mu.Unlock()
	if changed {
		a.emitState(snap)
	}
}

// OpenTradeBrowser shows the built-in WebView2 Trade Browser window pointing at
// pathofexile2.com so the user can optionally sign in for higher rate limits or
// complete a site check.
func (a *App) OpenTradeBrowser() error {
	a.mu.Lock()
	tb := a.tradeBrowser
	a.mu.Unlock()
	if tb == nil {
		return fmt.Errorf("built-in trade browser is not available on this platform")
	}
	tb.Open()
	a.setStatus("Opened built-in Trade Browser — sign in optionally for higher rate limits")
	return nil
}

// SignOutTrade clears the embedded WebView2 session and returns to Public Guest Mode.
func (a *App) SignOutTrade() (StateSnapshot, error) {
	a.mu.Lock()
	tb := a.tradeBrowser
	a.mu.Unlock()
	if tb == nil {
		return a.GetState(), fmt.Errorf("built-in trade browser is not available on this platform")
	}
	if err := tb.SignOut(); err != nil {
		a.setStatus("✗ Sign out failed: " + err.Error())
		return a.GetState(), err
	}
	a.mu.Lock()
	a.tradeSignedIn = false
	a.tradeAuthNeeded = false
	a.status = "✓ Signed out — using Public Guest Mode"
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
	return snap, nil
}

func (a *App) watchConfig() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.runCtx.Done():
			return
		case <-ticker.C:
			fi, err := os.Stat(a.cfgPath)
			if err != nil {
				continue
			}
			a.mu.Lock()
			changed := fi.ModTime().After(a.cfgModTime)
			if changed {
				a.cfgModTime = fi.ModTime()
			}
			a.mu.Unlock()
			if changed {
				_, _ = a.reloadLockedAndEmit("config reloaded from disk")
			}
		}
	}
}

func (a *App) emitState(snap StateSnapshot) {
	if a.wailsCtx != nil {
		wailsruntime.EventsEmit(a.wailsCtx, "state", snap)
	}
}

func (a *App) applyWindowTheme(cfg *config.Config) {
	if a.wailsCtx == nil || cfg == nil {
		return
	}
	theme := cfg.EffectiveTheme()
	useAcrylic := cfg.EffectiveUIStyle() == "apple" && cfg.EffectiveUIGlassBackdrop() == "acrylic"
	if theme == "light" {
		wailsruntime.WindowSetLightTheme(a.wailsCtx)
		if useAcrylic {
			wailsruntime.WindowSetBackgroundColour(a.wailsCtx, 0, 0, 0, 0)
		} else {
			wailsruntime.WindowSetBackgroundColour(a.wailsCtx, 242, 239, 233, 255)
		}
	} else {
		wailsruntime.WindowSetDarkTheme(a.wailsCtx)
		if useAcrylic {
			wailsruntime.WindowSetBackgroundColour(a.wailsCtx, 0, 0, 0, 0)
		} else {
			wailsruntime.WindowSetBackgroundColour(a.wailsCtx, 12, 14, 19, 255)
		}
	}
}

// GetState returns a complete UI snapshot.
func (a *App) GetState() StateSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snapshotLocked()
}

func (a *App) snapshotLocked() StateSnapshot {
	var settings SettingsDTO
	if a.cfg != nil {
		settings = SettingsDTO{
			Editor:               a.cfg.Editor,
			FontScale:            a.cfg.EffectiveFontScale(),
			Theme:                a.cfg.EffectiveTheme(),
			UIStyle:              a.cfg.EffectiveUIStyle(),
			UIGlassBackdrop:      a.cfg.EffectiveUIGlassBackdrop(),
			OverlayKeepDark:      a.cfg.OverlayKeepDark,
			ShowLogButton:        a.cfg.ShowLogButton,
			HideoutHotkeyEnabled: a.cfg.IsHideoutHotkeyEnabled(),
			HideoutHotkey:        a.cfg.EffectiveHideoutHotkey(),
			PriceCheck: PriceCheckSettingsDTO{
				Enabled:          a.cfg.PriceCheck.IsEnabled(),
				OverlayEnabled:   a.cfg.PriceCheck.IsOverlayEnabled(),
				Hotkey:           a.cfg.PriceCheck.EffectiveHotkey(),
				AutoSearch:       a.cfg.PriceCheck.IsAutoSearch(),
				DebounceMs:       a.cfg.PriceCheck.EffectiveDebounceMs(),
				DefaultStatus:    a.cfg.PriceCheck.EffectiveStatus(),
				RollTolerancePct: a.cfg.PriceCheck.EffectiveTolerancePct(),
				RestoreClipboard: a.cfg.PriceCheck.ShouldRestoreClipboard(),
				SaveHistory:      a.cfg.PriceCheck.ShouldSaveHistory(),
				NormalizeQuality: a.cfg.PriceCheck.ShouldNormalizeQuality(),
			},
			Ritual: RitualSettingsDTO{
				Enabled:    a.cfg.IsRitualEnabled(modules.DefaultOptionalEnabled()),
				Hotkey:     a.cfg.Ritual.EffectiveHotkey(),
				AutoDetect: a.cfg.Ritual.IsAutoDetect(),
				DimEnabled: a.cfg.Ritual.IsDimEnabled(),
				DimBelowEx: a.cfg.Ritual.EffectiveDimBelowEx(),
			},
		}
	}

	var ratesCopy *market.ExchangeRates
	if a.rates != nil {
		cp := *a.rates
		ratesCopy = &cp
	}
	var tsrCopy *api.TradeSiteRates
	if a.tradeSiteRates != nil {
		cp := *a.tradeSiteRates
		if a.tradeSiteRates.Divine != nil {
			d := *a.tradeSiteRates.Divine
			cp.Divine = &d
		}
		if a.tradeSiteRates.Chaos != nil {
			c := *a.tradeSiteRates.Chaos
			cp.Chaos = &c
		}
		tsrCopy = &cp
	}

	var rateLimits []api.PolicySnapshot
	if a.localAPI != nil {
		rateLimits = a.localAPI.RateLimitSnapshot()
	}
	var tdStatus tradedata.Status
	if a.tradeData != nil {
		tdStatus = a.tradeData.Status()
	}
	var ritualSt ritual.CatalogStatus
	if a.ritualStatus != nil {
		ritualSt = a.ritualStatus()
	}

	return StateSnapshot{
		BuildFlavor:       modules.BuildFlavor(),
		Modules:           modules.Catalog(a.cfg),
		TradeSignedIn:     a.tradeSignedIn,
		TradeAuthNeeded:   a.tradeAuthNeeded,
		Rates:             ratesCopy,
		TradeSiteRates:    tsrCopy,
		TradeRatesLoading: a.tradeRatesLoading,
		RateLimits:        rateLimits,
		TradeData:         tdStatus,
		Ritual:            ritualSt,
		Status:            a.status,
		Settings:          settings,
		ConfigPath:        a.cfgPath,
		SetupNeeded:       a.cfg.NeedsSetup(),
	}
}

func (a *App) reloadLockedAndEmit(customStatus string) (StateSnapshot, error) {
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		a.mu.Lock()
		a.status = "✗ config reload failed: " + err.Error()
		snap := a.snapshotLocked()
		a.mu.Unlock()
		a.emitState(snap)
		return snap, err
	}

	a.mu.Lock()
	a.cfg = cfg
	if fi, statErr := os.Stat(a.cfgPath); statErr == nil {
		a.cfgModTime = fi.ModTime()
	}
	a.mu.Unlock()

	if a.priceCheck != nil {
		a.priceCheck.Configure(
			a.detectLeague(),
			cfg.PriceCheck.EffectiveStatus(),
			cfg.PriceCheck.EffectiveTolerancePct(),
			cfg.PriceCheck.ShouldSaveHistory(),
			cfg.PriceCheck.ShouldNormalizeQuality(),
		)
	}
	if a.pcReload != nil {
		a.pcReload(cfg)
	}
	if a.ritualReload != nil {
		a.ritualReload(cfg, a.detectLeague())
	}

	a.applyWindowTheme(cfg)

	a.mu.Lock()
	if customStatus != "" {
		a.status = customStatus
	} else {
		a.status = "✓ config reloaded"
	}
	snap := a.snapshotLocked()
	a.mu.Unlock()

	a.emitState(snap)
	return snap, nil
}

// OpenConfigFile opens config.toml in Notepad++ (or the configured editor).
func (a *App) OpenConfigFile() (string, error) {
	a.mu.Lock()
	editor := ""
	if a.cfg != nil {
		editor = a.cfg.Editor
	}
	a.mu.Unlock()

	label, err := config.OpenInEditor(editor, a.cfgPath)
	if err != nil {
		a.setStatus("✗ " + err.Error())
		return "", err
	}
	msg := fmt.Sprintf("✓ Opened %s in %s", filepath.Base(a.cfgPath), label)
	a.setStatus(msg)
	return msg, nil
}

// ReloadConfig manually reloads config.toml immediately.
func (a *App) ReloadConfig() (StateSnapshot, error) {
	return a.reloadLockedAndEmit("")
}

// SetTheme immediately switches and persists the color theme ("dark" or "light").
func (a *App) SetTheme(theme string) (StateSnapshot, error) {
	t := "dark"
	if strings.EqualFold(strings.TrimSpace(theme), "light") {
		t = "light"
	}
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		return a.GetState(), err
	}
	cfg.Theme = t
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return a.GetState(), err
	}
	lbl := "Dark"
	if t == "light" {
		lbl = "Light"
	}
	return a.reloadLockedAndEmit("✓ Switched color mode to " + lbl)
}

// SetUIStyle immediately switches and persists the visual style ("vaal", "poe2", "apple", or "clean").
func (a *App) SetUIStyle(style string) (StateSnapshot, error) {
	st := config.NormalizeUIStyle(style)
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		return a.GetState(), err
	}
	cfg.UIStyle = st
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return a.GetState(), err
	}
	lbl := "Vaal"
	switch st {
	case "poe2":
		lbl = "Obsidian"
	case "apple":
		lbl = "Glass"
	case "clean":
		lbl = "Quiet"
	}
	return a.reloadLockedAndEmit("✓ Switched style to " + lbl)
}

// SetUIGlassBackdrop immediately switches and persists the Glass backdrop
// ("acrylic" = Windows, native Windows 11 translucency; "studio" = Apple, the built-in wash).
func (a *App) SetUIGlassBackdrop(mode string) (StateSnapshot, error) {
	bd := config.NormalizeUIGlassBackdrop(mode)
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		return a.GetState(), err
	}
	cfg.UIGlassBackdrop = bd
	if err := config.Save(a.cfgPath, cfg); err != nil {
		return a.GetState(), err
	}
	lbl := "Windows"
	if bd == "studio" {
		lbl = "Apple"
	}
	return a.reloadLockedAndEmit("✓ Switched Glass backdrop to " + lbl)
}

// SaveSettings persists all editable settings to config.toml and hot-reloads.
func (a *App) SaveSettings(s SettingsDTO) (StateSnapshot, error) {
	cfg, err := config.Load(a.cfgPath)
	if err != nil {
		return a.GetState(), err
	}
	cfg.Editor = strings.TrimSpace(s.Editor)
	if s.FontScale >= 85 && s.FontScale <= 150 {
		cfg.FontScale = s.FontScale
	}
	if strings.EqualFold(strings.TrimSpace(s.Theme), "light") {
		cfg.Theme = "light"
	} else {
		cfg.Theme = "dark"
	}
	cfg.UIStyle = config.NormalizeUIStyle(s.UIStyle)
	if strings.TrimSpace(s.UIGlassBackdrop) != "" {
		cfg.UIGlassBackdrop = config.NormalizeUIGlassBackdrop(s.UIGlassBackdrop)
	}
	cfg.OverlayKeepDark = s.OverlayKeepDark
	cfg.ShowLogButton = s.ShowLogButton
	hoEn := s.HideoutHotkeyEnabled
	cfg.HideoutHotkeyEnabled = &hoEn
	if strings.TrimSpace(s.HideoutHotkey) != "" {
		cfg.HideoutHotkey = strings.TrimSpace(s.HideoutHotkey)
	}

	pcEn := s.PriceCheck.Enabled
	pcOv := s.PriceCheck.OverlayEnabled
	pcAuto := s.PriceCheck.AutoSearch
	pcRestore := s.PriceCheck.RestoreClipboard
	pcHist := s.PriceCheck.SaveHistory
	pcNormQ := s.PriceCheck.NormalizeQuality
	cfg.PriceCheck.Enabled = &pcEn
	cfg.PriceCheck.OverlayEnabled = &pcOv
	cfg.PriceCheck.AutoSearch = &pcAuto
	cfg.PriceCheck.RestoreClipboard = &pcRestore
	cfg.PriceCheck.SaveHistory = &pcHist
	cfg.PriceCheck.NormalizeQuality = &pcNormQ
	if strings.TrimSpace(s.PriceCheck.Hotkey) != "" {
		cfg.PriceCheck.Hotkey = strings.TrimSpace(s.PriceCheck.Hotkey)
	}
	if s.PriceCheck.DebounceMs > 0 {
		cfg.PriceCheck.DebounceMs = s.PriceCheck.DebounceMs
	}
	if strings.TrimSpace(s.PriceCheck.DefaultStatus) != "" {
		cfg.PriceCheck.DefaultStatus = strings.TrimSpace(s.PriceCheck.DefaultStatus)
	}
	if s.PriceCheck.RollTolerancePct >= 0 && s.PriceCheck.RollTolerancePct <= 60 {
		tol := s.PriceCheck.RollTolerancePct
		cfg.PriceCheck.RollTolerancePct = &tol
	}

	rtEn := s.Ritual.Enabled
	rtAuto := s.Ritual.AutoDetect
	rtDim := s.Ritual.DimEnabled
	rtBelow := s.Ritual.DimBelowEx
	if rtBelow < 0 {
		rtBelow = 0
	}
	cfg.Ritual.Enabled = &rtEn
	cfg.Modules.Ritual = &rtEn
	cfg.Ritual.AutoDetect = &rtAuto
	cfg.Ritual.DimEnabled = &rtDim
	cfg.Ritual.DimBelowEx = &rtBelow
	if strings.TrimSpace(s.Ritual.Hotkey) != "" {
		cfg.Ritual.Hotkey = strings.TrimSpace(s.Ritual.Hotkey)
	}

	if err := config.Save(a.cfgPath, cfg); err != nil {
		return a.GetState(), err
	}
	return a.reloadLockedAndEmit("✓ Settings saved & applied")
}

// RefreshRates fetches fresh currency exchange rates immediately.
func (a *App) RefreshRates() (market.ExchangeRates, error) {
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rates, err := a.market.GetRates(reqCtx, a.detectLeague(), true)
	if err != nil {
		return market.ExchangeRates{}, err
	}
	a.mu.Lock()
	cp := rates
	a.rates = &cp
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
	return rates, nil
}

// RefreshTradeSiteRates runs an on-demand check against pathofexile2.com's
// Divine -> Exalt and Chaos -> Exalt equivalence ratios.
func (a *App) RefreshTradeSiteRates() (api.TradeSiteRates, error) {
	a.mu.Lock()
	if a.tradeRatesLoading {
		a.mu.Unlock()
		return api.TradeSiteRates{}, fmt.Errorf("trade-site rate check already running")
	}
	var hintDiv, hintChaos float64
	if a.rates != nil {
		hintDiv = a.rates.ExaltPerDiv
		hintChaos = a.rates.ExaltPerChaos
	}
	a.tradeRatesLoading = true
	a.status = "Checking trade-site currency conversions…"
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)

	defer func() {
		a.mu.Lock()
		a.tradeRatesLoading = false
		snap := a.snapshotLocked()
		a.mu.Unlock()
		a.emitState(snap)
	}()

	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	league := a.detectLeague()
	if strings.TrimSpace(league) == "" {
		league = "Standard"
	}

	res, err := a.localAPI.ProbeTradeSiteRates(reqCtx, league, hintDiv, hintChaos, func(msg string) {
		a.setStatus("Trade site: " + msg)
	})
	if err != nil {
		a.setStatus("✗ Trade-site rate check failed: " + err.Error())
		return api.TradeSiteRates{}, err
	}

	saveTradeSiteRates(a.tradeSiteRatesPath, res)
	a.mu.Lock()
	cp := res
	a.tradeSiteRates = &cp
	a.status = "✓ Updated trade-site currency conversions"
	snap = a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
	return res, nil
}

func loadTradeSiteRates(path string) *api.TradeSiteRates {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out api.TradeSiteRates
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	if out.Divine == nil && out.Chaos == nil {
		return nil
	}
	return &out
}

func saveTradeSiteRates(path string, r api.TradeSiteRates) {
	if path == "" {
		return
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// GetMarket fetches PoE2 unique market data from poe2scout.com (cached 10 min)
// along with curated crafting/magic-base presets.
func (a *App) GetMarket(forceRefresh bool) (market.Snapshot, error) {
	if !a.IsModuleEnabled(modules.IDMarket) {
		return market.Snapshot{}, fmt.Errorf("market module is disabled")
	}
	ctx := a.runCtx
	if ctx == nil {
		ctx = context.Background()
	}
	league := a.detectLeague()
	if forceRefresh {
		go a.fetchAndEmitRates(true)
	}
	return a.market.GetSnapshot(ctx, league, forceRefresh)
}

// OpenUniqueTrade builds a pre-filled Instant Buyout trade URL for a unique
// item and opens it in the user's default browser.
func (a *App) OpenUniqueTrade(league, name, baseType string, priceDiv float64, discountPct int, chaosPerDiv float64) (string, error) {
	if strings.TrimSpace(league) == "" {
		league = a.detectLeague()
	}
	if strings.TrimSpace(league) == "" {
		league = "Standard"
	}
	u, err := market.UniqueTradeURL(league, name, baseType, priceDiv, discountPct, chaosPerDiv)
	if err != nil {
		return "", err
	}
	a.openBrowserURL(u)
	a.setStatus(fmt.Sprintf("✓ Opened trade search for %q in browser", name))
	return u, nil
}

// OpenPresetTrade builds a pre-filled trade URL for a curated crafting/magic
// base preset and opens it in the browser.
func (a *App) OpenPresetTrade(league, presetID string, maxPriceDiv float64) (string, error) {
	if strings.TrimSpace(league) == "" {
		league = a.detectLeague()
	}
	if strings.TrimSpace(league) == "" {
		league = "Standard"
	}
	u, err := market.PresetTradeURL(league, presetID, maxPriceDiv)
	if err != nil {
		return "", err
	}
	a.openBrowserURL(u)
	a.setStatus("✓ Opened base preset search in browser")
	return u, nil
}

// OpenExternalURL opens a safe https:// link in the user's default browser.
func (a *App) OpenExternalURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(trimmed, "https://") {
		return fmt.Errorf("only https:// URLs are supported")
	}
	a.openBrowserURL(trimmed)
	return nil
}

func (a *App) openBrowserURL(u string) {
	if a.wailsCtx != nil {
		wailsruntime.BrowserOpenURL(a.wailsCtx, u)
	}
}

func (a *App) detectLeague() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rates != nil && a.rates.League != "" {
		return a.rates.League
	}
	return ""
}

func (a *App) setStatus(msg string) {
	a.mu.Lock()
	a.status = msg
	snap := a.snapshotLocked()
	a.mu.Unlock()
	a.emitState(snap)
}
