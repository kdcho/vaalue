// Command vaalue is the native desktop GUI for Vaalue (Path of Exile 2
// Price Checker, Ritual Favours Overlay & Market Companion), built with Wails v2.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kdcho/vaalue/internal/config"
	"github.com/kdcho/vaalue/internal/gui"
	"github.com/kdcho/vaalue/internal/hotkey"
	"github.com/kdcho/vaalue/internal/pcoverlay"
	"github.com/kdcho/vaalue/internal/pricecheck"
	"github.com/kdcho/vaalue/internal/ritual"
	"github.com/kdcho/vaalue/internal/sysutil"
	"github.com/kdcho/vaalue/internal/tradebrowser"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func main() {
	cfgPath := flag.String("config", "", "path to TOML config file (default: config.toml in CWD or next to vaalue.exe)")
	flag.Parse()

	resolvedCfg := resolveConfigPath(*cfgPath)
	logPath := filepath.Join(filepath.Dir(resolvedCfg), "vaalue.log")
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600); err == nil {
		aw := sysutil.NewAsyncWriter(f, 1024)
		defer func() {
			_ = aw.Close()
			_ = f.Close()
		}()
		log.SetOutput(aw)
		log.SetPrefix("vaalue ")
	} else {
		log.SetOutput(io.Discard)
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	sysutil.SetHighPriority()

	app, err := gui.NewApp(resolvedCfg)
	if err != nil {
		showStartupError(fmt.Sprintf("Vaalue failed to start:\n\n%v\n\nConfig: %s", err, resolvedCfg))
		os.Exit(1)
	}

	assets, err := fs.Sub(gui.FrontendAssets, "frontend")
	if err != nil {
		showStartupError("Failed to load embedded UI assets: " + err.Error())
		os.Exit(1)
	}

	winStatePath := filepath.Join(filepath.Dir(resolvedCfg), "window_state.json")
	var restoreWin *windowState
	if st, ok := loadWindowState(winStatePath); ok && isWindowStateOnScreen(st) {
		restoreWin = st
	}
	startState := options.Normal
	if restoreWin != nil && restoreWin.Maximized {
		startState = options.Maximised
	}
	var restoreOnce sync.Once

	wantsAcrylic := func(c *config.Config) bool {
		return c != nil && c.EffectiveUIStyle() == "apple" && c.EffectiveUIGlassBackdrop() == "acrylic"
	}

	bgCol := &options.RGBA{R: 12, G: 14, B: 19, A: 255}
	winTheme := windows.Dark
	startBackdrop := windows.None
	if cfg := app.CurrentConfig(); cfg != nil {
		if cfg.EffectiveTheme() == "light" {
			bgCol = &options.RGBA{R: 242, G: 239, B: 233, A: 255}
			winTheme = windows.Light
		}
		if wantsAcrylic(cfg) {
			bgCol = &options.RGBA{R: 0, G: 0, B: 0, A: 0}
			startBackdrop = windows.Acrylic
		}
	}

	err = wails.Run(&options.App{
		Title:            "Vaalue",
		Width:            1240,
		Height:           820,
		MinWidth:         920,
		MinHeight:        620,
		StartHidden:      restoreWin != nil,
		WindowStartState: startState,
		BackgroundColour: bgCol,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup: func(ctx context.Context) {
			if tb, tbErr := tradebrowser.New(tradebrowser.Options{
				OnSessionChange: app.SetTradeSignedIn,
			}); tbErr != nil {
				log.Printf("built-in trade browser unavailable (falling back to direct HTTP): %v", tbErr)
			} else {
				app.AttachTradeBrowser(tb)
			}
			app.Startup(ctx)
			applyWindowIcon()
			if cfg := app.CurrentConfig(); cfg != nil {
				applyNativeWindowTheme(cfg.EffectiveTheme() == "light", wantsAcrylic(cfg))
			}
			startPriceCheckerPlatform(ctx, app, assets, filepath.Dir(resolvedCfg))
		},
		OnDomReady: func(ctx context.Context) {
			applyWindowIcon()
			if cfg := app.CurrentConfig(); cfg != nil {
				applyNativeWindowTheme(cfg.EffectiveTheme() == "light", wantsAcrylic(cfg))
			}
			if restoreWin == nil {
				return
			}
			restoreOnce.Do(func() {
				applyWindowPlacementHidden(restoreWin)
				wailsruntime.WindowShow(ctx)
				// Re-confirm normal rect briefly after show in case mixed-DPI
				// monitors triggered a WM_DPICHANGED adjustment.
				time.Sleep(50 * time.Millisecond)
				confirmWindowPlacementAfterShow(restoreWin)
			})
		},
		OnBeforeClose: func(ctx context.Context) bool {
			captureAndSaveWindowState(winStatePath)
			return false
		},
		OnShutdown: app.Shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			Theme:                winTheme,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         startBackdrop,
		},
	})
	if err != nil {
		showStartupError("Vaalue UI error:\n\n" + err.Error())
		os.Exit(1)
	}
}

func resolveConfigPath(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	if _, err := os.Stat("config.toml"); err == nil {
		return "config.toml"
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "config.toml")
	}
	return "config.toml"
}

// startPriceCheckerPlatform launches the pre-warmed interactive WebView2
// price-check overlay and PoE2-gated Windows global hotkey listener without
// blocking main-window startup.
func startPriceCheckerPlatform(wailsCtx context.Context, app *gui.App, assets fs.FS, cacheDir string) {
	cfg := app.CurrentConfig()
	if cfg == nil {
		return
	}

	var (
		pcMu   sync.Mutex
		pcOv   *pcoverlay.Overlay
		hkList *hotkey.Listener
		rtSvc  *ritual.Service
	)

	rtOpts := func(c *config.Config, league string) ritual.Options {
		return ritual.Options{
			Enabled:    c.Ritual.IsEnabled(),
			AutoDetect: c.Ritual.IsAutoDetect(),
			DimEnabled: c.Ritual.IsDimEnabled(),
			DimBelowEx: c.Ritual.EffectiveDimBelowEx(),
			League:     league,
		}
	}

	app.AttachRitualHooks(
		func() {
			pcMu.Lock()
			svc := rtSvc
			pcMu.Unlock()
			if svc != nil {
				svc.TriggerManualScan()
			}
		},
		func(ctx context.Context, force bool) (ritual.CatalogStatus, error) {
			pcMu.Lock()
			svc := rtSvc
			pcMu.Unlock()
			if svc == nil {
				return ritual.CatalogStatus{}, fmt.Errorf("ritual service initializing")
			}
			return svc.SyncCatalog(ctx, force)
		},
		func() ritual.CatalogStatus {
			pcMu.Lock()
			svc := rtSvc
			pcMu.Unlock()
			if svc == nil {
				return ritual.CatalogStatus{}
			}
			return svc.Status()
		},
		func(newCfg *config.Config, league string) {
			if newCfg == nil {
				return
			}
			pcMu.Lock()
			svc := rtSvc
			hk := hkList
			pcMu.Unlock()
			if svc != nil {
				svc.UpdateOptions(rtOpts(newCfg, league))
			}
			if hk != nil {
				hk.UpdateRitual(newCfg.Ritual.EffectiveHotkey(), newCfg.Ritual.IsEnabled())
			}
		},
		func() {
			pcMu.Lock()
			svc := rtSvc
			rtSvc = nil
			pcMu.Unlock()
			if svc != nil {
				svc.Close()
			}
		},
	)

	app.AttachPriceCheckHooks(
		func(prep pricecheck.PreparedCheck, cx, cy int, autoSearch bool) {
			pcMu.Lock()
			ov := pcOv
			pcMu.Unlock()
			if ov != nil {
				ov.Show(prep, cx, cy, autoSearch)
			}
		},
		func(newCfg *config.Config) {
			if newCfg == nil {
				return
			}
			applyNativeWindowTheme(
				newCfg.EffectiveTheme() == "light",
				newCfg.EffectiveUIStyle() == "apple" && newCfg.EffectiveUIGlassBackdrop() == "acrylic",
			)
			pcMu.Lock()
			ov := pcOv
			hk := hkList
			pcMu.Unlock()
			if ov != nil {
				ov.UpdateSettings(
					newCfg.PriceCheck.IsAutoSearch(),
					newCfg.PriceCheck.EffectiveDebounceMs(),
					newCfg.EffectiveFontScale(),
					newCfg.EffectiveTheme(),
					newCfg.EffectiveUIStyle(),
					newCfg.OverlayKeepDark,
				)
			}
			if hk != nil {
				hk.Update(
					newCfg.PriceCheck.EffectiveHotkey(),
					newCfg.PriceCheck.IsEnabled(),
					newCfg.PriceCheck.ShouldRestoreClipboard(),
				)
				hk.UpdateHideout(
					newCfg.EffectiveHideoutHotkey(),
					newCfg.IsHideoutHotkeyEnabled(),
					newCfg.PriceCheck.ShouldRestoreClipboard(),
				)
			}
		},
		func() {
			pcMu.Lock()
			hk := hkList
			ov := pcOv
			hkList = nil
			pcOv = nil
			pcMu.Unlock()
			if hk != nil {
				hk.Close()
			}
			if ov != nil {
				ov.Close()
			}
		},
	)

	go func() {
		cb := pcoverlay.Callbacks{
			Service:    app.PriceCheckService(),
			RateLimits: app.GetRateLimits,
			OnResult:   app.EmitPriceCheckResult,
			OnOpenURL: func(u string) {
				_ = app.OpenExternalURL(u)
			},
		}
		ov, err := pcoverlay.New(assets, cb)
		if err != nil {
			log.Printf("interactive price-check overlay unavailable: %v", err)
		} else {
			ov.UpdateSettings(
				cfg.PriceCheck.IsAutoSearch(),
				cfg.PriceCheck.EffectiveDebounceMs(),
				cfg.EffectiveFontScale(),
				cfg.EffectiveTheme(),
				cfg.EffectiveUIStyle(),
				cfg.OverlayKeepDark,
			)
			pcMu.Lock()
			pcOv = ov
			pcMu.Unlock()
		}

		if err := func() error {
			svc, rerr := ritual.NewService(cacheDir, rtOpts(cfg, ""))
			if rerr != nil {
				return rerr
			}
			svc.Start(context.Background())
			pcMu.Lock()
			rtSvc = svc
			pcMu.Unlock()
			return nil
		}(); err != nil {
			log.Printf("ritual overlay service unavailable: %v", err)
		}

		hk, err := hotkey.Start(
			cfg.PriceCheck.EffectiveHotkey(),
			cfg.PriceCheck.IsEnabled(),
			cfg.PriceCheck.ShouldRestoreClipboard(),
			app.HandleHotkeyPriceCheck,
		)
		if err != nil {
			log.Printf("price-check global hotkey unavailable: %v", err)
			return
		}
		hk.UpdateHideout(
			cfg.EffectiveHideoutHotkey(),
			cfg.IsHideoutHotkeyEnabled(),
			cfg.PriceCheck.ShouldRestoreClipboard(),
		)
		hk.SetRitualHandler(app.HandleHotkeyRitual)
		hk.UpdateRitual(cfg.Ritual.EffectiveHotkey(), cfg.Ritual.IsEnabled())
		pcMu.Lock()
		hkList = hk
		pcMu.Unlock()
		log.Printf("price-check hotkey active (%s) · hideout hotkey (%s, enabled=%v) · ritual hotkey (%s, enabled=%v, auto=%v) — PoE2 foreground only",
			cfg.PriceCheck.EffectiveHotkey(), cfg.EffectiveHideoutHotkey(), cfg.IsHideoutHotkeyEnabled(),
			cfg.Ritual.EffectiveHotkey(), cfg.Ritual.IsEnabled(), cfg.Ritual.IsAutoDetect())
	}()
}
