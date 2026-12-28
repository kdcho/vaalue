package pricecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/itemparse"
	"github.com/kdcho/vaalue/internal/market"
	"github.com/kdcho/vaalue/internal/tradedata"
)

const sampleRareRing = `Item Class: Rings
Rarity: Rare
Havoc Coil
Breach Ring
--------
Item Level: 82
--------
{ Prefix Modifier "Vigorous" (Tier: 1) — Life }
+84(80-89) to maximum Life
{ Suffix Modifier "of the Furnace" (Tier: 1) — Elemental, Fire, Resistance }
+40(36-41)% to Fire Resistance
{ Suffix Modifier "of the Walrus" (Tier: 2) — Elemental, Cold, Resistance }
+34(31-35)% to Cold Resistance
{ Suffix Modifier "of the Tempest" (Tier: 2) — Elemental, Lightning, Resistance }
+33(31-35)% to Lightning Resistance
`

func TestPriceCheckEndToEndCacheValuationAndHoverDiff(t *testing.T) {
	var searchCalls, fetchCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/api/trade/search/") {
			searchCalls++
			_, _ = w.Write([]byte(`{"id":"q999","total":12,"result":["id1","id2","id3","id4","id5","id6","id7","id8","id9","id10","id11","id12"]}`))
			return
		}
		if strings.Contains(r.URL.Path, "/api/trade/fetch/") {
			fetchCalls++
			if strings.Contains(r.URL.Path, "id11") {
				_, _ = w.Write([]byte(`{"result":[{"id":"id11","listing":{"method":"psapi","fee":2000,"price":{"type":"~b/o","amount":6,"currency":"divine"},"account":{"name":"S11"}},"item":{"name":"Extra","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":82}}]}`))
				return
			}
			// 6 listings: 1 extreme lowball outlier (1 div), 1 duplicate seller, 4 clean (4-5 div).
			_, _ = w.Write([]byte(`{"result":[
				{"id":"id1","listing":{"method":"psapi","fee":1200,"price":{"type":"~b/o","amount":1,"currency":"divine"},"account":{"name":"Fixer#1"}},"item":{"name":"Cheap","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":81,"explicitMods":[{"description":"+90 to maximum [Life|Life]","hash":"explicit.stat_3299347043","mods":[{"tier":"P1"}]},{"description":"+35% to Fire Resistance","hash":"explicit.stat_3372524247"},{"description":"+22 to Strength"}]}},
				{"id":"id2","listing":{"method":"psapi","fee":1400,"price":{"type":"~b/o","amount":4,"currency":"divine"},"account":{"name":"Fair#2"}},"item":{"name":"Fair","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":82}},
				{"id":"id3","listing":{"method":"psapi","fee":1500,"price":{"type":"~b/o","amount":4,"currency":"divine"},"account":{"name":"Fair#2"}},"item":{"name":"DupSeller","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":82}},
				{"id":"id4","listing":{"method":"psapi","fee":1600,"price":{"type":"~b/o","amount":4.5,"currency":"divine"},"account":{"name":"Seller#4"}},"item":{"name":"Mid","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":82}},
				{"id":"id5","listing":{"method":"psapi","fee":1800,"price":{"type":"~b/o","amount":5,"currency":"divine"},"account":{"name":"Seller#5"}},"item":{"name":"High","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":82}},
				{"id":"id6","listing":{"method":"psapi","fee":1900,"price":{"type":"~b/o","amount":5,"currency":"divine"},"account":{"name":"Seller#6"}},"item":{"name":"High2","typeLine":"Breach Ring","baseType":"Breach Ring","rarity":"Rare","ilvl":82}}
			]}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	client := api.NewClient("ua")
	client.SetBaseURL(srv.URL)
	td := tradedata.NewStore("")
	histPath := filepath.Join(t.TempDir(), "history.json")
	svc := NewService(client, td, nil, histPath, true)
	svc.Configure("Conquerors of Wraeclast", "securable", 15, true, true)

	prep, err := svc.PrepareFromClipboard(context.Background(), sampleRareRing)
	if err != nil {
		t.Fatalf("PrepareFromClipboard: %v", err)
	}
	if prep.TradeURL == "" {
		t.Errorf("expected pre-encoded TradeURL")
	}

	// Verify pseudo Total Ele Res (40+34+33 = 107) and T1 Life were auto-enabled.
	var hasPseudo, hasLife bool
	for _, sf := range prep.Spec.StatFilters {
		if sf.IsPseudo && sf.Enabled && sf.Value == 107 {
			hasPseudo = true
		}
		if !sf.IsPseudo && sf.Enabled && strings.Contains(sf.Text, "maximum Life") {
			hasLife = true
		}
	}
	if !hasPseudo || !hasLife {
		t.Fatalf("expected pseudo ele res + T1 life auto-enabled, got %+v", prep.Spec.StatFilters)
	}

	// Execute live query.
	res, err := svc.ExecuteQuery(context.Background(), prep.Spec)
	if err != nil {
		t.Fatalf("ExecuteQuery: %v", err)
	}
	if searchCalls != 1 || fetchCalls != 1 {
		t.Fatalf("expected 1 search + 1 batched fetch, got search=%d fetch=%d", searchCalls, fetchCalls)
	}
	if res.FromCache || !res.HasMore {
		t.Fatalf("expected FromCache=false HasMore=true, got %+v", res)
	}
	// Outlier detection: Fixer#1 (1 div < 0.35*4 and gap >= 10c) = 1 outlier;
	// Fair#2's second 4 div Instant Buyout is silently deduplicated from the median
	// without being falsely tagged as a red outlier.
	if res.Valuation.OutlierCount != 1 {
		t.Errorf("OutlierCount = %d, want 1", res.Valuation.OutlierCount)
	}
	if res.Valuation.CleanCount != 4 {
		t.Errorf("CleanCount = %d, want 4 (same-seller buyout deduplicated)", res.Valuation.CleanCount)
	}
	// Clean median over [4, 4.5, 5, 5] = 4.75 div.
	if res.Valuation.EstimatedDiv < 4.5 || res.Valuation.EstimatedDiv > 5.0 {
		t.Errorf("EstimatedDiv = %.2f, want ~4.75", res.Valuation.EstimatedDiv)
	}

	// Verify hover CompareCard roll diff on first listing:
	// +90 Life vs our +84 -> higher (+6)
	// +35% Fire Res vs our +40% -> lower (-5%)
	// +22 to Strength -> extra
	card := res.Listings[0].Card
	if len(card.Mods) != 3 {
		t.Fatalf("expected 3 compared mods, got %+v", card.Mods)
	}
	if card.Mods[0].MatchState != "higher" || card.Mods[0].DeltaText != "+6" {
		t.Errorf("life diff wrong: %+v", card.Mods[0])
	}
	if card.Mods[1].MatchState != "lower" || card.Mods[1].DeltaText != "-5%" {
		t.Errorf("fire res diff wrong: %+v", card.Mods[1])
	}
	if card.Mods[2].MatchState != "extra" {
		t.Errorf("strength should be extra: %+v", card.Mods[2])
	}
	if len(card.MissingFromListed) != 2 {
		t.Errorf("expected 2 missing mods (cold + lightning res), got %v", card.MissingFromListed)
	}

	// Second identical ExecuteQuery hits 60s cache (0 extra network calls!).
	res2, err := svc.ExecuteQuery(context.Background(), prep.Spec)
	if err != nil {
		t.Fatalf("cached ExecuteQuery: %v", err)
	}
	if !res2.FromCache || searchCalls != 1 || fetchCalls != 1 {
		t.Errorf("expected cache hit with 0 extra calls, got fromCache=%v search=%d fetch=%d", res2.FromCache, searchCalls, fetchCalls)
	}

	// Verify history recorded the item.
	hist := svc.History().Summary()
	if hist.TotalItems != 1 || hist.TotalDiv <= 0 {
		t.Errorf("unexpected history summary: %+v", hist)
	}

	// Test helper mutations.
	relaxed := RelaxSpec(prep.Spec, 20)
	dropped, ok := DropWeakestMod(relaxed)
	if !ok {
		t.Errorf("DropWeakestMod should disable one enabled stat")
	}
	clean := CleanBaseSpec(dropped)
	if !clean.UseBaseType || clean.RarityFilter != "nonunique" {
		t.Errorf("CleanBaseSpec wrong: %+v", clean)
	}
}

func TestSubDivineExaltValuationPrecision(t *testing.T) {
	// Reproduces the Radiant Grief (3ex, 4ex, 8x 5ex) and Black Sun Crest (1ex)
	// rounding bug where round2(PriceDiv) turned 5ex into 6ex and 1ex into 0.
	rates := &market.ExchangeRates{
		ChaosPerDiv: 80,
		ExaltPerDiv: 275,
	}
	mkListing := func(amt float64, seller string) ListingDTO {
		r := api.Result{
			ID: seller,
			Listing: api.Listing{
				Method:       "psapi",
				Fee:          5202,
				Price:        api.Price{Type: "~b/o", Amount: amt, Currency: "exalted"},
				Account:      api.Account{Name: seller},
			},
		}
		return BuildListingDTO(r, nil, nil, rates, time.Now())
	}

	listings := []ListingDTO{
		mkListing(3, "s1"),
		mkListing(4, "s2"),
		mkListing(5, "s3"),
		mkListing(5, "s4"),
		mkListing(5, "s5"),
		mkListing(5, "s6"),
		mkListing(5, "s7"),
		mkListing(5, "s8"),
		mkListing(5, "s9"),
		mkListing(5, "s10"),
	}
	val := ComputeValuation(listings, rates)
	if val.PrimaryDisplay != "5 ex" {
		t.Fatalf("PrimaryDisplay = %q, want \"5 ex\" (estEx=%.2f estDiv=%.6f)", val.PrimaryDisplay, val.EstimatedExalt, val.EstimatedDiv)
	}
	if val.OutlierCount != 0 {
		t.Errorf("expected 0 false outliers for 3ex/4ex vs 5ex, got %d", val.OutlierCount)
	}

	// Single-exalt listings must never round down to 0 / NONE.
	cheap := []ListingDTO{mkListing(1, "a"), mkListing(1, "b"), mkListing(1, "c")}
	cheapVal := ComputeValuation(cheap, rates)
	if cheapVal.PrimaryDisplay != "1 ex" || cheapVal.Confidence == "none" {
		t.Fatalf("1ex valuation wrong: %+v", cheapVal)
	}

	// Cheap 1c vs 2c Instant Buyouts + same-seller 2c buyout must NOT be flagged as outliers.
	mkChaos := func(amt float64, seller string) ListingDTO {
		r := api.Result{
			ID: seller,
			Listing: api.Listing{
				Method:       "psapi",
				Price:        api.Price{Type: "~b/o", Amount: amt, Currency: "chaos"},
				Account:      api.Account{Name: seller},
			},
		}
		return BuildListingDTO(r, nil, nil, rates, time.Now())
	}
	cheapChaos := []ListingDTO{
		mkChaos(1, "s1"), mkChaos(1, "s2"),
		mkChaos(2, "s3"), mkChaos(2, "s4"), mkChaos(2, "s5"),
		mkChaos(2, "dup"), mkChaos(2, "dup"), mkChaos(2, "s8"),
	}
	cv := ComputeValuation(cheapChaos, rates)
	if cv.OutlierCount != 0 {
		t.Fatalf("expected 0 outliers on 1c/2c instant buyouts, got %d", cv.OutlierCount)
	}
	if cv.CleanCount != 7 {
		t.Fatalf("expected same-seller buyout deduplicated in median (CleanCount=7), got %d", cv.CleanCount)
	}
}

func TestQuality20Normalization(t *testing.T) {
	// 0% quality uncorrupted gloves with 300 Evasion -> 360 Evasion (Q20).
	gloves0 := &itemparse.ParsedItem{
		ItemClass: "Gloves",
		Rarity:    "Rare",
		BaseType:  "Suede Bracers",
		Evasion:   300,
		Quality:   0,
	}
	specOn := BuildInitialSpec(gloves0, nil, "Standard", "securable", 15, true)
	if len(specOn.PropFilters) != 1 || specOn.PropFilters[0].Value != 360 || specOn.PropFilters[0].Label != "Evasion" || !specOn.PropFilters[0].Q20 {
		t.Fatalf("expected 360 Evasion with Q20=true, got %+v", specOn.PropFilters)
	}

	// Setting OFF preserves raw 300 Evasion.
	specOff := BuildInitialSpec(gloves0, nil, "Standard", "securable", 15, false)
	if len(specOff.PropFilters) != 1 || specOff.PropFilters[0].Value != 300 || specOff.PropFilters[0].Label != "Evasion" || specOff.PropFilters[0].Q20 {
		t.Fatalf("expected raw 300 Evasion with Q20=false when Q20 off, got %+v", specOff.PropFilters)
	}

	// 10% quality gloves with 330 Evasion -> 330 * 1.20 / 1.10 = 360 Evasion (Q20).
	gloves10 := *gloves0
	gloves10.Evasion = 330
	gloves10.Quality = 10
	spec10 := BuildInitialSpec(&gloves10, nil, "Standard", "securable", 15, true)
	if spec10.PropFilters[0].Value != 360 {
		t.Fatalf("expected 360 from Q10 330, got %+v", spec10.PropFilters[0])
	}

	// Corrupted 0% quality gloves must NOT be projected to Q20.
	corrupted := *gloves0
	corrupted.Corrupted = true
	specCorr := BuildInitialSpec(&corrupted, nil, "Standard", "securable", 15, true)
	if specCorr.PropFilters[0].Value != 300 || specCorr.PropFilters[0].Label != "Evasion" {
		t.Fatalf("corrupted gloves must keep raw 300, got %+v", specCorr.PropFilters[0])
	}

	// Weapon: Q20 multiplies ONLY Physical DPS, leaving Elemental DPS untouched.
	weapon := &itemparse.ParsedItem{
		ItemClass: "Quarterstaves",
		Rarity:    "Rare",
		BaseType:  "Gothic Quarterstaff",
		Quality:   0,
		PDPS:      200,
		EDPS:      150,
		TotalDPS:  350,
	}
	specWep := BuildInitialSpec(weapon, nil, "Standard", "securable", 15, true)
	if len(specWep.PropFilters) < 3 {
		t.Fatalf("expected dps/pdps/edps filters, got %+v", specWep.PropFilters)
	}
	// pDPS: 200 * 1.20 = 240, Total DPS: 240 + 150 = 390, eDPS: 150.
	if specWep.PropFilters[0].Value != 390 || specWep.PropFilters[1].Value != 240 || specWep.PropFilters[2].Value != 150 {
		t.Fatalf("weapon Q20 DPS wrong: %+v", specWep.PropFilters)
	}
}

func TestSkillGemQueryUsesMiscFiltersGemSocketsAndQuality(t *testing.T) {
	const rawGem = `Item Class: Skill Gems
Rarity: Gem
Viper Strike
--------
Attack, Melee, Strike, Chaos, Poison
Level: 20 (Max)
Cost: 18 Mana
Quality: +23% (augmented)
--------
Requirements:
Level: 90
Dex: 155
--------
Sockets: G G G G G
--------
Perform a noxious stab that Poisons enemies.
Hits inflict Poison
--------
Corrupted
`
	it, err := itemparse.Parse(rawGem)
	if err != nil {
		t.Fatalf("Parse skill gem: %v", err)
	}
	if it.GemLevel != 20 || it.Quality != 23 || it.Sockets != 5 || !it.Corrupted {
		t.Fatalf("parsed gem fields wrong: lvl=%d q=%d sock=%d corr=%v", it.GemLevel, it.Quality, it.Sockets, it.Corrupted)
	}
	if len(it.Mods) != 0 {
		t.Fatalf("skill gem description should not be parsed as searchable mods, got %+v", it.Mods)
	}

	spec := BuildInitialSpec(it, nil, "Conquerors of Wraeclast", "securable", 15, true)
	if !spec.UseBaseType || !spec.GemLevelEnabled || !spec.QualityEnabled || !spec.SocketsEnabled {
		t.Fatalf("expected gem filters auto-enabled: %+v", spec)
	}

	built, err := BuildTradeQuery(spec)
	if err != nil {
		t.Fatalf("BuildTradeQuery: %v", err)
	}
	qStr := string(built.RawJSON)
	if strings.Contains(qStr, "rune_sockets") {
		t.Fatalf("skill gem query must NOT use rune_sockets: %s", qStr)
	}
	for _, want := range []string{`"type":"Viper Strike"`, `"gem_sockets":{"min":5}`, `"quality":{"min":23}`, `"gem_level":{"min":20}`} {
		if !strings.Contains(qStr, want) {
			t.Errorf("skill gem query missing %s: %s", want, qStr)
		}
	}
}

func TestCompareCardDoesNotMatchImplicitAgainstExplicitAffix(t *testing.T) {
	// User's Bloodstone Amulet: Implicit Life +36, Explicit ES +32, Explicit Lightning Res +31%.
	const myAmulet = `Item Class: Amulets
Rarity: Rare
Soul Collar
Bloodstone Amulet
--------
Item Level: 80
--------
{ Implicit Modifier — Life }
+36(30-40) to maximum Life
--------
{ Prefix Modifier "Glowing" (Tier: 7) — Energy Shield }
+32(25-33) to maximum Energy Shield
{ Suffix Modifier "of the Maelstrom" (Tier: 3) — Elemental, Lightning, Resistance }
+31(31-35)% to Lightning Resistance
`
	mine, err := itemparse.Parse(myAmulet)
	if err != nil {
		t.Fatalf("Parse amulet: %v", err)
	}

	// Listed Lunar Amulet: Implicit ES +26, Explicit ES +50, Crafted Lightning Res +36%.
	listed := api.Result{
		ID: "lunar1",
		Listing: api.Listing{
			Method: "psapi",
			Price:  api.Price{Type: "~b/o", Amount: 2, Currency: "chaos"},
		},
		Item: api.Item{
			Name:     "Gloom Charm",
			TypeLine: "Lunar Amulet",
			BaseType: "Lunar Amulet",
			Rarity:   "Rare",
			Ilvl:     81,
			ImplicitMods: []api.Mod{
				{Text: "+26 to maximum Energy Shield", Hash: "implicit.stat_3489782002"},
			},
			ExplicitMods: []api.Mod{
				{Text: "+50 to maximum Energy Shield", Hash: "explicit.stat_3489782002", Mods: []api.ModMeta{{Tier: "P4"}}},
			},
			CraftedMods: []api.Mod{
				{Text: "+36% to Lightning Resistance", Hash: "crafted.stat_1671376347", Flags: map[string]bool{"crafted": true}},
			},
		},
	}

	dto := BuildListingDTO(listed, mine, nil, nil, time.Now())
	card := dto.Card
	if len(card.Mods) != 3 {
		t.Fatalf("expected 3 compared mods, got %+v", card.Mods)
	}

	// 1. Lunar Amulet's implicit ES MUST be "extra" (must NOT steal match from our explicit ES).
	if card.Mods[0].Category != "implicit" || card.Mods[0].MatchState != "extra" {
		t.Errorf("Lunar implicit ES must be extra (not compared to explicit ES): got %+v", card.Mods[0])
	}
	// 2. Lunar Amulet's explicit ES (+50) MUST compare against our explicit ES (+32) -> +18.
	if card.Mods[1].Category != "explicit" || card.Mods[1].MatchState != "higher" || card.Mods[1].DeltaText != "+18" {
		t.Errorf("Lunar explicit ES should be +18 vs our explicit ES: got %+v", card.Mods[1])
	}
	// 3. Crafted Lightning Res (+36%) MUST compare against our explicit Lightning Res (+31%) -> +5%.
	if card.Mods[2].Category != "crafted" || card.Mods[2].MatchState != "higher" || card.Mods[2].DeltaText != "+5%" {
		t.Errorf("Crafted Lightning Res should compare against explicit affix (+5%%): got %+v", card.Mods[2])
	}
	// 4. Our Bloodstone Amulet implicit Life (+36) must be in MissingMods with category "implicit".
	if len(card.MissingMods) != 1 || card.MissingMods[0].Category != "implicit" || !strings.Contains(card.MissingMods[0].Text, "maximum Life") {
		t.Errorf("expected missing implicit Life, got %+v", card.MissingMods)
	}
}

func TestHybridBootsAutoSelectionFoldedDefenceAndSingleEleResPseudo(t *testing.T) {
	const rawBoots = `Item Class: Boots
Rarity: Rare
Rapture Sole
Daggerfoot Shoes
--------
Evasion Rating: 277 (augmented)
Energy Shield: 85 (augmented)
--------
Requires: Level 80, 59 Dex, 59 Int
--------
Item Level: 82
--------
{ Prefix Modifier "Cheetah's" (Tier: 2) — Speed }
30% increased Movement Speed
{ Prefix Modifier "Illusory" (Tier: 1) — Evasion, Energy Shield }
98(92-100)% increased Evasion and Energy Shield
{ Suffix Modifier "of Ephij" (Tier: 1) — Elemental, Lightning, Resistance }
+42(41-45)% to Lightning Resistance
{ Desecrated Suffix Modifier "of the Leopard" (Tier: 3) — Attribute }
+26(25-27) to Dexterity
{ Crafted Suffix Modifier "of Archaeology" (Tier: 1) }
18(15-18)% increased Rarity of Items found
`
	it, err := itemparse.Parse(rawBoots)
	if err != nil {
		t.Fatalf("Parse boots: %v", err)
	}

	idx := tradedata.BuildIndex([]tradedata.StatEntry{
		{ID: "pseudo.pseudo_total_elemental_resistance", Text: "+#% total Elemental Resistance", Type: "pseudo"},
		{ID: "pseudo.pseudo_total_attributes", Text: "+# total to Attributes", Type: "pseudo"},
		{ID: "explicit.stat_2250533757", Text: "#% increased Movement Speed", Type: "explicit"},
		{ID: "explicit.stat_1999113824", Text: "#% increased Evasion and Energy Shield (Local)", Type: "explicit"},
		{ID: "explicit.stat_1671376347", Text: "+#% to Lightning Resistance", Type: "explicit"},
		{ID: "desecrated.stat_3261801346", Text: "+# to Dexterity", Type: "desecrated"},
		{ID: "crafted.stat_3917489142", Text: "#% increased Rarity of Items found", Type: "crafted"},
	}, nil, nil)

	spec := BuildInitialSpec(it, idx, "Conquerors of Wraeclast", "securable", 15, true)

	// 1. Both Evasion (Q20 = 332) and Energy Shield (Q20 = 102) must be auto-enabled.
	var evOn, esOn bool
	for _, pf := range spec.PropFilters {
		if pf.Key == "ev" && pf.Enabled && pf.Value == 332 {
			evOn = true
		}
		if pf.Key == "es" && pf.Enabled && pf.Value == 102 {
			esOn = true
		}
	}
	if !evOn || !esOn {
		t.Fatalf("expected both EV(332) and ES(102) auto-enabled, got %+v", spec.PropFilters)
	}

	// 2. Single Lightning Res (+42%) must create & auto-enable Total Elemental Resistance (42);
	//    Movement Speed must be auto-enabled; % increased Evasion and ES must be folded ("defence")
	//    and unchecked; single Dexterity must NOT create a Total Attributes pseudo.
	var hasElePseudoOn, hasMoveOn, hasFoldedDef, hasAttrPseudo, hasLightResOn bool
	for _, sf := range spec.StatFilters {
		if sf.IsPseudo && strings.Contains(sf.Text, "total Elemental Resistance") && sf.Value == 42 && sf.Enabled && sf.StatID == "pseudo.pseudo_total_elemental_resistance" {
			hasElePseudoOn = true
		}
		if sf.IsPseudo && strings.Contains(sf.Text, "total Attributes") {
			hasAttrPseudo = true
		}
		if strings.Contains(sf.Text, "Movement Speed") && sf.Enabled {
			hasMoveOn = true
		}
		if strings.Contains(sf.Text, "Evasion and Energy Shield") {
			if sf.RolledInto != "defence" || sf.Enabled {
				t.Errorf("expected local EV/ES mod folded & disabled, got %+v", sf)
			}
			hasFoldedDef = true
		}
		if strings.Contains(sf.Text, "Lightning Resistance") && sf.Enabled {
			hasLightResOn = true
		}
	}
	if !hasElePseudoOn {
		t.Errorf("expected auto-enabled Total Elemental Resistance (42), got %+v", spec.StatFilters)
	}
	if !hasMoveOn {
		t.Errorf("expected auto-enabled Movement Speed, got %+v", spec.StatFilters)
	}
	if !hasFoldedDef {
		t.Errorf("expected local EV/ES mod folded into defence, got %+v", spec.StatFilters)
	}
	if hasAttrPseudo {
		t.Errorf("single Dexterity should NOT create Total Attributes pseudo")
	}
	if hasLightResOn {
		t.Errorf("individual Lightning Resistance should remain unchecked when Total Ele Res is auto-enabled")
	}

	// 3. Built trade query must include EV, ES, Total Ele Res, Movement Speed — and NOT the folded local EV/ES mod.
	built, err := BuildTradeQuery(spec)
	if err != nil {
		t.Fatalf("BuildTradeQuery: %v", err)
	}
	qStr := string(built.RawJSON)
	for _, want := range []string{`"ev":{`, `"es":{`, `pseudo.pseudo_total_elemental_resistance`, `explicit.stat_2250533757`} {
		if !strings.Contains(qStr, want) {
			t.Errorf("query missing %s: %s", want, qStr)
		}
	}
	if strings.Contains(qStr, "explicit.stat_1999113824") {
		t.Errorf("folded local defence mod must NOT be sent in query: %s", qStr)
	}
}

func TestPositiveValueZeroClampingAndUniqueAutoSelect(t *testing.T) {
	// 1. Positive integer 1 scaled down must clamp to 1, never 0.
	if got := scaleDown(1, 5); got != 1 {
		t.Errorf("scaleDown(1, 5) = %v, want 1", got)
	}
	if got := scaleDown(1, 50); got != 1 {
		t.Errorf("scaleDown(1, 50) = %v, want 1", got)
	}
	// Positive fractional 0.1 scaled down must clamp to 0.1, never 0.
	if got := scaleDown(0.1, 20); got != 0.1 {
		t.Errorf("scaleDown(0.1, 20) = %v, want 0.1", got)
	}
	// Negative stats must remain negative.
	if got := scaleDown(-5, 15); got != -5 {
		t.Errorf("scaleDown(-5, 15) = %v, want -5", got)
	}

	// 2. RelaxSpec keeps positive integer min >= 1 and fractional min >= 0.1.
	spec := FilterSpec{
		Item: &itemparse.ParsedItem{Rarity: "Rare", BaseType: "Ruby"},
		PropFilters: []PropFilter{
			{Key: "es", Value: 1, Enabled: true, Min: ptrFloat(1)},
		},
		StatFilters: []StatFilter{
			{ID: "m1", StatID: "explicit.stat_1", Value: 1, HasValue: true, Enabled: true, Min: ptrFloat(1)},
			{ID: "m2", StatID: "explicit.stat_2", Value: 0.1, HasValue: true, Enabled: true, Min: ptrFloat(0.1)},
		},
	}
	rel := RelaxSpec(spec, 20)
	if *rel.PropFilters[0].Min != 1 {
		t.Errorf("RelaxSpec prop min = %v, want 1", *rel.PropFilters[0].Min)
	}
	if *rel.StatFilters[0].Min != 1 {
		t.Errorf("RelaxSpec whole stat min = %v, want 1", *rel.StatFilters[0].Min)
	}
	if *rel.StatFilters[1].Min != 0.1 {
		t.Errorf("RelaxSpec frac stat min = %v, want 0.1", *rel.StatFilters[1].Min)
	}

	// 3. BuildTradeQuery clamps any stray 0 bound on a positive stat/prop.
	zeroSpec := FilterSpec{
		Item:   &itemparse.ParsedItem{Rarity: "Rare", BaseType: "Ruby"},
		League: "Conquerors of Wraeclast",
		PropFilters: []PropFilter{
			{Key: "es", Value: 10, Enabled: true, Min: ptrFloat(0)},
		},
		StatFilters: []StatFilter{
			{ID: "m1", StatID: "explicit.stat_1", Value: 1, HasValue: true, Enabled: true, Min: ptrFloat(0)},
			{ID: "m2", StatID: "explicit.stat_2", Value: -5, HasValue: true, Enabled: true, Min: ptrFloat(-5), Max: ptrFloat(0)},
		},
	}
	built, err := BuildTradeQuery(zeroSpec)
	if err != nil {
		t.Fatalf("BuildTradeQuery: %v", err)
	}
	qStr := string(built.RawJSON)
	if !strings.Contains(qStr, `"es":{"min":1}`) {
		t.Errorf("expected prop es min clamped to 1: %s", qStr)
	}
	if !strings.Contains(qStr, `"id":"explicit.stat_1","value":{"min":1}`) {
		t.Errorf("expected stat_1 min clamped to 1: %s", qStr)
	}
	if !strings.Contains(qStr, `"id":"explicit.stat_2","value":{"max":0,"min":-5}`) {
		t.Errorf("expected negative stat_2 to allow max 0: %s", qStr)
	}

	// 4. Unique items start with zero roll filters checked even at 100% roll.
	uniq := &itemparse.ParsedItem{
		ItemClass: "Rings",
		Rarity:    "Unique",
		Name:      "Kalandra's Touch",
		BaseType:  "Ring",
		Mods: []itemparse.ParsedMod{
			{Text: "+20% to Fire Resistance", Category: "explicit", Value: 20, HasValue: true, RollMin: 10, RollMax: 20, HasRollRange: true, RollPct: 100},
		},
	}
	idx := tradedata.BuildIndex([]tradedata.StatEntry{
		{ID: "explicit.stat_3372524247", Text: "+#% to Fire Resistance", Type: "explicit"},
	}, nil, nil)
	uniqSpec := BuildInitialSpec(uniq, idx, "Conquerors of Wraeclast", "securable", 10, true)
	if !uniqSpec.UseName || !uniqSpec.UseBaseType {
		t.Fatalf("expected unique name and base enabled: %+v", uniqSpec)
	}
	for _, sf := range uniqSpec.StatFilters {
		if sf.Enabled {
			t.Errorf("expected no roll filters auto-checked on unique, got %+v", sf)
		}
	}
}

func TestNormalAndMagicBaseDefaultToExactRarity(t *testing.T) {
	white := &itemparse.ParsedItem{
		ItemClass: "Boots",
		Rarity:    "Normal",
		BaseType:  "Tasalian Greaves",
		ItemLevel: 81,
	}
	wSpec := BuildInitialSpec(white, nil, "Conquerors of Wraeclast", "securable", 10, true)
	if wSpec.RarityFilter != "normal" {
		t.Fatalf("normal item RarityFilter = %q, want \"normal\"", wSpec.RarityFilter)
	}
	wBuilt, err := BuildTradeQuery(wSpec)
	if err != nil {
		t.Fatalf("BuildTradeQuery(normal): %v", err)
	}
	if !strings.Contains(string(wBuilt.RawJSON), `"rarity":{"option":"normal"}`) {
		t.Errorf("normal query missing rarity normal: %s", string(wBuilt.RawJSON))
	}

	blue := &itemparse.ParsedItem{
		ItemClass: "Boots",
		Rarity:    "Magic",
		BaseType:  "Tasalian Greaves",
		ItemLevel: 81,
	}
	bSpec := BuildInitialSpec(blue, nil, "Conquerors of Wraeclast", "securable", 10, true)
	if bSpec.RarityFilter != "magic" {
		t.Fatalf("magic item RarityFilter = %q, want \"magic\"", bSpec.RarityFilter)
	}
	bBuilt, err := BuildTradeQuery(bSpec)
	if err != nil {
		t.Fatalf("BuildTradeQuery(magic): %v", err)
	}
	if !strings.Contains(string(bBuilt.RawJSON), `"rarity":{"option":"magic"}`) {
		t.Errorf("magic query missing rarity magic: %s", string(bBuilt.RawJSON))
	}
}

func TestCompareCardMarksRolledDefenceModsInTotal(t *testing.T) {
	mine := &itemparse.ParsedItem{
		Name:         "Dazzling Ancestral Tiara of Archaeology",
		BaseType:     "Ancestral Tiara",
		ItemClass:    "Helmets",
		Rarity:       "Magic",
		EnergyShield: 208,
		Mods: []itemparse.ParsedMod{
			{Text: "+64 to maximum Energy Shield", Category: "explicit", Value: 64, HasValue: true},
			{Text: "16% increased Rarity of Items found", Category: "explicit", Value: 16, HasValue: true},
		},
	}
	listed := api.Result{
		Item: api.Item{
			Name:     "Indomitable Ancestral Tiara of Archaeology",
			BaseType: "Ancestral Tiara",
			Rarity:   "Magic",
			Extended: api.Extended{ES: 239},
			ExplicitMods: []api.Mod{
				{Text: "83% increased Energy Shield"},
				{Text: "15% increased Rarity of Items found"},
			},
		},
	}
	dto := BuildListingDTO(listed, mine, nil, nil, time.Now())
	card := dto.Card
	if len(card.Mods) != 2 {
		t.Fatalf("expected 2 compared mods, got %d", len(card.Mods))
	}
	if card.Mods[0].MatchState != "rolled" || card.Mods[0].DeltaText != "IN TOTAL" {
		t.Fatalf("expected 83%% ES marked rolled/IN TOTAL, got %+v", card.Mods[0])
	}
	if card.Mods[1].MatchState != "lower" || card.Mods[1].DeltaText != "-1%" {
		t.Fatalf("expected Rarity -1%%, got %+v", card.Mods[1])
	}
	if len(card.MissingMods) != 0 {
		t.Fatalf("expected +64 flat ES omitted from MissingMods since it is rolled into ES total, got %+v", card.MissingMods)
	}

	// Raw mode compares local defence mods literally.
	rawDTO := BuildListingDTOForMode(listed, mine, nil, nil, time.Now(), true)
	if rawDTO.Card.Mods[0].MatchState != "extra" {
		t.Fatalf("raw mode should mark unmatched 83%% ES as extra, got %+v", rawDTO.Card.Mods[0])
	}
	if len(rawDTO.Card.MissingMods) != 1 || !strings.Contains(rawDTO.Card.MissingMods[0].Text, "Energy Shield") {
		t.Fatalf("raw mode should show +64 flat ES in MissingMods, got %+v", rawDTO.Card.MissingMods)
	}
}

func TestQ20FloorsDownAndTotalRawQuerySplit(t *testing.T) {
	helm := &itemparse.ParsedItem{
		ItemClass:    "Helmets",
		Rarity:       "Magic",
		BaseType:     "Ancestral Tiara",
		EnergyShield: 173, // 173 * 1.2 = 207.6 -> PoE2 floors to 207 (not 208)
		Quality:      0,
		Mods: []itemparse.ParsedMod{
			{Text: "+64 to maximum Energy Shield", Category: "explicit", Value: 64, HasValue: true},
		},
	}
	idx := tradedata.BuildIndex([]tradedata.StatEntry{
		{ID: "explicit.stat_4052037485", Text: "+# to maximum Energy Shield", Type: "explicit"},
	}, nil, nil)
	spec := BuildInitialSpec(helm, idx, "Conquerors of Wraeclast", "securable", 10, true)
	if spec.FilterMode != "raw" {
		t.Fatalf("magic base should default to raw mode, got %q", spec.FilterMode)
	}
	if len(spec.PropFilters) != 1 || spec.PropFilters[0].Value != 207 || !spec.PropFilters[0].Q20 {
		t.Fatalf("expected floored Q20 ES=207, got %+v", spec.PropFilters)
	}

	// Enable both ES prop and raw flat ES mod; Raw mode emits ONLY raw mod, Total emits ONLY ES prop.
	spec.PropFilters[0].Enabled = true
	spec.StatFilters[0].Enabled = true

	rawBuilt, err := BuildTradeQuery(spec)
	if err != nil {
		t.Fatalf("BuildTradeQuery(raw): %v", err)
	}
	rawJSON := string(rawBuilt.RawJSON)
	if !strings.Contains(rawJSON, "explicit.stat_4052037485") || strings.Contains(rawJSON, `"es":{`) {
		t.Fatalf("raw query mismatch: %s", rawJSON)
	}

	spec.FilterMode = "total"
	totBuilt, err := BuildTradeQuery(spec)
	if err != nil {
		t.Fatalf("BuildTradeQuery(total): %v", err)
	}
	totJSON := string(totBuilt.RawJSON)
	if !strings.Contains(totJSON, `"es":{`) || strings.Contains(totJSON, "explicit.stat_4052037485") {
		t.Fatalf("total query mismatch: %s", totJSON)
	}
}

func TestTabletMultilineImplicitAndUsesRemainingPseudo(t *testing.T) {
	tablet := &itemparse.ParsedItem{
		ItemClass: "Tablet",
		Rarity:    "Rare",
		Name:      "Glyph of Irradiation",
		BaseType:  "Irradiated Tablet",
		ItemLevel: 81,
		Mods: []itemparse.ParsedMod{
			{Text: "Adds Irradiated to a Map", Category: "implicit"},
			{Text: "10 uses remaining", Category: "implicit", Value: 10, HasValue: true},
			{Text: "Map has 26% increased number of Rare Monsters", Category: "explicit", Value: 26, HasValue: true},
		},
	}
	idx := tradedata.BuildIndex([]tradedata.StatEntry{
		{ID: "pseudo.pseudo_number_of_uses_remaining", Text: "# uses remaining (Tablets)", Type: "pseudo"},
		{ID: "implicit.stat_4041853756", Text: "Adds Irradiated to a Map \n# use remaining", Type: "implicit"},
		{ID: "explicit.stat_3793155082", Text: "Map has #% increased number of Rare Monsters", Type: "explicit"},
	}, nil, nil)

	spec := BuildInitialSpec(tablet, idx, "Conquerors of Wraeclast", "securable", 15, true)

	var foundPseudo, foundImplicit *StatFilter
	for i := range spec.StatFilters {
		sf := &spec.StatFilters[i]
		switch sf.StatID {
		case "pseudo.pseudo_number_of_uses_remaining":
			foundPseudo = sf
		case "implicit.stat_4041853756":
			foundImplicit = sf
		}
	}
	if foundPseudo == nil {
		t.Fatalf("expected pseudo.pseudo_number_of_uses_remaining filter, got %+v", spec.StatFilters)
	}
	if foundPseudo.Min == nil || *foundPseudo.Min != 10 {
		t.Fatalf("expected exact min=10 on tablet uses pseudo, got %+v", foundPseudo)
	}
	if foundImplicit == nil {
		t.Fatalf("expected combined implicit.stat_4041853756 filter, got %+v", spec.StatFilters)
	}
	if foundImplicit.Unmatched || foundImplicit.Min == nil || *foundImplicit.Min != 10 {
		t.Fatalf("expected matched combined tablet implicit with exact min=10, got %+v", foundImplicit)
	}
	if !strings.Contains(foundImplicit.Text, "Adds Irradiated to a Map") || !strings.Contains(foundImplicit.Text, "10 uses remaining") {
		t.Fatalf("unexpected combined implicit display text: %q", foundImplicit.Text)
	}

	foundPseudo.Enabled = true
	built, err := BuildTradeQuery(spec)
	if err != nil {
		t.Fatalf("BuildTradeQuery: %v", err)
	}
	raw := string(built.RawJSON)
	if !strings.Contains(raw, `"id":"pseudo.pseudo_number_of_uses_remaining"`) || !strings.Contains(raw, `"min":10`) {
		t.Fatalf("expected tablet uses remaining pseudo in query, got %s", raw)
	}
}
