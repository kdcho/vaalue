package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kdcho/vaalue/internal/api"
)

func TestClientGetSnapshotAndTrend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/poe2/Leagues":
			_, _ = w.Write([]byte(`[
				{"Value":"Standard","ShortName":"standard","IsCurrent":false,"DivinePrice":30,"ChaosDivinePrice":30},
				{"Value":"Conquerors of Wraeclast","ShortName":"conquerors","IsCurrent":true,"DivinePrice":200,"ChaosDivinePrice":30},
				{"Value":"HC Conquerors of Wraeclast","ShortName":"conquerorshc","IsCurrent":true,"DivinePrice":50,"ChaosDivinePrice":20}
			]`))
		case strings.Contains(r.URL.Path, "/Uniques/ByCategory"):
			cat := r.URL.Query().Get("category")
			if cat == "weapon" {
				_, _ = w.Write([]byte(`{"CurrentPage":1,"Pages":1,"Total":2,"Items":[
					{
						"UniqueItemId":10,
						"Name":"Belmund's Bane",
						"Type":"Winged Dagger",
						"CategoryApiId":"weapon",
						"IconUrl":"https://web.poecdn.com/icon.png",
						"CurrentPrice":60.0,
						"CurrentQuantity":42,
						"PriceLogs":[
							null,
							{"Price":50.0,"Time":"2026-12-15T00:00:00Z","Quantity":40},
							{"Price":40.0,"Time":"2026-12-13T00:00:00Z","Quantity":20}
						],
						"ItemMetadata":{"implicit_mods":["Chain +1"],"explicit_mods":["(200-300)% phys"]}
					},
					{
						"UniqueItemId":99,
						"Name":"INCOMPLETE",
						"Type":"Dull Hatchet",
						"CategoryApiId":"weapon",
						"CurrentPrice":15.0,
						"CurrentQuantity":1
					}
				]}`))
				return
			}
			_, _ = w.Write([]byte(`{"CurrentPage":1,"Pages":1,"Total":0,"Items":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := NewClient()
	c.SetBaseURL(srv.URL)

	snap, err := c.GetSnapshot(context.Background(), "", false)
	if err != nil {
		t.Fatalf("GetSnapshot: %v", err)
	}
	if snap.League != "Conquerors of Wraeclast" {
		t.Fatalf("league = %q, want Conquerors of Wraeclast", snap.League)
	}
	if len(snap.Uniques) != 1 {
		t.Fatalf("uniques len = %d, want 1 (INCOMPLETE must be filtered out)", len(snap.Uniques))
	}
	u := snap.Uniques[0]
	if u.Name != "Belmund's Bane" || u.PriceChaos != 1800 || u.PriceExalt != 12000 || u.Quantity != 42 {
		t.Fatalf("unexpected unique values: %+v", u)
	}
	if !u.HasTrend || math.Abs(u.ChangePct-50.0) > 0.01 {
		t.Fatalf("expected +50%% trend (40 -> 60), got hasTrend=%v pct=%.2f", u.HasTrend, u.ChangePct)
	}
	if len(u.History) != 3 || u.History[0] != 40 || u.History[1] != 50 || u.History[2] != 60 {
		t.Fatalf("expected chronological history [40 50 60], got %v", u.History)
	}
}

func TestUniqueTradeURLRoundTripsWithDecodeQueryHash(t *testing.T) {
	rawURL, err := UniqueTradeURL("Conquerors of Wraeclast", "Belmund's Bane", "Winged Dagger", 56.25, 25, 30.5)
	if err != nil {
		t.Fatalf("UniqueTradeURL: %v", err)
	}
	ref, err := api.ParseSearchURL(rawURL)
	if err != nil {
		t.Fatalf("ParseSearchURL(%q): %v", rawURL, err)
	}
	if ref.League != "Conquerors of Wraeclast" {
		t.Fatalf("league = %q", ref.League)
	}
	decoded, ok := api.DecodeQueryHash(ref.Hash)
	if !ok {
		t.Fatalf("DecodeQueryHash failed for %q", ref.Hash)
	}
	var q map[string]any
	if err := json.Unmarshal(decoded, &q); err != nil {
		t.Fatalf("unmarshal decoded query: %v", err)
	}
	if q["name"] != "Belmund's Bane" || q["type"] != "Winged Dagger" {
		t.Fatalf("decoded query missing name/type: %s", string(decoded))
	}
	// 56.25 * 0.75 = 42.1875 -> floored to 42 div
	if !strings.Contains(string(decoded), `"option":"divine"`) || !strings.Contains(string(decoded), `"max":42`) {
		t.Fatalf("expected divine max 42 in %s", string(decoded))
	}

	// Sub-divine item should convert to Chaos Orbs (0.5 div * 0.8 = 0.4 div * 30 = 12 chaos).
	subURL, err := UniqueTradeURL("Conquerors of Wraeclast", "Drillneck", "Penetrating Quiver", 0.5, 20, 30)
	if err != nil {
		t.Fatalf("UniqueTradeURL(sub-div): %v", err)
	}
	subRef, err := api.ParseSearchURL(subURL)
	if err != nil {
		t.Fatalf("ParseSearchURL(sub): %v", err)
	}
	subDec, ok := api.DecodeQueryHash(subRef.Hash)
	if !ok {
		t.Fatalf("DecodeQueryHash(sub) failed")
	}
	if !strings.Contains(string(subDec), `"option":"chaos"`) || !strings.Contains(string(subDec), `"max":12`) {
		t.Fatalf("expected chaos max 12 in %s", string(subDec))
	}
}

func TestAllBasePresetsEncodeValidTradeURLs(t *testing.T) {
	presets := BasePresets()
	if len(presets) < 10 {
		t.Fatalf("expected at least 10 curated presets, got %d", len(presets))
	}
	seen := map[string]bool{}
	for _, p := range presets {
		if seen[p.ID] {
			t.Fatalf("duplicate preset id %q", p.ID)
		}
		seen[p.ID] = true

		u, err := PresetTradeURL("Conquerors of Wraeclast", p.ID, 5)
		if err != nil {
			t.Fatalf("PresetTradeURL(%s): %v", p.ID, err)
		}
		ref, err := api.ParseSearchURL(u)
		if err != nil {
			t.Fatalf("ParseSearchURL(%s): %v", p.ID, err)
		}
		raw, ok := api.DecodeQueryHash(ref.Hash)
		if !ok {
			t.Fatalf("DecodeQueryHash failed for preset %s", p.ID)
		}
		if !strings.Contains(string(raw), `"securable"`) || !strings.Contains(string(raw), `"max":5`) {
			t.Fatalf("preset %s missing securable or max price: %s", p.ID, string(raw))
		}
	}
}

func TestClientGetRates(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/poe2/Leagues":
			_, _ = w.Write([]byte(`[
				{"Value":"Conquerors of Wraeclast","ShortName":"conquerors","IsCurrent":true,"DivinePrice":240,"ChaosDivinePrice":30}
			]`))
		case strings.Contains(r.URL.Path, "/Currencies/ByCategory"):
			hits++
			_, _ = w.Write([]byte(`{"Items":[
				{"ApiId":"divine","Text":"Divine Orb","CurrentPrice":240,"IconUrl":"https://web.poecdn.com//gen/div.png"},
				{"ApiId":"chaos","Text":"Chaos Orb","CurrentPrice":8,"ItemMetadata":{"icon":"https://web.poecdn.com/gen/chaos.png"}},
				{"ApiId":"exalted","Text":"Exalted Orb","CurrentPrice":1,"IconUrl":"https://web.poecdn.com//gen/ex.png"},
				{"ApiId":"chance","Text":"Orb of Chance","CurrentPrice":30,"IconUrl":"https://web.poecdn.com//gen/chance.png"}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := NewClient()
	c.SetBaseURL(srv.URL)

	rates, err := c.GetRates(context.Background(), "", false)
	if err != nil {
		t.Fatalf("GetRates: %v", err)
	}
	if rates.League != "Conquerors of Wraeclast" {
		t.Fatalf("league = %q", rates.League)
	}
	if math.Abs(rates.ExaltPerDiv-240) > 0.01 ||
		math.Abs(rates.ChaosPerDiv-30) > 0.01 ||
		math.Abs(rates.ChancePerDiv-8) > 0.01 ||
		math.Abs(rates.ExaltPerChaos-8) > 0.01 ||
		math.Abs(rates.ExaltPerChance-30) > 0.01 ||
		math.Abs(rates.ChaosPerChance-3.75) > 0.01 {
		t.Fatalf("unexpected rates: %+v", rates)
	}
	if rates.DivineIcon != "https://web.poecdn.com/gen/div.png" || rates.ChaosIcon != "https://web.poecdn.com/gen/chaos.png" {
		t.Fatalf("unexpected icons: div=%q chaos=%q", rates.DivineIcon, rates.ChaosIcon)
	}

	// Second call without forceRefresh should hit cache.
	if _, err := c.GetRates(context.Background(), "", false); err != nil {
		t.Fatalf("GetRates(cached): %v", err)
	}
	if hits != 1 {
		t.Fatalf("expected 1 network fetch (cached), got %d", hits)
	}

	// Force refresh hits server again.
	if _, err := c.GetRates(context.Background(), "", true); err != nil {
		t.Fatalf("GetRates(force): %v", err)
	}
	if hits != 2 {
		t.Fatalf("expected 2 network fetches after forceRefresh, got %d", hits)
	}
}

func TestClientGetRatesFromExchangeDigest(t *testing.T) {
	nowUnix := time.Now().UTC().Unix()
	baseHour := nowUnix - (nowUnix % 3600)
	prevHour := baseHour - 3600

	digestHits := 0
	iconHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == fmt.Sprintf("/api/currency-exchange/poe2/%d", baseHour):
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == fmt.Sprintf("/api/currency-exchange/poe2/%d", prevHour):
			digestHits++
			_, _ = w.Write([]byte(`{"next_change_id":1,"markets":[
				{"league":"Early Access","market_pair":["Metadata/Items/Currency/CurrencyModValues","Metadata/Items/Currency/CurrencyAddModToRare"],"volume_traded":{"Metadata/Items/Currency/CurrencyModValues":1,"Metadata/Items/Currency/CurrencyAddModToRare":999}},
				{"league":"Conquerors of Wraeclast","market_pair":["Metadata/Items/Currency/CurrencyModValues","Metadata/Items/Currency/CurrencyAddModToRare"],"volume_traded":{"Metadata/Items/Currency/CurrencyModValues":100,"Metadata/Items/Currency/CurrencyAddModToRare":32500},"lowest_ratio":{"Metadata/Items/Currency/CurrencyModValues":1,"Metadata/Items/Currency/CurrencyAddModToRare":300},"highest_ratio":{"Metadata/Items/Currency/CurrencyModValues":1,"Metadata/Items/Currency/CurrencyAddModToRare":350}},
				{"league":"Conquerors of Wraeclast","market_pair":["Metadata/Items/Currency/CurrencyRerollRare","Metadata/Items/Currency/CurrencyModValues"],"volume_traded":{"Metadata/Items/Currency/CurrencyRerollRare":2600,"Metadata/Items/Currency/CurrencyModValues":100},"lowest_ratio":{"Metadata/Items/Currency/CurrencyRerollRare":25,"Metadata/Items/Currency/CurrencyModValues":1},"highest_ratio":{"Metadata/Items/Currency/CurrencyRerollRare":28,"Metadata/Items/Currency/CurrencyModValues":1}},
				{"league":"Conquerors of Wraeclast","market_pair":["Metadata/Items/Currency/CurrencyRerollRare","Metadata/Items/Currency/CurrencyAddModToRare"],"volume_traded":{"Metadata/Items/Currency/CurrencyRerollRare":1000,"Metadata/Items/Currency/CurrencyAddModToRare":13500},"lowest_ratio":{"Metadata/Items/Currency/CurrencyRerollRare":1,"Metadata/Items/Currency/CurrencyAddModToRare":11},"highest_ratio":{"Metadata/Items/Currency/CurrencyRerollRare":1,"Metadata/Items/Currency/CurrencyAddModToRare":15}},
				{"league":"Conquerors of Wraeclast","market_pair":["Metadata/Items/Currency/CurrencyModValues","Metadata/Items/Currency/CurrencyUpgradeRandomly"],"volume_traded":{"Metadata/Items/Currency/CurrencyModValues":100,"Metadata/Items/Currency/CurrencyUpgradeRandomly":2000},"lowest_ratio":{"Metadata/Items/Currency/CurrencyModValues":1,"Metadata/Items/Currency/CurrencyUpgradeRandomly":18},"highest_ratio":{"Metadata/Items/Currency/CurrencyModValues":1,"Metadata/Items/Currency/CurrencyUpgradeRandomly":22}}
			]}`))
		case strings.Contains(r.URL.Path, "/Currencies/ByCategory"):
			iconHits++
			_, _ = w.Write([]byte(`{"Items":[
				{"ApiId":"divine","CurrentPrice":370,"ItemMetadata":{"icon":"https://web.poecdn.com/gen/div.png"}},
				{"ApiId":"chaos","CurrentPrice":13.5,"ItemMetadata":{"icon":"https://web.poecdn.com/gen/chaos.png"}},
				{"ApiId":"exalted","CurrentPrice":1,"ItemMetadata":{"icon":"https://web.poecdn.com/gen/ex.png"}},
				{"ApiId":"chance","CurrentPrice":16,"ItemMetadata":{"icon":"https://web.poecdn.com/gen/chance.png"}}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := NewClient()
	c.SetBaseURL(srv.URL)
	c.SetExchangeBaseURL(srv.URL)

	rates, err := c.GetRates(context.Background(), "", false)
	if err != nil {
		t.Fatalf("GetRates: %v", err)
	}
	if rates.Source != "web.poecdn.com" {
		t.Fatalf("source = %q, want web.poecdn.com", rates.Source)
	}
	if rates.League != "Conquerors of Wraeclast" {
		t.Fatalf("league = %q", rates.League)
	}
	if math.Abs(rates.ExaltPerDiv-325) > 0.01 ||
		math.Abs(rates.ChaosPerDiv-26) > 0.01 ||
		math.Abs(rates.ChancePerDiv-20) > 0.01 ||
		math.Abs(rates.ExaltPerChaos-13.5) > 0.01 {
		t.Fatalf("expected direct digest ratios (325/26/20/13.5), got %+v", rates)
	}
	if rates.DivExRange != "300–350" || rates.ChaosExRange != "11–15" {
		t.Fatalf("unexpected ranges: div=%q chaos=%q", rates.DivExRange, rates.ChaosExRange)
	}
	if rates.DivineIcon != "https://web.poecdn.com/gen/div.png" || rates.DigestHourMs != prevHour*1000 {
		t.Fatalf("unexpected icons/digestHour: %+v", rates)
	}

	// Subsequent non-forced call stays on hourly cache without hitting CDN or icons.
	if _, err := c.GetRates(context.Background(), "", false); err != nil {
		t.Fatalf("GetRates(cached): %v", err)
	}
	if digestHits != 1 || iconHits != 1 {
		t.Fatalf("expected cached hit (1 digest, 1 icon), got digest=%d icon=%d", digestHits, iconHits)
	}
}
