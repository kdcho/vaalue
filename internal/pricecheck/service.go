// Package pricecheck orchestrates PoE2 item price checking: auto-filtering,
// official GGG trade queries with 10-item batching, 60s query caching,
// outlier-resistant valuation, hover roll-diff comparison, and session history.
package pricecheck

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/itemparse"
	"github.com/kdcho/vaalue/internal/market"
	"github.com/kdcho/vaalue/internal/tradedata"
)

const (
	queryCacheTTL     = 60 * time.Second
	maxCachedQueries  = 64
	defaultFetchLimit = api.MaxFetchBatch // 10 listings per single fetch request
)

// ScoutBaseline is an optional zero-API-call valuation pulled from cached poe2scout data.
type ScoutBaseline struct {
	PriceDiv   float64   `json:"priceDiv"`
	PriceChaos float64   `json:"priceChaos"`
	PriceExalt float64   `json:"priceExalt"`
	Quantity   int       `json:"quantity"`
	ChangePct  float64   `json:"changePct"`
	HasTrend   bool      `json:"hasTrend"`
	History    []float64 `json:"history,omitempty"`
	IconURL    string    `json:"iconUrl,omitempty"`
}

// PreparedCheck is returned immediately on clipboard parse (0 network calls).
type PreparedCheck struct {
	Spec     FilterSpec     `json:"spec"`
	TradeURL string         `json:"tradeUrl"`
	Scout    *ScoutBaseline `json:"scout,omitempty"`
}

// CheckResult is the complete price-check payload returned after running a query.
type CheckResult struct {
	Spec       FilterSpec           `json:"spec"`
	QueryID    string               `json:"queryId"`
	TradeURL   string               `json:"tradeUrl"`
	TotalHits  int                  `json:"totalHits"`
	ResultIDs  []string             `json:"resultIds,omitempty"`
	Fetched    int                  `json:"fetched"`
	HasMore    bool                 `json:"hasMore"`
	FromCache  bool                 `json:"fromCache"`
	LatencyMs  int64                `json:"latencyMs"`
	Scout      *ScoutBaseline       `json:"scout,omitempty"`
	Valuation  ValuationSummary     `json:"valuation"`
	Listings   []ListingDTO         `json:"listings"`
	RateLimits []api.PolicySnapshot `json:"rateLimits"`
}

type cachedSearch struct {
	storedAt  time.Time
	queryID   string
	tradeURL  string
	totalHits int
	resultIDs []string
	results   []api.Result
}

// Service coordinates trade metadata, authenticated GGG search/fetch, caching,
// valuation, and session history.
type Service struct {
	apiClient *api.Client
	tradeData *tradedata.Store
	market    *market.Client
	history   *History

	mu               sync.Mutex
	league           string
	defaultStatus    string
	tolerancePct     int
	normalizeQuality bool
	cache            map[string]*cachedSearch
}

// NewService constructs a pricecheck.Service sharing the app's existing api.Client
// and market.Client so warm HTTP/2 connections and rate-limit state are unified.
func NewService(apiClient *api.Client, tradeData *tradedata.Store, mkt *market.Client, historyPath string, persistHistory bool) *Service {
	return &Service{
		apiClient:        apiClient,
		tradeData:        tradeData,
		market:           mkt,
		history:          NewHistory(historyPath, persistHistory),
		defaultStatus:    "securable",
		tolerancePct:     15,
		normalizeQuality: true,
		cache:            map[string]*cachedSearch{},
	}
}

// Configure updates runtime preferences from config.toml hot-reload.
func (s *Service) Configure(league, defaultStatus string, tolerancePct int, persistHistory, normalizeQuality bool) {
	s.mu.Lock()
	if strings.TrimSpace(league) != "" {
		s.league = strings.TrimSpace(league)
	}
	if strings.TrimSpace(defaultStatus) != "" {
		s.defaultStatus = strings.TrimSpace(defaultStatus)
	}
	if tolerancePct >= 0 && tolerancePct <= 60 {
		s.tolerancePct = tolerancePct
	}
	s.normalizeQuality = normalizeQuality
	s.mu.Unlock()
	s.history.SetPersist(persistHistory)
}

// SetLeague updates the active league name used for queries.
func (s *Service) SetLeague(league string) {
	if strings.TrimSpace(league) == "" {
		return
	}
	s.mu.Lock()
	s.league = strings.TrimSpace(league)
	s.mu.Unlock()
}

// History returns the session history store.
func (s *Service) History() *History { return s.history }

// TradeDataStatus reports GGG static metadata sync status.
func (s *Service) TradeDataStatus() tradedata.Status {
	if s.tradeData == nil {
		return tradedata.Status{}
	}
	return s.tradeData.Status()
}

// SyncTradeData refreshes GGG /api/trade/data/{stats,items,static} if stale or forced.
func (s *Service) SyncTradeData(ctx context.Context, force bool) error {
	if s.tradeData == nil || s.apiClient == nil {
		return nil
	}
	return s.tradeData.Sync(ctx, s.apiClient, force)
}

// PrepareFromClipboard parses raw PoE2 clipboard text and immediately builds
// the smart FilterSpec + optional zero-API-call poe2scout baseline.
func (s *Service) PrepareFromClipboard(ctx context.Context, raw string) (PreparedCheck, error) {
	it, err := itemparse.Parse(raw)
	if err != nil {
		return PreparedCheck{}, err
	}

	s.mu.Lock()
	league := s.league
	status := s.defaultStatus
	tol := s.tolerancePct
	normQ20 := s.normalizeQuality
	s.mu.Unlock()

	if league == "" {
		league = s.resolveLeague(ctx)
	}

	idx := s.tradeData.Index()
	spec := BuildInitialSpec(it, idx, league, status, tol, normQ20)
	built, _ := BuildTradeQuery(spec)
	scout := s.lookupScoutBaseline(ctx, it, league)

	return PreparedCheck{
		Spec:     spec,
		TradeURL: built.TradeURL,
		Scout:    scout,
	}, nil
}

// ExecuteQuery executes (or serves from 60s cache) a live authenticated PoE2 trade
// search + single 10-item batch fetch, computes valuation & hover diffs, and logs
// the result in session history.
func (s *Service) ExecuteQuery(ctx context.Context, spec FilterSpec) (CheckResult, error) {
	if spec.Item == nil {
		return CheckResult{}, fmt.Errorf("missing item in price check spec")
	}
	if strings.TrimSpace(spec.League) == "" {
		spec.League = s.resolveLeague(ctx)
	}
	if strings.TrimSpace(spec.League) == "" {
		return CheckResult{}, fmt.Errorf("no active PoE2 league detected yet — wait a moment and try again")
	}

	built, err := BuildTradeQuery(spec)
	if err != nil {
		return CheckResult{}, err
	}

	start := time.Now()
	rates := s.currentRates(ctx, spec.League)
	scout := s.lookupScoutBaseline(ctx, spec.Item, spec.League)

	// Check 60-second query cache first (0 GGG API calls on hit!).
	if cached, ok := s.getCached(built.Hash); ok {
		return s.assembleResult(spec, cached, rates, scout, true, time.Since(start)), nil
	}

	sr, err := s.apiClient.SearchQuery(ctx, "poe2", spec.League, built.RawJSON, map[string]string{"price": "asc"})
	if err != nil {
		return CheckResult{}, err
	}

	var fetched []api.Result
	if len(sr.Result) > 0 {
		batch := sr.Result
		if len(batch) > defaultFetchLimit {
			batch = batch[:defaultFetchLimit]
		}
		ref := api.SearchRef{
			Realm:  "poe2",
			League: spec.League,
			Hash:   sr.ID,
			Raw:    built.TradeURL,
		}
		fetched, err = s.apiClient.FetchBatch(ctx, ref, batch)
		if err != nil {
			return CheckResult{}, err
		}
	}

	entry := &cachedSearch{
		storedAt:  time.Now(),
		queryID:   sr.ID,
		tradeURL:  built.TradeURL,
		totalHits: sr.Total,
		resultIDs: sr.Result,
		results:   fetched,
	}
	s.putCached(built.Hash, entry)

	res := s.assembleResult(spec, entry, rates, scout, false, time.Since(start))

	// Record in session history when we have a valuation (or at least 0 hits with item).
	s.history.Record(HistoryEntry{
		DisplayName:    spec.Item.DisplayName,
		BaseType:       spec.Item.BaseType,
		Rarity:         spec.Item.Rarity,
		ItemClass:      spec.Item.ItemClass,
		Ilvl:           spec.Item.ItemLevel,
		PrimaryDisplay: res.Valuation.PrimaryDisplay,
		EstimatedDiv:   res.Valuation.EstimatedDiv,
		EstimatedChaos: res.Valuation.EstimatedChaos,
		SampleCount:    res.Valuation.SampleCount,
		Confidence:     res.Valuation.Confidence,
		RawClipboard:   spec.Item.Raw,
		TradeURL:       res.TradeURL,
	})

	return res, nil
}

// LoadMore fetches the next batch of up to 10 listings for a cached query ID
// and returns the refreshed CheckResult (valuation + diffs updated over all fetched rows).
func (s *Service) LoadMore(ctx context.Context, spec FilterSpec) (CheckResult, error) {
	built, err := BuildTradeQuery(spec)
	if err != nil {
		return CheckResult{}, err
	}
	cached, ok := s.getCached(built.Hash)
	if !ok {
		return s.ExecuteQuery(ctx, spec)
	}
	offset := len(cached.results)
	if offset >= len(cached.resultIDs) {
		rates := s.currentRates(ctx, spec.League)
		scout := s.lookupScoutBaseline(ctx, spec.Item, spec.League)
		return s.assembleResult(spec, cached, rates, scout, true, 0), nil
	}

	end := offset + defaultFetchLimit
	if end > len(cached.resultIDs) {
		end = len(cached.resultIDs)
	}
	start := time.Now()
	ref := api.SearchRef{
		Realm:  "poe2",
		League: spec.League,
		Hash:   cached.queryID,
		Raw:    cached.tradeURL,
	}
	more, err := s.apiClient.FetchBatch(ctx, ref, cached.resultIDs[offset:end])
	if err != nil {
		return CheckResult{}, err
	}

	s.mu.Lock()
	cached.results = append(cached.results, more...)
	cached.storedAt = time.Now()
	s.mu.Unlock()

	rates := s.currentRates(ctx, spec.League)
	scout := s.lookupScoutBaseline(ctx, spec.Item, spec.League)
	return s.assembleResult(spec, cached, rates, scout, false, time.Since(start)), nil
}

func (s *Service) assembleResult(
	spec FilterSpec,
	entry *cachedSearch,
	rates *market.ExchangeRates,
	scout *ScoutBaseline,
	fromCache bool,
	elapsed time.Duration,
) CheckResult {
	idx := s.tradeData.Index()
	now := time.Now()
	rawMode := isRawFilterMode(spec)
	listings := make([]ListingDTO, 0, len(entry.results))
	for _, r := range entry.results {
		listings = append(listings, BuildListingDTOForMode(r, spec.Item, idx, rates, now, rawMode))
	}

	val := ComputeValuation(listings, rates)
	return CheckResult{
		Spec:       spec,
		QueryID:    entry.queryID,
		TradeURL:   entry.tradeURL,
		TotalHits:  entry.totalHits,
		Fetched:    len(entry.results),
		HasMore:    len(entry.results) < len(entry.resultIDs),
		FromCache:  fromCache,
		LatencyMs:  elapsed.Milliseconds(),
		Scout:      scout,
		Valuation:  val,
		Listings:   listings,
		RateLimits: s.apiClient.RateLimitSnapshot(),
	}
}

func (s *Service) getCached(hash string) (*cachedSearch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cache[hash]
	if !ok || time.Since(c.storedAt) > queryCacheTTL {
		delete(s.cache, hash)
		return nil, false
	}
	return c, true
}

func (s *Service) putCached(hash string, entry *cachedSearch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= maxCachedQueries {
		// Evict expired or oldest entry.
		var oldestKey string
		var oldestTime time.Time
		for k, v := range s.cache {
			if time.Since(v.storedAt) > queryCacheTTL {
				delete(s.cache, k)
				continue
			}
			if oldestKey == "" || v.storedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.storedAt
			}
		}
		if len(s.cache) >= maxCachedQueries && oldestKey != "" {
			delete(s.cache, oldestKey)
		}
	}
	s.cache[hash] = entry
}

func (s *Service) resolveLeague(ctx context.Context) string {
	if s.market != nil {
		if rates, err := s.market.GetRates(ctx, "", false); err == nil && rates.League != "" {
			s.SetLeague(rates.League)
			return rates.League
		}
	}
	return ""
}

func (s *Service) currentRates(ctx context.Context, league string) *market.ExchangeRates {
	if s.market == nil {
		return nil
	}
	r, err := s.market.GetRates(ctx, league, false)
	if err != nil {
		return nil
	}
	return &r
}

func (s *Service) lookupScoutBaseline(ctx context.Context, it *itemparse.ParsedItem, league string) *ScoutBaseline {
	if s.market == nil || it == nil || !strings.EqualFold(it.Rarity, "Unique") {
		return nil
	}
	// Only use already-cached or fast snapshot lookup — never block price checks on slow scout fetches.
	snapCtx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	snap, err := s.market.GetSnapshot(snapCtx, league, false)
	if err != nil {
		return nil
	}
	for _, u := range snap.Uniques {
		if strings.EqualFold(u.Name, it.Name) {
			return &ScoutBaseline{
				PriceDiv:   round2(u.PriceDiv),
				PriceChaos: round1(u.PriceChaos),
				PriceExalt: round1(u.PriceExalt),
				Quantity:   u.Quantity,
				ChangePct:  round1(u.ChangePct),
				HasTrend:   u.HasTrend,
				History:    u.History,
				IconURL:    u.IconURL,
			}
		}
	}
	return nil
}
