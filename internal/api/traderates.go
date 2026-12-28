package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// TradeSiteRate holds one measured trade-site currency -> Exalted equivalent
// conversion range (e.g. 1 Divine Orb ≈ 310 ex, bounded in (Low, High]).
type TradeSiteRate struct {
	Value float64 `json:"value"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
}

// TradeSiteRates holds the trade website's actual internal equivalence ratios
// measured on demand via binary-search probes against POST /api/trade/search.
type TradeSiteRates struct {
	League      string         `json:"league"`
	CheckedAtMs int64          `json:"checkedAtMs"`
	Divine      *TradeSiteRate `json:"divine,omitempty"`
	Chaos       *TradeSiteRate `json:"chaos,omitempty"`
}

// ProbeTradeSiteRates measures GGG's actual trade-site Exalted-equivalent
// conversion for Divine -> Exalted and Chaos -> Exalted using binary search
// against POST /api/trade/search (omitting price "option", which represents
// "Exalted Orb Equivalent" in PoE2 1.0 — NOT "option":"exalted", which filters
// strictly to Exalted-denominated listings).
//
// hintDiv / hintChaos seed tighter search brackets to minimize requests; pass
// 0 if unknown. onProgress, if non-nil, receives short human-readable status
// updates. All requests flow through c.SearchQuery so policySearch rate limits
// are honored automatically.
func (c *Client) ProbeTradeSiteRates(
	ctx context.Context,
	league string,
	hintDiv, hintChaos float64,
	onProgress func(string),
) (TradeSiteRates, error) {
	if league == "" {
		return TradeSiteRates{}, fmt.Errorf("league is required")
	}

	out := TradeSiteRates{
		League:      league,
		CheckedAtMs: time.Now().UnixMilli(),
	}

	emit := func(msg string) {
		if onProgress != nil {
			onProgress(msg)
		}
	}

	var errs []string

	emit("checking divine → exalt…")
	divRate, err := c.probeCurrencyRate(ctx, league, "divine", []int{1, 2}, hintDiv, 1, 2000)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		errs = append(errs, "divine: "+err.Error())
	} else {
		out.Divine = divRate
	}

	emit("checking chaos → exalt…")
	chaosRate, err := c.probeCurrencyRate(ctx, league, "chaos", []int{10, 20, 1}, hintChaos, 1, 300)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		errs = append(errs, "chaos: "+err.Error())
	} else {
		out.Chaos = chaosRate
	}

	if out.Divine == nil && out.Chaos == nil {
		return out, fmt.Errorf("trade-site rate check failed (%v)", errs)
	}
	out.CheckedAtMs = time.Now().UnixMilli()
	return out, nil
}

type probeAnchor struct {
	seller   string
	name     string
	typeLine string
	amount   int
}

func (c *Client) findProbeAnchor(ctx context.Context, league, currency string, targetAmts []int) (probeAnchor, error) {
	for _, amt := range targetAmts {
		seedQ := map[string]any{
			"status": map[string]any{"option": "securable"},
			"stats":  []any{map[string]any{"type": "and", "filters": []any{}}},
			"filters": map[string]any{
				"type_filters": map[string]any{
					"filters": map[string]any{
						"rarity": map[string]any{"option": "unique"},
					},
				},
				"trade_filters": map[string]any{
					"filters": map[string]any{
						"price": map[string]any{
							"min":    amt,
							"max":    amt,
							"option": currency,
						},
					},
				},
			},
		}
		rawQ, err := json.Marshal(seedQ)
		if err != nil {
			return probeAnchor{}, err
		}
		sr, err := c.SearchQuery(ctx, "poe2", league, rawQ, map[string]string{"price": "asc"})
		if err != nil {
			return probeAnchor{}, err
		}
		if len(sr.Result) == 0 {
			continue
		}

		// Fetch up to 10 candidates in a single batch call (1 fetch slot).
		ref := SearchRef{Realm: "poe2", League: league, Hash: sr.ID}
		items, err := c.FetchBatch(ctx, ref, sr.Result)
		if err != nil {
			return probeAnchor{}, err
		}

		checked := 0
		for _, it := range items {
			name := it.Item.Name
			typeLine := it.Item.TypeLine
			seller := it.Listing.Account.Name
			if name == "" || typeLine == "" || seller == "" {
				continue
			}
			if !strings.EqualFold(it.Listing.Price.Currency, currency) {
				continue
			}
			if math.Abs(it.Listing.Price.Amount-float64(amt)) > 0.001 {
				continue
			}
			// Verify seller+name+type isolates a single listing so the binary
			// search predicate (total >= 1) is strictly monotonic.
			total, err := c.probeCount(ctx, league, seller, name, typeLine, 0)
			if err != nil {
				return probeAnchor{}, err
			}
			checked++
			if total == 1 {
				return probeAnchor{
					seller:   seller,
					name:     name,
					typeLine: typeLine,
					amount:   amt,
				}, nil
			}
			if checked >= 3 {
				break
			}
		}
	}
	return probeAnchor{}, fmt.Errorf("no isolated %s listing found", currency)
}

func (c *Client) probeCount(ctx context.Context, league, seller, name, typeLine string, maxEx int) (int, error) {
	tf := map[string]any{
		"account": map[string]any{"input": seller},
	}
	if maxEx > 0 {
		// Omitting "option" selects Exalted Orb Equivalent on pathofexile2.com.
		tf["price"] = map[string]any{"max": maxEx}
	}
	q := map[string]any{
		"status": map[string]any{"option": "securable"},
		"name":   name,
		"type":   typeLine,
		"stats":  []any{map[string]any{"type": "and", "filters": []any{}}},
		"filters": map[string]any{
			"trade_filters": map[string]any{
				"filters": tf,
			},
		},
	}
	rawQ, err := json.Marshal(q)
	if err != nil {
		return 0, err
	}
	sr, err := c.SearchQuery(ctx, "poe2", league, rawQ, map[string]string{"price": "asc"})
	if err != nil {
		return 0, err
	}
	return sr.Total, nil
}

func (c *Client) probeCurrencyRate(
	ctx context.Context,
	league, currency string,
	targetAmts []int,
	hintPerUnit float64,
	absMinPerUnit, absMaxPerUnit int,
) (*TradeSiteRate, error) {
	anchor, err := c.findProbeAnchor(ctx, league, currency, targetAmts)
	if err != nil {
		return nil, err
	}

	absLo := absMinPerUnit * anchor.amount
	absHi := absMaxPerUnit * anchor.amount
	if absLo < 1 {
		absLo = 1
	}

	// Start with a tight bracket around hintPerUnit if available, widening if
	// the true rate falls outside.
	lo := absLo - 1 // known total == 0 (exclusive lower bound)
	hi := absHi     // candidate known total >= 1 (inclusive upper bound)
	if hintPerUnit > 0 {
		guess := hintPerUnit * float64(anchor.amount)
		loTry := int(math.Floor(guess * 0.6))
		hiTry := int(math.Ceil(guess * 1.5))
		if loTry < absLo {
			loTry = absLo
		}
		if hiTry > absHi {
			hiTry = absHi
		}
		if hiTry > loTry {
			lo = loTry - 1
			hi = hiTry
		}
	}

	// Confirm upper bound matches the listing (widen if hint was too low).
	hiOK := false
	for tries := 0; tries < 3; tries++ {
		tot, err := c.probeCount(ctx, league, anchor.seller, anchor.name, anchor.typeLine, hi)
		if err != nil {
			return nil, err
		}
		if tot >= 1 {
			hiOK = true
			break
		}
		if hi >= absHi {
			break
		}
		lo = hi
		hi *= 2
		if hi > absHi {
			hi = absHi
		}
	}
	if !hiOK {
		return nil, fmt.Errorf("listing disappeared or exceeded max bound %d ex", hi)
	}

	// Confirm lower bound misses (shrink if hint was too high).
	if lo >= 1 {
		for tries := 0; tries < 3; tries++ {
			tot, err := c.probeCount(ctx, league, anchor.seller, anchor.name, anchor.typeLine, lo)
			if err != nil {
				return nil, err
			}
			if tot == 0 {
				break
			}
			hi = lo
			lo = lo / 2
			if lo < 1 {
				lo = 0
				break
			}
		}
	}

	// Binary search until bracket width is <= 2 ex (<= 0.2 ex/chaos for 10c).
	tol := 2
	for hi-lo > tol {
		mid := lo + (hi-lo)/2
		tot, err := c.probeCount(ctx, league, anchor.seller, anchor.name, anchor.typeLine, mid)
		if err != nil {
			return nil, err
		}
		if tot >= 1 {
			hi = mid
		} else {
			lo = mid
		}
	}

	lowPerUnit := float64(lo+1) / float64(anchor.amount)
	highPerUnit := float64(hi) / float64(anchor.amount)
	if lowPerUnit > highPerUnit {
		lowPerUnit = highPerUnit
	}
	val := (lowPerUnit + highPerUnit) / 2
	return &TradeSiteRate{
		Value: math.Round(val*100) / 100,
		Low:   math.Round(lowPerUnit*100) / 100,
		High:  math.Round(highPerUnit*100) / 100,
	}, nil
}
