package pricecheck

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/kdcho/vaalue/internal/api"
	"github.com/kdcho/vaalue/internal/itemparse"
	"github.com/kdcho/vaalue/internal/market"
	"github.com/kdcho/vaalue/internal/tradedata"
)

// ComparedMod is a single mod on a listed trade item, annotated with how its
// roll compares against the user's checked item.
type ComparedMod struct {
	Text       string `json:"text"`
	Category   string `json:"category"` // enchant, implicit, fractured, explicit, desecrated, crafted, mutated, sanctified, rune
	Tier       string `json:"tier,omitempty"`
	MatchState string `json:"matchState"` // "higher", "lower", "equal", "extra", "rolled"
	DeltaText  string `json:"deltaText,omitempty"`
}

// MissingMod is a mod present on the user's item that was not matched on the listed item.
type MissingMod struct {
	Text     string `json:"text"`
	Category string `json:"category"`
}

// CompareCard is the rich PoE2 item inspection payload rendered instantaneously
// when hovering a listing row (zero extra network calls).
type CompareCard struct {
	ItemName          string        `json:"itemName"`
	BaseType          string        `json:"baseType"`
	Rarity            string        `json:"rarity"`
	Icon              string        `json:"icon,omitempty"`
	Ilvl              int           `json:"ilvl"`
	Sockets           int           `json:"sockets"`
	Corrupted         bool          `json:"corrupted"`
	Mirrored          bool          `json:"mirrored"`
	Sanctified        bool          `json:"sanctified"`
	Properties        []string      `json:"properties,omitempty"`
	DPS               float64       `json:"dps,omitempty"`
	PDPS              float64       `json:"pdps,omitempty"`
	EDPS              float64       `json:"edps,omitempty"`
	DPSDelta          string        `json:"dpsDelta,omitempty"`
	Armour            int           `json:"armour,omitempty"`
	Evasion           int           `json:"evasion,omitempty"`
	EnergyShield      int           `json:"energyShield,omitempty"`
	AffixNote         string        `json:"affixNote,omitempty"`
	Mods              []ComparedMod `json:"mods"`
	MissingFromListed []string      `json:"missingFromListed,omitempty"`
	MissingMods       []MissingMod  `json:"missingMods,omitempty"`
}

// ListingDTO is one fetched trade listing enriched with normalized price,
// outlier tags, and its pre-built hover CompareCard.
type ListingDTO struct {
	ID            string      `json:"id"`
	PriceAmount   float64     `json:"priceAmount"`
	PriceCurrency string      `json:"priceCurrency"`
	PriceDisplay  string      `json:"priceDisplay"`
	CurrencyIcon  string      `json:"currencyIcon,omitempty"`
	PriceDiv      float64     `json:"priceDiv"`
	PriceChaos    float64     `json:"priceChaos"`
	PriceExalt    float64     `json:"priceExalt"`
	Fee           int         `json:"fee"`
	FormattedFee  string      `json:"formattedFee,omitempty"`
	InstantBuyout bool        `json:"instantBuyout"`
	MethodLabel   string      `json:"methodLabel"`
	Indexed       string      `json:"indexed"`
	AgeLabel      string      `json:"ageLabel"`
	AgeSeconds    int64       `json:"ageSeconds"`
	Seller        string      `json:"seller"`
	Online        bool        `json:"online"`
	Outlier       bool        `json:"outlier,omitempty"`
	OutlierReason string      `json:"outlierReason,omitempty"`
	Card          CompareCard `json:"card"`
}

type mineModRef struct {
	text     string
	category string
	group    string
	tpl      string
	statID   string
	val      float64
	hasVal   bool
	rolled   bool
	matched  bool
}

// modCompareGroup buckets mod categories so non-affix slots (implicit, enchant,
// rune, sanctified) only compare within their own slot, while affix-slot mods
// (explicit, fractured, desecrated, crafted, mutated) compare against each other.
func modCompareGroup(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "implicit":
		return "implicit"
	case "enchant":
		return "enchant"
	case "rune", "augment":
		return "rune"
	case "sanctified":
		return "sanctified"
	case "", "explicit", "fractured", "desecrated", "crafted", "mutated":
		return "affix"
	default:
		return strings.ToLower(strings.TrimSpace(cat))
	}
}

func isKnownModCategory(s string) bool {
	switch s {
	case "implicit", "enchant", "rune", "augment", "sanctified",
		"explicit", "fractured", "desecrated", "crafted", "mutated":
		return true
	default:
		return false
	}
}

// BuildListingDTO turns a raw api.Result into a ListingDTO with full hover-diff comparison.
func BuildListingDTO(
	r api.Result,
	mine *itemparse.ParsedItem,
	idx *tradedata.Index,
	rates *market.ExchangeRates,
	now time.Time,
) ListingDTO {
	return BuildListingDTOForMode(r, mine, idx, rates, now, false)
}

// BuildListingDTOForMode builds a ListingDTO comparing local defence/DPS mods
// as IN TOTAL in Total/Pseudo mode, or literally in Raw affix mode.
func BuildListingDTOForMode(
	r api.Result,
	mine *itemparse.ParsedItem,
	idx *tradedata.Index,
	rates *market.ExchangeRates,
	now time.Time,
	rawMode bool,
) ListingDTO {
	div, chaos, exalt := ConvertPriceToDiv(r.Listing.Price, rates)
	ageLabel, ageSec := formatAge(r.Listing.Indexed, now)

	instant := r.Listing.IsInstantBuyout()
	methodLabel := "In-Person"
	if instant {
		methodLabel = "Buyout"
	}

	priceDisplay := "—"
	if r.Listing.Price.Amount > 0 {
		priceDisplay = fmt.Sprintf("%g %s", r.Listing.Price.Amount, shortCurrency(r.Listing.Price.Currency))
	}

	curIcon := resolveCurrencyIcon(r.Listing.Price.Currency, idx, rates)
	seller := r.Listing.Account.Name

	return ListingDTO{
		ID:              r.ID,
		PriceAmount:     r.Listing.Price.Amount,
		PriceCurrency:   r.Listing.Price.Currency,
		PriceDisplay:    priceDisplay,
		CurrencyIcon:    curIcon,
		PriceDiv:        div,
		PriceChaos:      chaos,
		PriceExalt:      exalt,
		Fee:             r.Listing.Fee,
		FormattedFee:    api.FormatFee(r.Listing.Fee),
		InstantBuyout:   instant,
		MethodLabel:     methodLabel,
		Indexed:         r.Listing.Indexed,
		AgeLabel:        ageLabel,
		AgeSeconds:      ageSec,
		Seller:        seller,
		Online:        r.Listing.Account.IsOnline(),
		Card:          buildCompareCard(r, mine, idx, rawMode),
	}
}

func buildCompareCard(r api.Result, mine *itemparse.ParsedItem, idx *tradedata.Index, rawMode bool) CompareCard {
	it := r.Item
	card := CompareCard{
		ItemName:     r.DisplayName(),
		BaseType:     it.BaseType,
		Rarity:       it.Rarity,
		Icon:         it.Icon,
		Ilvl:         it.Ilvl,
		Sockets:      len(it.Sockets),
		Corrupted:    it.Corrupted,
		Mirrored:     it.Mirrored,
		Sanctified:   it.Sanctified,
		Properties:   it.FormattedProperties(),
		DPS:          round1(it.Extended.DPS),
		PDPS:         round1(it.Extended.PDPS),
		EDPS:         round1(it.Extended.EDPS),
		Armour:       it.Extended.AR,
		Evasion:      it.Extended.EV,
		EnergyShield: it.Extended.ES,
	}

	card.DPSDelta = formatDPSDelta(mine, it.Extended.DPS)
	myMods := buildMineModRefs(mine, idx)

	itemCls := ""
	if mine != nil {
		itemCls = mine.ItemClass
	}
	listedHasDef := it.Extended.AR > 0 || it.Extended.EV > 0 || it.Extended.ES > 0
	listedHasDPS := it.Extended.DPS > 0

	explicitCount := 0
	modGroups := []struct {
		mods []api.Mod
		cat  string
	}{
		{it.EnchantMods, "enchant"},
		{it.ImplicitMods, "implicit"},
		{it.SanctifiedMods, "sanctified"},
		{it.RuneMods, "rune"},
		{it.FracturedMods, "fractured"},
		{it.ExplicitMods, "explicit"},
		{it.DesecratedMods, "desecrated"},
		{it.CraftedMods, "crafted"},
		{it.MutatedMods, "mutated"},
	}
	for _, grp := range modGroups {
		for _, m := range grp.mods {
			cm, isAffix, ok := compareListedMod(m, grp.cat, myMods, rawMode, itemCls, listedHasDef, listedHasDPS)
			if !ok {
				continue
			}
			if isAffix {
				explicitCount++
			}
			card.Mods = append(card.Mods, cm)
		}
	}

	if strings.EqualFold(it.Rarity, "Rare") && explicitCount > 0 {
		if explicitCount < 6 {
			card.AffixNote = fmt.Sprintf("%d explicit mods (~%d open)", explicitCount, 6-explicitCount)
		} else {
			card.AffixNote = fmt.Sprintf("%d explicit mods (full)", explicitCount)
		}
	}

	for _, ref := range myMods {
		if !ref.matched && (rawMode || !ref.rolled) {
			card.MissingFromListed = append(card.MissingFromListed, ref.text)
			card.MissingMods = append(card.MissingMods, MissingMod{
				Text:     ref.text,
				Category: ref.category,
			})
		}
	}

	return card
}

func formatDPSDelta(mine *itemparse.ParsedItem, listedDPS float64) string {
	if mine == nil || mine.TotalDPS <= 0 || listedDPS <= 0 {
		return ""
	}
	diff := listedDPS - mine.TotalDPS
	if math.Abs(diff) < 1 {
		return "= DPS"
	}
	if diff > 0 {
		return fmt.Sprintf("+%.1f DPS", diff)
	}
	return fmt.Sprintf("%.1f DPS", diff)
}

func buildMineModRefs(mine *itemparse.ParsedItem, idx *tradedata.Index) []*mineModRef {
	if mine == nil {
		return nil
	}
	refs := make([]*mineModRef, 0, len(mine.Mods))
	for _, m := range mine.Mods {
		tpl, _ := tradedata.NormalizeMod(m.Text)
		statID := ""
		if idx != nil {
			if sm, ok := idx.MatchMod(m.Text, m.Category, mine.ItemClass); ok {
				statID = sm.StatID
			}
		}
		cat := strings.ToLower(strings.TrimSpace(m.Category))
		if cat == "" {
			cat = "explicit"
		}
		refs = append(refs, &mineModRef{
			text:     m.Text,
			category: cat,
			group:    modCompareGroup(cat),
			tpl:      tpl,
			statID:   statID,
			val:      m.Value,
			hasVal:   m.HasValue,
			rolled:   classifyRolledInto(m, mine) != "",
		})
	}
	return refs
}

func effectiveModCategory(m api.Mod, baseCat string) string {
	effCat := baseCat
	if d := strings.ToLower(strings.TrimSpace(m.Domain)); d != "" && isKnownModCategory(d) && baseCat == "explicit" {
		effCat = d
	}
	switch {
	case m.Flags["desecrated"]:
		return "desecrated"
	case m.Flags["fractured"]:
		return "fractured"
	case m.Flags["crafted"]:
		return "crafted"
	case m.Flags["mutated"]:
		return "mutated"
	case m.Flags["sanctified"]:
		return "sanctified"
	default:
		return effCat
	}
}

func compareListedMod(m api.Mod, baseCat string, myMods []*mineModRef, rawMode bool, itemCls string, listedHasDef, listedHasDPS bool) (ComparedMod, bool, bool) {
	clean := m.CleanText()
	if clean == "" {
		return ComparedMod{}, false, false
	}
	effCat := effectiveModCategory(m, baseCat)
	group := modCompareGroup(effCat)

	tier := ""
	if len(m.Mods) > 0 && m.Mods[0].Tier != "" {
		tier = m.Mods[0].Tier
	}

	tpl, vals := tradedata.NormalizeMod(clean)
	listedVal, listedHasVal := extractPrimaryVal(vals)

	state := "extra"
	deltaText := ""
	if ref := findMatchingMod(myMods, group, effCat, m.Hash, tpl); ref != nil {
		ref.matched = true
		if listedHasVal && ref.hasVal {
			diff := listedVal - ref.val
			switch {
			case diff > 0.05:
				state = "higher"
				deltaText = "+" + formatDelta(diff, strings.Contains(clean, "%"))
			case diff < -0.05:
				state = "lower"
				deltaText = formatDelta(diff, strings.Contains(clean, "%"))
			default:
				state = "equal"
				deltaText = "="
			}
		} else {
			state = "equal"
		}
	} else if !rawMode && classifyRolledIntoMod(clean, effCat, itemCls, listedHasDef, listedHasDPS) != "" {
		state = "rolled"
		deltaText = "IN TOTAL"
	}

	return ComparedMod{
		Text:       clean,
		Category:   effCat,
		Tier:       tier,
		MatchState: state,
		DeltaText:  deltaText,
	}, group == "affix", true
}

func findMatchingMod(myMods []*mineModRef, group, cat, hash, tpl string) *mineModRef {
	matchPass := func(exactCat bool) *mineModRef {
		eligible := func(r *mineModRef) bool {
			if r.matched || r.group != group {
				return false
			}
			if exactCat && r.category != cat {
				return false
			}
			return true
		}
		if hash != "" {
			for _, r := range myMods {
				if eligible(r) && r.statID != "" && r.statID == hash {
					return r
				}
			}
		}
		if tpl != "" {
			for _, r := range myMods {
				if eligible(r) && r.tpl == tpl {
					return r
				}
			}
			// Sign-agnostic fallback ("+#" vs "#").
			alt := strings.ReplaceAll(tpl, "+#", "#")
			for _, r := range myMods {
				if eligible(r) && strings.ReplaceAll(r.tpl, "+#", "#") == alt {
					return r
				}
			}
		}
		return nil
	}

	if r := matchPass(true); r != nil {
		return r
	}
	return matchPass(false)
}

func extractPrimaryVal(vals []float64) (float64, bool) {
	switch len(vals) {
	case 0:
		return 0, false
	case 1:
		return vals[0], true
	case 2:
		return (vals[0] + vals[1]) / 2.0, true
	default:
		return vals[0], true
	}
}

func formatDelta(d float64, isPct bool) string {
	var s string
	if math.Abs(d-math.Round(d)) < 0.05 {
		s = fmt.Sprintf("%.0f", math.Round(d))
	} else {
		s = fmt.Sprintf("%.1f", d)
	}
	if isPct {
		s += "%"
	}
	return s
}

func resolveCurrencyIcon(cur string, idx *tradedata.Index, rates *market.ExchangeRates) string {
	if rates != nil {
		switch strings.ToLower(strings.TrimSpace(cur)) {
		case "divine":
			if rates.DivineIcon != "" {
				return rates.DivineIcon
			}
		case "chaos":
			if rates.ChaosIcon != "" {
				return rates.ChaosIcon
			}
		case "exalted":
			if rates.ExaltIcon != "" {
				return rates.ExaltIcon
			}
		case "chance":
			if rates.ChanceIcon != "" {
				return rates.ChanceIcon
			}
		}
	}
	if idx != nil {
		return idx.CurrencyIcon(cur)
	}
	return ""
}
