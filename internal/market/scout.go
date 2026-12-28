// Package market fetches PoE2 unique economy data from api.poe2scout.com and
// builds pre-filled PoE2 1.0 trade search URLs for uniques and crafting bases.
package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "https://api.poe2scout.com"
	userAgent      = "Vaalue/1.0 (+https://github.com/kdcho/vaalue)"
	cacheTTL       = 10 * time.Minute
	ratesCacheTTL  = 30 * time.Minute
)

// UniqueCategoryOrder defines the PoE2 Scout unique categories fetched for discovery.
var UniqueCategoryOrder = []struct {
	ID    string
	Label string
}{
	{ID: "weapon", Label: "Weapons"},
	{ID: "armour", Label: "Armour"},
	{ID: "accessory", Label: "Accessories"},
	{ID: "jewel", Label: "Jewels"},
	{ID: "flask", Label: "Flasks"},
	{ID: "map", Label: "Maps"},
	{ID: "sanctum", Label: "Sanctum"},
}

// UniqueItem is a single PoE2 unique entry enriched with trend and roll metadata.
type UniqueItem struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	BaseType   string    `json:"baseType"`
	Category   string    `json:"category"`
	IconURL    string    `json:"iconUrl"`
	PriceDiv   float64   `json:"priceDiv"`
	PriceChaos float64   `json:"priceChaos"`
	PriceExalt float64   `json:"priceExalt"`
	Quantity   int       `json:"quantity"`
	ChangePct  float64   `json:"changePct"`
	HasTrend   bool      `json:"hasTrend"`
	History    []float64 `json:"history"`
	Implicit   []string  `json:"implicit"`
	Explicit   []string  `json:"explicit"`
}

// Snapshot is the complete Market tab payload returned to the GUI.
type Snapshot struct {
	League      string       `json:"league"`
	ChaosPerDiv float64      `json:"chaosPerDiv"`
	ExaltPerDiv float64      `json:"exaltPerDiv"`
	FetchedAtMs int64        `json:"fetchedAtMs"`
	Uniques     []UniqueItem `json:"uniques"`
	Presets     []BasePreset `json:"presets"`
	Source      string       `json:"source"`
}

// ExchangeRates holds live PoE2 currency exchange ratios for Divine, Chaos,
// Exalted, and Orb of Chance in the active league.
type ExchangeRates struct {
	League         string  `json:"league"`
	FetchedAtMs    int64   `json:"fetchedAtMs"`
	DigestHourMs   int64   `json:"digestHourMs,omitempty"`
	Source         string  `json:"source"`
	ExaltPerDiv    float64 `json:"exaltPerDiv"`
	ChaosPerDiv    float64 `json:"chaosPerDiv"`
	ChancePerDiv   float64 `json:"chancePerDiv"`
	ExaltPerChaos  float64 `json:"exaltPerChaos"`
	ExaltPerChance float64 `json:"exaltPerChance"`
	ChaosPerChance float64 `json:"chaosPerChance"`
	DivExRange     string  `json:"divExRange,omitempty"`
	DivChaosRange  string  `json:"divChaosRange,omitempty"`
	DivChanceRange string  `json:"divChanceRange,omitempty"`
	ChaosExRange   string  `json:"chaosExRange,omitempty"`
	ChanceExRange  string  `json:"chanceExRange,omitempty"`
	DivineIcon     string  `json:"divineIcon"`
	ChaosIcon      string  `json:"chaosIcon"`
	ExaltIcon      string  `json:"exaltIcon"`
	ChanceIcon     string  `json:"chanceIcon"`
}

// Client fetches and caches PoE2 economy snapshots from api.poe2scout.com and
// direct hourly in-game Currency Exchange digests from web.poecdn.com.
type Client struct {
	http            *http.Client
	baseURL         string
	exchangeBaseURL string

	mu          sync.Mutex
	cached      *Snapshot
	cachedRates *ExchangeRates
	cachedIcons currencyIcons
	iconsLoaded bool
}

// NewClient constructs a Market client with sensible HTTP timeouts.
func NewClient() *Client {
	return &Client{
		http:            &http.Client{Timeout: 15 * time.Second},
		baseURL:         defaultBaseURL,
		exchangeBaseURL: defaultExchangeBaseURL,
	}
}

// SetBaseURL overrides the poe2scout API host (intended for tests). When
// pointed away from the default host, the direct web.poecdn.com digest host is
// cleared unless re-enabled via SetExchangeBaseURL so tests stay offline.
func (c *Client) SetBaseURL(base string) {
	trimmed := strings.TrimRight(base, "/")
	c.mu.Lock()
	c.baseURL = trimmed
	if trimmed != defaultBaseURL {
		c.exchangeBaseURL = ""
	}
	c.mu.Unlock()
}

// GetSnapshot returns a cached snapshot if still fresh for preferredLeague, or
// fetches fresh data from api.poe2scout.com.
func (c *Client) GetSnapshot(ctx context.Context, preferredLeague string, forceRefresh bool) (Snapshot, error) {
	c.mu.Lock()
	if !forceRefresh && c.cached != nil &&
		time.Since(time.UnixMilli(c.cached.FetchedAtMs)) < cacheTTL &&
		(preferredLeague == "" || strings.EqualFold(c.cached.League, preferredLeague)) {
		cp := *c.cached
		c.mu.Unlock()
		return cp, nil
	}
	c.mu.Unlock()

	leagues, err := c.fetchLeagues(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("fetching leagues: %w", err)
	}
	league, err := pickLeague(leagues, preferredLeague)
	if err != nil {
		return Snapshot{}, err
	}

	uniques, err := c.fetchAllUniques(ctx, league)
	if err != nil {
		return Snapshot{}, err
	}

	snap := Snapshot{
		League:      league.Value,
		ChaosPerDiv: league.ChaosDivinePrice,
		ExaltPerDiv: league.DivinePrice,
		FetchedAtMs: time.Now().UnixMilli(),
		Uniques:     uniques,
		Presets:     BasePresets(),
		Source:      "poe2scout.com",
	}

	c.mu.Lock()
	cp := snap
	c.cached = &cp
	c.mu.Unlock()

	return snap, nil
}

// GetRates returns cached currency exchange rates for Divine, Chaos, Exalted,
// and Orb of Chance. When the direct web.poecdn.com hourly digest host is
// enabled, it serves the cached digest until the next hourly chunk is due
// (~2h after DigestHourMs) and falls back to poe2scout if the CDN fails.
func (c *Client) GetRates(ctx context.Context, preferredLeague string, forceRefresh bool) (ExchangeRates, error) {
	c.mu.Lock()
	exBase := c.exchangeBaseURL
	if !forceRefresh && c.cachedRates != nil &&
		(preferredLeague == "" || strings.EqualFold(c.cachedRates.League, preferredLeague)) {
		if c.cachedRates.DigestHourMs > 0 {
			// A digest for hour H covers [H, H+1h) and publishes after H+1h,
			// so the subsequent digest (H+1h) publishes after H+2h.
			nextDue := time.UnixMilli(c.cachedRates.DigestHourMs).Add(2*time.Hour + 2*time.Minute)
			if time.Now().Before(nextDue) {
				cp := *c.cachedRates
				c.mu.Unlock()
				return cp, nil
			}
		} else if time.Since(time.UnixMilli(c.cachedRates.FetchedAtMs)) < ratesCacheTTL {
			cp := *c.cachedRates
			c.mu.Unlock()
			return cp, nil
		}
	}
	c.mu.Unlock()

	if exBase != "" {
		if rates, err := c.fetchExchangeRates(ctx, exBase, preferredLeague); err == nil {
			c.mu.Lock()
			cp := rates
			c.cachedRates = &cp
			c.mu.Unlock()
			return rates, nil
		}
	}

	leagues, err := c.fetchLeagues(ctx)
	if err != nil {
		return ExchangeRates{}, fmt.Errorf("fetching leagues: %w", err)
	}
	league, err := pickLeague(leagues, preferredLeague)
	if err != nil {
		return ExchangeRates{}, err
	}

	rates, err := c.fetchCurrencyRates(ctx, league)
	if err != nil {
		return ExchangeRates{}, err
	}

	c.mu.Lock()
	cp := rates
	c.cachedRates = &cp
	if !c.iconsLoaded && (rates.DivineIcon != "" || rates.ChaosIcon != "") {
		c.cachedIcons = currencyIcons{
			divine:  rates.DivineIcon,
			chaos:   rates.ChaosIcon,
			exalted: rates.ExaltIcon,
			chance:  rates.ChanceIcon,
		}
		c.iconsLoaded = true
	}
	c.mu.Unlock()

	return rates, nil
}

// --- raw poe2scout wire types --------------------------------------------

type scoutLeague struct {
	Value            string  `json:"Value"`
	ShortName        string  `json:"ShortName"`
	IsCurrent        bool    `json:"IsCurrent"`
	DivinePrice      float64 `json:"DivinePrice"`
	ChaosDivinePrice float64 `json:"ChaosDivinePrice"`
}

type scoutPriceLog struct {
	Price    float64 `json:"Price"`
	Time     string  `json:"Time"`
	Quantity int     `json:"Quantity"`
}

type scoutMetadata struct {
	ImplicitMods []string `json:"implicit_mods"`
	ExplicitMods []string `json:"explicit_mods"`
}

type scoutUniqueItem struct {
	UniqueItemId    int              `json:"UniqueItemId"`
	Name            string           `json:"Name"`
	Type            string           `json:"Type"`
	CategoryApiId   string           `json:"CategoryApiId"`
	IconUrl         string           `json:"IconUrl"`
	CurrentPrice    float64          `json:"CurrentPrice"`
	CurrentQuantity int              `json:"CurrentQuantity"`
	PriceLogs       []*scoutPriceLog `json:"PriceLogs"`
	ItemMetadata    *scoutMetadata   `json:"ItemMetadata"`
}

type scoutUniquePage struct {
	CurrentPage int               `json:"CurrentPage"`
	Pages       int               `json:"Pages"`
	Total       int               `json:"Total"`
	Items       []scoutUniqueItem `json:"Items"`
}

type scoutCurrencyMeta struct {
	Icon string `json:"icon"`
}

type scoutCurrencyItem struct {
	ApiId        string             `json:"ApiId"`
	Text         string             `json:"Text"`
	IconUrl      string             `json:"IconUrl"`
	CurrentPrice float64            `json:"CurrentPrice"`
	ItemMetadata *scoutCurrencyMeta `json:"ItemMetadata"`
}

type scoutCurrencyPage struct {
	Items []scoutCurrencyItem `json:"Items"`
}

func (c *Client) fetchCurrencyRates(ctx context.Context, league scoutLeague) (ExchangeRates, error) {
	u := fmt.Sprintf(
		"%s/poe2/Leagues/%s/Currencies/ByCategory?category=currency&page=1&perPage=100&referenceCurrency=exalted",
		c.baseURL,
		url.PathEscape(league.Value),
	)
	body, err := c.getJSON(ctx, u)
	if err != nil {
		return ExchangeRates{}, fmt.Errorf("fetching currency rates: %w", err)
	}
	var page scoutCurrencyPage
	if err := json.Unmarshal(body, &page); err != nil {
		return ExchangeRates{}, fmt.Errorf("decoding currency rates: %w", err)
	}

	var (
		divEx, chaosEx, chanceEx float64
		divIcon, chaosIcon       string
		exaltIcon, chanceIcon    string
	)
	pickIcon := func(it scoutCurrencyItem) string {
		if it.ItemMetadata != nil && strings.TrimSpace(it.ItemMetadata.Icon) != "" {
			return strings.TrimSpace(it.ItemMetadata.Icon)
		}
		return strings.Replace(strings.TrimSpace(it.IconUrl), "web.poecdn.com//", "web.poecdn.com/", 1)
	}
	for _, it := range page.Items {
		switch strings.ToLower(strings.TrimSpace(it.ApiId)) {
		case "divine":
			divEx = it.CurrentPrice
			divIcon = pickIcon(it)
		case "chaos":
			chaosEx = it.CurrentPrice
			chaosIcon = pickIcon(it)
		case "exalted":
			exaltIcon = pickIcon(it)
		case "chance":
			chanceEx = it.CurrentPrice
			chanceIcon = pickIcon(it)
		}
	}

	if divEx <= 0 {
		divEx = league.DivinePrice
	}
	if chaosEx <= 0 && divEx > 0 && league.ChaosDivinePrice > 0 {
		chaosEx = divEx / league.ChaosDivinePrice
	}

	var chaosPerDiv, chancePerDiv, chaosPerChance float64
	if divEx > 0 && chaosEx > 0 {
		chaosPerDiv = divEx / chaosEx
	} else {
		chaosPerDiv = league.ChaosDivinePrice
	}
	if divEx > 0 && chanceEx > 0 {
		chancePerDiv = divEx / chanceEx
	}
	if chanceEx > 0 && chaosEx > 0 {
		chaosPerChance = chanceEx / chaosEx
	}

	return ExchangeRates{
		League:         league.Value,
		FetchedAtMs:    time.Now().UnixMilli(),
		Source:         "poe2scout.com",
		ExaltPerDiv:    divEx,
		ChaosPerDiv:    chaosPerDiv,
		ChancePerDiv:   chancePerDiv,
		ExaltPerChaos:  chaosEx,
		ExaltPerChance: chanceEx,
		ChaosPerChance: chaosPerChance,
		DivineIcon:     divIcon,
		ChaosIcon:      chaosIcon,
		ExaltIcon:      exaltIcon,
		ChanceIcon:     chanceIcon,
	}, nil
}

func (c *Client) fetchLeagues(ctx context.Context) ([]scoutLeague, error) {
	body, err := c.getJSON(ctx, c.baseURL+"/poe2/Leagues")
	if err != nil {
		return nil, err
	}
	var out []scoutLeague
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decoding leagues: %w", err)
	}
	return out, nil
}

func pickLeague(leagues []scoutLeague, preferred string) (scoutLeague, error) {
	pref := strings.TrimSpace(preferred)
	if pref != "" {
		for _, l := range leagues {
			if strings.EqualFold(l.Value, pref) || strings.EqualFold(l.ShortName, pref) {
				return l, nil
			}
		}
	}
	// Prefer the active non-Hardcore challenge league.
	for _, l := range leagues {
		if l.IsCurrent && !strings.HasPrefix(strings.ToUpper(l.Value), "HC ") {
			return l, nil
		}
	}
	for _, l := range leagues {
		if l.IsCurrent {
			return l, nil
		}
	}
	if len(leagues) > 0 {
		return leagues[0], nil
	}
	return scoutLeague{}, fmt.Errorf("no PoE2 leagues returned by poe2scout")
}

func (c *Client) fetchAllUniques(ctx context.Context, league scoutLeague) ([]UniqueItem, error) {
	type catResult struct {
		items []UniqueItem
		err   error
	}
	results := make([]catResult, len(UniqueCategoryOrder))
	var wg sync.WaitGroup
	for i, cat := range UniqueCategoryOrder {
		wg.Add(1)
		go func(idx int, catID string) {
			defer wg.Done()
			items, err := c.fetchCategoryUniques(ctx, league, catID)
			results[idx] = catResult{items: items, err: err}
		}(i, cat.ID)
	}
	wg.Wait()

	var (
		all      []UniqueItem
		firstErr error
	)
	for _, r := range results {
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		all = append(all, r.items...)
	}
	if len(all) == 0 && firstErr != nil {
		return nil, fmt.Errorf("fetching uniques: %w", firstErr)
	}

	sort.Slice(all, func(i, j int) bool {
		if all[i].PriceDiv != all[j].PriceDiv {
			return all[i].PriceDiv > all[j].PriceDiv
		}
		return all[i].Name < all[j].Name
	})
	if all == nil {
		all = []UniqueItem{}
	}
	return all, nil
}

func (c *Client) fetchCategoryUniques(ctx context.Context, league scoutLeague, catID string) ([]UniqueItem, error) {
	u := fmt.Sprintf(
		"%s/poe2/Leagues/%s/Uniques/ByCategory?category=%s&page=1&perPage=100&referenceCurrency=divine",
		c.baseURL,
		url.PathEscape(league.Value),
		url.QueryEscape(catID),
	)
	body, err := c.getJSON(ctx, u)
	if err != nil {
		return nil, err
	}
	var page scoutUniquePage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("decoding %s uniques: %w", catID, err)
	}

	out := make([]UniqueItem, 0, len(page.Items))
	for _, raw := range page.Items {
		name := strings.TrimSpace(raw.Name)
		if name == "" || strings.EqualFold(name, "INCOMPLETE") {
			continue
		}
		if raw.CurrentPrice <= 0 || raw.CurrentQuantity <= 0 {
			continue
		}

		history, changePct, hasTrend := computeTrend(raw.PriceLogs, raw.CurrentPrice)
		var implicitMods, explicitMods []string
		if raw.ItemMetadata != nil {
			implicitMods = append([]string(nil), raw.ItemMetadata.ImplicitMods...)
			explicitMods = append([]string(nil), raw.ItemMetadata.ExplicitMods...)
		}
		if implicitMods == nil {
			implicitMods = []string{}
		}
		if explicitMods == nil {
			explicitMods = []string{}
		}

		cat := raw.CategoryApiId
		if cat == "" {
			cat = catID
		}

		out = append(out, UniqueItem{
			ID:         raw.UniqueItemId,
			Name:       name,
			BaseType:   strings.TrimSpace(raw.Type),
			Category:   cat,
			IconURL:    raw.IconUrl,
			PriceDiv:   raw.CurrentPrice,
			PriceChaos: raw.CurrentPrice * league.ChaosDivinePrice,
			PriceExalt: raw.CurrentPrice * league.DivinePrice,
			Quantity:   raw.CurrentQuantity,
			ChangePct:  changePct,
			HasTrend:   hasTrend,
			History:    history,
			Implicit:   implicitMods,
			Explicit:   explicitMods,
		})
	}
	return out, nil
}

// computeTrend orders non-null price logs chronologically, appends currentPrice,
// and computes the percentage change from the earliest historical log point to
// currentPrice.
func computeTrend(logs []*scoutPriceLog, currentPrice float64) ([]float64, float64, bool) {
	type pt struct {
		t time.Time
		p float64
	}
	var pts []pt
	for _, l := range logs {
		if l == nil || l.Price <= 0 {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, l.Time)
		if err != nil {
			ts, err = time.Parse(time.RFC3339, l.Time)
			if err != nil {
				continue
			}
		}
		pts = append(pts, pt{t: ts, p: l.Price})
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].t.Before(pts[j].t) })

	history := make([]float64, 0, len(pts)+1)
	for _, p := range pts {
		history = append(history, p.p)
	}
	history = append(history, currentPrice)

	if len(pts) == 0 || pts[0].p <= 0 {
		return history, 0, false
	}
	pct := ((currentPrice - pts[0].p) / pts[0].p) * 100
	return history, pct, true
}

func (c *Client) getJSON(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return body, nil
}
