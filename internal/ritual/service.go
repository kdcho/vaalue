package ritual

import (
	"context"
	"log"
	"math"
	"sync"
	"time"

	"github.com/kdcho/vaalue/internal/hotkey"
)

// Options controls runtime Ritual overlay behavior.
type Options struct {
	Enabled    bool
	AutoDetect bool
	DimEnabled bool
	DimBelowEx float64
	League     string
}

// Service manages the offline-cached Ritual catalog, optional auto-detect poll,
// manual hotkey scan, and passive Win32 overlay lifecycle.
type Service struct {
	loader  *catalogLoader
	overlay *Overlay

	mu           sync.Mutex
	opts         Options
	cat          *Catalog
	loading      bool
	lastErr      string
	lastSyncFail time.Time
	showing      bool
	lastFP      uint64
	lastGrid    GridRect
	lastOriginX int
	lastOriginY int
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
}

// NewService constructs a Ritual overlay service storing cached catalog JSON
// and PNG icons under cacheDir.
func NewService(cacheDir string, opts Options) (*Service, error) {
	ov, err := NewOverlay()
	if err != nil {
		log.Printf("ritual overlay unavailable: %v", err)
	}
	s := &Service{
		loader:  newCatalogLoader(cacheDir),
		overlay: ov,
		opts:    opts,
	}
	// Load cached disk catalog synchronously if present (fast, offline).
	if dc, ok := s.loader.loadDiskCatalog(); ok {
		if cat, err := s.loader.buildCatalog(context.Background(), *dc, false); err == nil && cat.IconCount > 0 {
			s.cat = cat
		}
	}
	return s, nil
}

// Start launches background auto-detection (idling cheaply when disabled).
func (s *Service) Start(parent context.Context) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	s.ctx = ctx
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(1)
	go s.watchLoop(ctx)
}

// catalogRetryCooldown prevents auto-detect from hammering remote price APIs
// every 500ms tick when the network is offline or rate-limited.
const catalogRetryCooldown = 30 * time.Second

// UpdateOptions hot-reloads Ritual settings from config.toml.
func (s *Service) UpdateOptions(opts Options) {
	s.mu.Lock()
	s.opts = opts
	s.mu.Unlock()
}

// Status returns the current catalog freshness & sync status for the Settings UI.
func (s *Service) Status() CatalogStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := CatalogStatus{
		Loading:   s.loading,
		LastError: s.lastErr,
	}
	if s.cat != nil {
		st.League = s.cat.League
		st.ItemCount = s.cat.ItemCount
		st.IconCount = s.cat.IconCount
		st.UpdatedAtMs = s.cat.UpdatedAtMs
	}
	return st
}

// SyncCatalog fetches fresh Currency/Omen/Unique prices (overlaying hourly
// web.poecdn.com ratios) and downloads any missing icon PNGs.
func (s *Service) SyncCatalog(ctx context.Context, force bool) (CatalogStatus, error) {
	s.mu.Lock()
	if s.loading {
		st := s.statusLocked()
		s.mu.Unlock()
		return st, nil
	}
	if !force && s.cat != nil && time.Since(time.UnixMilli(s.cat.UpdatedAtMs)) < catalogRefreshTTL {
		st := s.statusLocked()
		s.mu.Unlock()
		return st, nil
	}
	league := s.opts.League
	s.loading = true
	s.lastErr = ""
	s.mu.Unlock()

	dc, err := s.loader.fetchAll(ctx, league)
	if err != nil {
		s.mu.Lock()
		s.loading = false
		s.lastErr = err.Error()
		s.lastSyncFail = time.Now()
		st := s.statusLocked()
		s.mu.Unlock()
		return st, err
	}
	cat, err := s.loader.buildCatalog(ctx, dc, true)
	if err != nil {
		s.mu.Lock()
		s.loading = false
		s.lastErr = err.Error()
		s.lastSyncFail = time.Now()
		st := s.statusLocked()
		s.mu.Unlock()
		return st, err
	}

	s.mu.Lock()
	s.cat = cat
	s.loading = false
	s.lastErr = ""
	s.lastSyncFail = time.Time{}
	st := s.statusLocked()
	s.mu.Unlock()
	log.Printf("ritual catalog ready: league=%s items=%d icons=%d", cat.League, cat.ItemCount, cat.IconCount)
	return st, nil
}

func (s *Service) statusLocked() CatalogStatus {
	st := CatalogStatus{
		Loading:   s.loading,
		LastError: s.lastErr,
	}
	if s.cat != nil {
		st.League = s.cat.League
		st.ItemCount = s.cat.ItemCount
		st.IconCount = s.cat.IconCount
		st.UpdatedAtMs = s.cat.UpdatedAtMs
	}
	return st
}

// TriggerManualScan runs an immediate Ritual FAVOURS scan when the user hits
// their Ritual hotkey over Path of Exile 2. If the catalog hasn't loaded yet,
// it warms up in the background and scans right after.
func (s *Service) TriggerManualScan() {
	if s == nil || s.overlay == nil {
		return
	}
	s.mu.Lock()
	hasCat := s.cat != nil && s.cat.IconCount > 0
	baseCtx := s.ctx
	s.mu.Unlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	if !hasCat {
		go func() {
			reqCtx, cancel := context.WithTimeout(baseCtx, 45*time.Second)
			defer cancel()
			if _, err := s.SyncCatalog(reqCtx, false); err != nil {
				log.Printf("ritual catalog sync on hotkey failed: %v", err)
				return
			}
			if hotkey.IsPoE2Foreground() {
				s.scanOnce(true)
			}
		}()
		return
	}
	s.scanOnce(true)
}

func (s *Service) watchLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			autoEn := s.opts.AutoDetect
			showing := s.showing
			hasCat := s.cat != nil && s.cat.IconCount > 0
			canSync := !s.loading && (s.lastSyncFail.IsZero() || time.Since(s.lastSyncFail) >= catalogRetryCooldown)
			s.mu.Unlock()

			if !hotkey.IsPoE2Foreground() {
				if showing {
					s.hide()
				}
				continue
			}

			if !autoEn {
				// If a manual scan overlay is up, hide it cleanly when FAVOURS closes.
				if showing {
					s.verifyStillOpen()
				}
				continue
			}

			if !hasCat {
				if canSync {
					go func() {
						reqCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
						defer cancel()
						_, _ = s.SyncCatalog(reqCtx, false)
					}()
				}
				continue
			}
			s.scanOnce(false)
		}
	}
}

func (s *Service) verifyStillOpen() {
	img, _, _, ok := CaptureForegroundClient()
	if !ok {
		s.hide()
		return
	}
	grid, _, found := FindFavoursGrid(img)
	if !found {
		s.hide()
		return
	}
	fp := GridFingerprint(img, grid)
	s.mu.Lock()
	changed := fp != s.lastFP
	s.mu.Unlock()
	if changed {
		s.hide()
	}
}

func (s *Service) scanOnce(manual bool) {
	img, ox, oy, ok := CaptureForegroundClient()
	if !ok {
		s.hide()
		return
	}
	grid, score, found := FindFavoursGrid(img)
	if !found {
		s.hide()
		return
	}
	fp := GridFingerprint(img, grid)

	s.mu.Lock()
	if !manual && s.showing && fp == s.lastFP && ox == s.lastOriginX && oy == s.lastOriginY {
		s.mu.Unlock()
		return
	}
	cat := s.cat
	opts := s.opts
	s.mu.Unlock()
	if cat == nil {
		return
	}

	// Refresh stale catalog asynchronously while rendering immediately with cached prices.
	if time.Since(time.UnixMilli(cat.UpdatedAtMs)) >= catalogRefreshTTL {
		go func() {
			reqCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			_, _ = s.SyncCatalog(reqCtx, false)
		}()
	}

	matched := ScanGridItems(img, grid, cat)
	exPerDiv := cat.ExaltPerDiv
	if exPerDiv <= 0 {
		exPerDiv = 100
	}

	badges := make([]Badge, 0, len(matched))
	for _, m := range matched {
		dim := opts.DimEnabled && opts.DimBelowEx > 0 && m.PriceEx > 0 && m.PriceEx < opts.DimBelowEx
		hi := m.PriceEx >= exPerDiv*0.95
		badges = append(badges, Badge{
			X:         m.Rect.Max.X,
			Y:         m.Rect.Max.Y,
			CellW:     m.Rect.Dx(),
			CellH:     m.Rect.Dy(),
			Text:      m.Label,
			Dimmed:    dim,
			HighValue: hi,
			Ambiguous: m.Ambiguous,
		})
	}

	gx := ox + int(math.Round(grid.X))
	gy := oy + int(math.Round(grid.Y))
	gw := int(math.Round(grid.Width()))
	gh := int(math.Round(grid.Height()))

	if len(badges) == 0 {
		s.hide()
		return
	}
	s.overlay.ShowPositions(gx, gy, gw, gh, badges)

	s.mu.Lock()
	s.showing = true
	s.lastFP = fp
	s.lastGrid = grid
	s.lastOriginX = ox
	s.lastOriginY = oy
	s.mu.Unlock()
	log.Printf("ritual scan: header=%.2f grid=(%.0f,%.0f %.1fx%.1f) matched=%d", score, grid.X, grid.Y, grid.CellW, grid.CellH, len(badges))
}

func (s *Service) hide() {
	s.mu.Lock()
	was := s.showing
	s.showing = false
	s.lastFP = 0
	s.mu.Unlock()
	if was && s.overlay != nil {
		s.overlay.Hide()
	}
}

// Close stops the watcher and destroys the Win32 overlay window.
func (s *Service) Close() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		s.wg.Wait()
	}
	if s.overlay != nil {
		s.overlay.Close()
	}
}
