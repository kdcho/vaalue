package pricecheck

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/market"
)

// PriceBucket is one bar in the price-cluster histogram.
type PriceBucket struct {
	Label      string  `json:"label"`
	Currency   string  `json:"currency"`
	Amount     float64 `json:"amount"`
	ValueDiv   float64 `json:"valueDiv"`
	Count      int     `json:"count"`
	HasOutlier bool    `json:"hasOutlier,omitempty"`
}

// ValuationSummary is the smart pricing estimate computed across fetched listings.
type ValuationSummary struct {
	SampleCount        int           `json:"sampleCount"`
	CleanCount         int           `json:"cleanCount"`
	OutlierCount       int           `json:"outlierCount"`
	InstantBuyoutCount int           `json:"instantBuyoutCount"`
	InPersonCount      int           `json:"inPersonCount"`
	EstimatedDiv       float64       `json:"estimatedDiv"`
	EstimatedChaos     float64       `json:"estimatedChaos"`
	EstimatedExalt     float64       `json:"estimatedExalt"`
	PrimaryDisplay     string        `json:"primaryDisplay"`
	SecondaryDisplay   string        `json:"secondaryDisplay"`
	RangeDisplay       string        `json:"rangeDisplay"`
	Confidence         string        `json:"confidence"` // "high", "medium", "low", "none"
	MedianFee          int           `json:"medianFee"`
	FormattedMedianFee string        `json:"formattedMedianFee"`
	Histogram          []PriceBucket `json:"histogram"`
}

// ComputeValuation normalizes listing prices, flags price-fixer outliers,
// computes trimmed median & P25-P75 spread, and builds price cluster buckets.
func ComputeValuation(listings []ListingDTO, rates *market.ExchangeRates) ValuationSummary {
	sum := ValuationSummary{
		SampleCount: len(listings),
		Confidence:  "none",
	}
	if len(listings) == 0 {
		return sum
	}

	// Count buyout vs in-person and collect fees.
	var fees []int
	for i := range listings {
		if listings[i].InstantBuyout {
			sum.InstantBuyoutCount++
		} else {
			sum.InPersonCount++
		}
		if listings[i].Fee > 0 {
			fees = append(fees, listings[i].Fee)
		}
	}
	if len(fees) > 0 {
		sort.Ints(fees)
		sum.MedianFee = fees[len(fees)/2]
		sum.FormattedMedianFee = api.FormatFee(sum.MedianFee)
	}

	// Gather normalized Divine prices for valid priced listings.
	type entry struct {
		idx      int
		div      float64
		seller   string
		stale    bool
	}
	var all []entry
	for i := range listings {
		l := &listings[i]
		if l.PriceDiv <= 0 {
			continue
		}
		all = append(all, entry{
			idx:     i,
			div:     l.PriceDiv,
			seller:  strings.ToLower(strings.TrimSpace(l.Seller)),
			stale:   !l.InstantBuyout && l.AgeSeconds > 7*24*3600,
		})
	}
	if len(all) == 0 {
		return sum
	}

	// Compute raw P25 across listings to spot extreme lowball price-fixers.
	rawVals := make([]float64, 0, len(all))
	for _, e := range all {
		rawVals = append(rawVals, e.div)
	}
	sort.Float64s(rawVals)
	p25 := percentile(rawVals, 0.25)

	chaosPerDiv, exaltPerDiv := effectiveRates(rates)
	// Minimum absolute gap (~10 chaos) before an Instant Buyout is considered an
	// extreme lowball outlier; tiny 1c vs 2c differences on cheap buyouts are real
	// buyable listings, not price-fixers.
	minBuyoutGapDiv := 10.0 / chaosPerDiv

	// Deduplicate repeated listings by the same seller for median math, and flag
	// genuine outliers (extreme lowballs, stale in-person listings).
	seenSeller := map[string]bool{}
	var cleanVals []float64
	for _, e := range all {
		l := &listings[e.idx]
		var reasons []string
		if len(rawVals) >= 5 && p25 > 0 {
			if l.InstantBuyout {
				if e.div < p25*0.35 && (p25-e.div) >= minBuyoutGapDiv {
					reasons = append(reasons, "low outlier")
				}
			} else if e.div < p25*0.55 {
				reasons = append(reasons, "low outlier")
			}
		}
		if e.stale {
			reasons = append(reasons, "stale (>7d)")
		}

		isDupSeller := e.seller != "" && seenSeller[e.seller]
		if e.seller != "" {
			seenSeller[e.seller] = true
		}
		// Only brand a duplicate seller as an outlier if it's an underpriced
		// In-Person listing (classic price-fixer spam); normal market-price
		// Buyout copies are silently deduplicated from the median without a red tag.
		if isDupSeller && !l.InstantBuyout && e.div < p25 {
			reasons = append(reasons, "same seller")
		}

		if len(reasons) > 0 {
			l.Outlier = true
			l.OutlierReason = strings.Join(reasons, ", ")
			sum.OutlierCount++
		} else if !isDupSeller {
			cleanVals = append(cleanVals, e.div)
		}
	}

	// If every single listing was marked (e.g. all same seller), fall back to rawVals.
	if len(cleanVals) == 0 {
		cleanVals = rawVals
	}
	sort.Float64s(cleanVals)
	sum.CleanCount = len(cleanVals)

	medDiv := percentile(cleanVals, 0.50)
	loDiv := percentile(cleanVals, 0.25)
	hiDiv := percentile(cleanVals, 0.75)

	sum.EstimatedDiv = round4(medDiv)
	sum.EstimatedChaos = round1(medDiv * chaosPerDiv)
	sum.EstimatedExalt = round1(medDiv * exaltPerDiv)
	sum.PrimaryDisplay, sum.SecondaryDisplay = formatEstimate(medDiv, chaosPerDiv, exaltPerDiv)
	if len(cleanVals) >= 2 && hiDiv > loDiv*1.03 {
		loStr, _ := formatEstimate(loDiv, chaosPerDiv, exaltPerDiv)
		hiStr, _ := formatEstimate(hiDiv, chaosPerDiv, exaltPerDiv)
		sum.RangeDisplay = fmt.Sprintf("%s – %s", loStr, hiStr)
	}

	switch {
	case len(cleanVals) >= 6:
		sum.Confidence = "high"
	case len(cleanVals) >= 3:
		sum.Confidence = "medium"
	default:
		sum.Confidence = "low"
	}

	sum.Histogram = buildHistogram(listings)
	return sum
}

func buildHistogram(listings []ListingDTO) []PriceBucket {
	type key struct {
		cur string
		amt float64
	}
	buckets := map[key]*PriceBucket{}
	for _, l := range listings {
		if l.PriceAmount <= 0 || l.PriceCurrency == "" {
			continue
		}
		amt := l.PriceAmount
		if amt >= 10 {
			amt = math.Round(amt)
		} else {
			amt = math.Round(amt*10) / 10
		}
		k := key{cur: l.PriceCurrency, amt: amt}
		b := buckets[k]
		if b == nil {
			b = &PriceBucket{
				Label:    fmt.Sprintf("%g %s", amt, shortCurrency(l.PriceCurrency)),
				Currency: l.PriceCurrency,
				Amount:   amt,
				ValueDiv: l.PriceDiv,
			}
			buckets[k] = b
		}
		b.Count++
		if l.Outlier {
			b.HasOutlier = true
		}
	}
	out := make([]PriceBucket, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ValueDiv != out[j].ValueDiv {
			return out[i].ValueDiv < out[j].ValueDiv
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// ConvertPriceToDiv normalizes an API listing price to Divines, Chaos, and Exalts.
func ConvertPriceToDiv(p api.Price, rates *market.ExchangeRates) (div, chaos, exalt float64) {
	if p.Amount <= 0 {
		return 0, 0, 0
	}
	chaosPerDiv, exaltPerDiv := effectiveRates(rates)
	chancePerDiv := 0.0
	if rates != nil && rates.ChancePerDiv > 0 {
		chancePerDiv = rates.ChancePerDiv
	}

	cur := strings.ToLower(strings.TrimSpace(p.Currency))
	switch cur {
	case "divine", "div":
		div = p.Amount
	case "chaos", "c":
		div = p.Amount / chaosPerDiv
	case "exalted", "exalt", "ex":
		div = p.Amount / exaltPerDiv
	case "chance":
		if chancePerDiv > 0 {
			div = p.Amount / chancePerDiv
		} else {
			div = p.Amount / chaosPerDiv
		}
	case "mirror":
		div = p.Amount * 500
	case "annul":
		div = (p.Amount * 4) / chaosPerDiv
	case "alch", "alchemy", "regal", "vaal", "aug", "transmute":
		div = (p.Amount * 0.25) / exaltPerDiv
	default:
		// Unknown currency: avoid bogus Divine conversion, treat conservatively as Exalted-scale.
		div = p.Amount / exaltPerDiv
	}
	return div, div * chaosPerDiv, div * exaltPerDiv
}

func effectiveRates(rates *market.ExchangeRates) (chaosPerDiv, exaltPerDiv float64) {
	chaosPerDiv = 50
	exaltPerDiv = 150
	if rates != nil {
		if rates.ChaosPerDiv > 0 {
			chaosPerDiv = rates.ChaosPerDiv
		}
		if rates.ExaltPerDiv > 0 {
			exaltPerDiv = rates.ExaltPerDiv
		}
	}
	return chaosPerDiv, exaltPerDiv
}

func formatEstimate(div, chaosPerDiv, exaltPerDiv float64) (primary, secondary string) {
	if div >= 0.85 {
		primary = fmt.Sprintf("%.1f div", div)
		if div >= 10 {
			primary = fmt.Sprintf("%.0f div", math.Round(div))
		}
		secondary = fmt.Sprintf("~%.0f chaos", math.Round(div*chaosPerDiv))
		return primary, secondary
	}
	chaos := div * chaosPerDiv
	ex := div * exaltPerDiv
	if chaos >= 1.5 {
		return fmt.Sprintf("%.0f chaos", math.Round(chaos)), fmt.Sprintf("~%.0f ex", math.Round(ex))
	}
	exDisplay := math.Round(ex)
	if exDisplay < 1 && ex > 0 {
		return fmt.Sprintf("%.1f ex", ex), fmt.Sprintf("%.3f div", div)
	}
	if div >= 0.01 {
		return fmt.Sprintf("%.0f ex", math.Max(1, exDisplay)), fmt.Sprintf("%.2f div", div)
	}
	return fmt.Sprintf("%.0f ex", math.Max(1, exDisplay)), fmt.Sprintf("%.3f div", div)
}

func shortCurrency(cur string) string {
	switch strings.ToLower(strings.TrimSpace(cur)) {
	case "divine":
		return "div"
	case "chaos":
		return "c"
	case "exalted":
		return "ex"
	case "chance":
		return "chance"
	case "annul":
		return "annul"
	case "vaal":
		return "vaal"
	case "regal":
		return "regal"
	case "mirror":
		return "mirror"
	default:
		return cur
	}
}

func formatAge(indexed string, now time.Time) (label string, ageSec int64) {
	if indexed == "" {
		return "—", 0
	}
	t, err := time.Parse(time.RFC3339, indexed)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, indexed)
		if err != nil {
			return "—", 0
		}
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	ageSec = int64(d.Seconds())
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds())), ageSec
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes())), ageSec
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours())), ageSec
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24)), ageSec
	}
}

func percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
