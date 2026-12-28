package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultExchangeBaseURL = "https://web.poecdn.com"

	metaDivine  = "Metadata/Items/Currency/CurrencyModValues"
	metaExalted = "Metadata/Items/Currency/CurrencyAddModToRare"
	metaChaos   = "Metadata/Items/Currency/CurrencyRerollRare"
	metaChance  = "Metadata/Items/Currency/CurrencyUpgradeRandomly"

	// At most 4 hourly digests back when probing web.poecdn.com (current hour
	// normally returns 404 until the hour closes).
	exchangeLookbackHours = 4
	maxExchangeBodyBytes  = 32 << 20 // 32 MiB safety cap on uncompressed digest JSON
)

type currencyIcons struct {
	divine  string
	chaos   string
	exalted string
	chance  string
}

type exchangeDigest struct {
	NextChangeID int64            `json:"next_change_id"`
	Markets      []exchangeMarket `json:"markets"`
}

type exchangeMarket struct {
	League       string             `json:"league"`
	MarketID     string             `json:"market_id"`
	MarketPair   [2]string          `json:"market_pair"`
	VolumeTraded map[string]float64 `json:"volume_traded"`
	LowestRatio  map[string]float64 `json:"lowest_ratio"`
	HighestRatio map[string]float64 `json:"highest_ratio"`
}

// SetExchangeBaseURL overrides the GGG currency-exchange CDN host (for tests).
// Passing "" disables the CDN source so GetRates goes straight to poe2scout.
func (c *Client) SetExchangeBaseURL(base string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.exchangeBaseURL = strings.TrimRight(strings.TrimSpace(base), "/")
}

func (c *Client) fetchExchangeRates(ctx context.Context, exchangeBase, preferredLeague string) (ExchangeRates, error) {
	nowUnix := time.Now().UTC().Unix()
	baseHour := nowUnix - (nowUnix % 3600)

	var lastErr error
	for step := int64(0); step < exchangeLookbackHours; step++ {
		hour := baseHour - step*3600
		u := fmt.Sprintf("%s/api/currency-exchange/poe2/%d", exchangeBase, hour)
		digest, status, err := c.getExchangeDigest(ctx, u)
		if err != nil {
			if status == http.StatusNotFound {
				lastErr = fmt.Errorf("digest %d not published (404)", hour)
				continue
			}
			return ExchangeRates{}, err
		}

		league := pickExchangeLeague(digest.Markets, preferredLeague)
		if league == "" {
			lastErr = fmt.Errorf("digest %d contained no matching PoE2 league", hour)
			continue
		}

		rates, ok := computeExchangeRates(digest.Markets, league, hour)
		if !ok {
			lastErr = fmt.Errorf("digest %d missing currency pairs for %q", hour, league)
			continue
		}

		// Attach cached currency icons (best-effort lookup from poe2scout once).
		icons := c.resolveIcons(ctx, league)
		rates.DivineIcon = icons.divine
		rates.ChaosIcon = icons.chaos
		rates.ExaltIcon = icons.exalted
		rates.ChanceIcon = icons.chance
		return rates, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no currency exchange digest available")
	}
	return ExchangeRates{}, lastErr
}

func (c *Client) getExchangeDigest(ctx context.Context, rawURL string) (exchangeDigest, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return exchangeDigest{}, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return exchangeDigest{}, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return exchangeDigest{}, resp.StatusCode, fmt.Errorf("GET %s: status %d", rawURL, resp.StatusCode)
	}

	var out exchangeDigest
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxExchangeBodyBytes)).Decode(&out); err != nil {
		return exchangeDigest{}, resp.StatusCode, fmt.Errorf("decoding exchange digest: %w", err)
	}
	return out, resp.StatusCode, nil
}

func pickExchangeLeague(markets []exchangeMarket, preferred string) string {
	pref := strings.TrimSpace(preferred)
	seen := make(map[string]bool)
	var order []string
	for _, m := range markets {
		if m.League == "" || seen[m.League] {
			continue
		}
		seen[m.League] = true
		order = append(order, m.League)
	}
	if pref != "" {
		for _, lg := range order {
			if strings.EqualFold(lg, pref) {
				return lg
			}
		}
	}
	// Prefer the active non-HC challenge league over Standard / Early Access.
	for _, lg := range order {
		up := strings.ToUpper(lg)
		if strings.HasPrefix(up, "HC ") || up == "STANDARD" || up == "EARLY ACCESS" {
			continue
		}
		return lg
	}
	for _, lg := range order {
		if !strings.EqualFold(lg, "Early Access") {
			return lg
		}
	}
	if len(order) > 0 {
		return order[0]
	}
	return ""
}

func pairRatio(m exchangeMarket, base, quote string) (avg float64, rng string, ok bool) {
	vb := m.VolumeTraded[base]
	vq := m.VolumeTraded[quote]
	if vb <= 0 || vq <= 0 {
		return 0, "", false
	}
	avg = vq / vb

	loB, loQ := m.LowestRatio[base], m.LowestRatio[quote]
	hiB, hiQ := m.HighestRatio[base], m.HighestRatio[quote]
	if loB > 0 && loQ > 0 && hiB > 0 && hiQ > 0 {
		r1 := loQ / loB
		r2 := hiQ / hiB
		if r1 > r2 {
			r1, r2 = r2, r1
		}
		rng = fmt.Sprintf("%s–%s", fmtCompact(r1), fmtCompact(r2))
	}
	return avg, rng, true
}

func fmtCompact(v float64) string {
	if v >= 10 {
		return fmt.Sprintf("%.0f", v)
	}
	if v == float64(int(v)) {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func computeExchangeRates(markets []exchangeMarket, league string, hourUnix int64) (ExchangeRates, bool) {
	out := ExchangeRates{
		League:       league,
		FetchedAtMs:  time.Now().UnixMilli(),
		DigestHourMs: hourUnix * 1000,
		Source:       "web.poecdn.com",
	}

	isPair := func(m exchangeMarket, a, b string) bool {
		return (m.MarketPair[0] == a && m.MarketPair[1] == b) ||
			(m.MarketPair[0] == b && m.MarketPair[1] == a)
	}

	for _, m := range markets {
		if !strings.EqualFold(m.League, league) {
			continue
		}
		switch {
		case isPair(m, metaDivine, metaExalted):
			if avg, rng, ok := pairRatio(m, metaDivine, metaExalted); ok {
				out.ExaltPerDiv = avg
				out.DivExRange = rng
			}
		case isPair(m, metaDivine, metaChaos):
			if avg, rng, ok := pairRatio(m, metaDivine, metaChaos); ok {
				out.ChaosPerDiv = avg
				out.DivChaosRange = rng
			}
		case isPair(m, metaDivine, metaChance):
			if avg, rng, ok := pairRatio(m, metaDivine, metaChance); ok {
				out.ChancePerDiv = avg
				out.DivChanceRange = rng
			}
		case isPair(m, metaChaos, metaExalted):
			if avg, rng, ok := pairRatio(m, metaChaos, metaExalted); ok {
				out.ExaltPerChaos = avg
				out.ChaosExRange = rng
			}
		case isPair(m, metaChance, metaExalted):
			if avg, rng, ok := pairRatio(m, metaChance, metaExalted); ok {
				out.ExaltPerChance = avg
				out.ChanceExRange = rng
			}
		case isPair(m, metaChance, metaChaos):
			if avg, _, ok := pairRatio(m, metaChance, metaChaos); ok {
				out.ChaosPerChance = avg
			}
		}
	}

	// Only fall back to triangulation if a direct pair had zero volume that hour.
	if out.ExaltPerDiv <= 0 && out.ChaosPerDiv > 0 && out.ExaltPerChaos > 0 {
		out.ExaltPerDiv = out.ChaosPerDiv * out.ExaltPerChaos
	}
	if out.ChaosPerDiv <= 0 && out.ExaltPerDiv > 0 && out.ExaltPerChaos > 0 {
		out.ChaosPerDiv = out.ExaltPerDiv / out.ExaltPerChaos
	}
	if out.ChancePerDiv <= 0 && out.ExaltPerDiv > 0 && out.ExaltPerChance > 0 {
		out.ChancePerDiv = out.ExaltPerDiv / out.ExaltPerChance
	}
	if out.ChaosPerChance <= 0 && out.ExaltPerChance > 0 && out.ExaltPerChaos > 0 {
		out.ChaosPerChance = out.ExaltPerChance / out.ExaltPerChaos
	}

	if out.ExaltPerDiv <= 0 && out.ChaosPerDiv <= 0 && out.ExaltPerChaos <= 0 {
		return ExchangeRates{}, false
	}
	return out, true
}

func (c *Client) resolveIcons(ctx context.Context, league string) currencyIcons {
	c.mu.Lock()
	if c.iconsLoaded {
		icons := c.cachedIcons
		c.mu.Unlock()
		return icons
	}
	c.mu.Unlock()

	if c.baseURL == "" {
		return currencyIcons{}
	}
	iconCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	scoutRates, err := c.fetchCurrencyRates(iconCtx, scoutLeague{Value: league})
	if err != nil {
		return currencyIcons{}
	}
	icons := currencyIcons{
		divine:  scoutRates.DivineIcon,
		chaos:   scoutRates.ChaosIcon,
		exalted: scoutRates.ExaltIcon,
		chance:  scoutRates.ChanceIcon,
	}
	c.mu.Lock()
	c.cachedIcons = icons
	c.iconsLoaded = true
	c.mu.Unlock()
	return icons
}
