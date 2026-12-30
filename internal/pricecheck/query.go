package pricecheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/kdcho/vaalue/internal/itemparse"
	"github.com/kdcho/vaalue/internal/market"
	"github.com/kdcho/vaalue/internal/tradedata"
)

// PropFilter represents an interactive weapon/defence numeric filter row.
type PropFilter struct {
	Key     string   `json:"key"`   // dps, pdps, edps, ar, ev, es, spirit, block
	Label   string   `json:"label"` // e.g. "Total DPS", "Energy Shield"
	Value   float64  `json:"value"`
	Q20     bool     `json:"q20,omitempty"`
	Enabled bool     `json:"enabled"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
}

// StatFilter represents one selectable mod or pseudo-stat row in the UI.
type StatFilter struct {
	ID           string                      `json:"id"`
	StatID       string                      `json:"statId,omitempty"`
	IsPseudo     bool                        `json:"isPseudo,omitempty"`
	Components   []tradedata.WeightedStatRef `json:"components,omitempty"`
	OptionID     int                         `json:"optionId,omitempty"`
	Text         string                      `json:"text"`
	Category     string                      `json:"category"` // pseudo, explicit, implicit, fractured, desecrated, rune, enchant
	TierLabel    string                      `json:"tierLabel,omitempty"`
	Tier         int                         `json:"tier,omitempty"`
	AffixType    string                      `json:"affixType,omitempty"`
	Value        float64                     `json:"value,omitempty"`
	HasValue     bool                        `json:"hasValue"`
	RollMin      float64                     `json:"rollMin,omitempty"`
	RollMax      float64                     `json:"rollMax,omitempty"`
	HasRollRange bool                        `json:"hasRollRange"`
	RollPct      int                         `json:"rollPct"`
	Enabled      bool                        `json:"enabled"`
	Min          *float64                    `json:"min,omitempty"`
	Max          *float64                    `json:"max,omitempty"`
	Unmatched    bool                        `json:"unmatched,omitempty"`
	Importance   int                         `json:"importance"`
	RolledInto   string                      `json:"rolledInto,omitempty"` // "defence" or "dps" when folded under overall PropFilters
}

// FilterSpec is the full editable query specification shared between Go, the
// main Wails Price Check tab, and the in-game WebView2 overlay.
type FilterSpec struct {
	Item               *itemparse.ParsedItem `json:"item"`
	League             string                `json:"league"`
	Status             string                `json:"status"` // "securable" (Instant Buyout), "available", "online", "any"
	UseName            bool                  `json:"useName"`
	UseBaseType        bool                  `json:"useBaseType"`
	Category           string                `json:"category,omitempty"`
	UseCategory        bool                  `json:"useCategory"`
	RarityFilter       string                `json:"rarityFilter,omitempty"` // "", "nonunique", "unique", "rare", "magic", "normal"
	IlvlEnabled        bool                  `json:"ilvlEnabled"`
	IlvlMin            int                   `json:"ilvlMin,omitempty"`
	SocketsEnabled     bool                  `json:"socketsEnabled"`
	SocketsMin         int                   `json:"socketsMin,omitempty"`
	QualityEnabled     bool                  `json:"qualityEnabled"`
	QualityMin         int                   `json:"qualityMin,omitempty"`
	GemLevelEnabled    bool                  `json:"gemLevelEnabled"`
	GemLevelMin        int                   `json:"gemLevelMin,omitempty"`
	WaystoneTierOn     bool                  `json:"waystoneTierOn"`
	WaystoneTierMin    int                   `json:"waystoneTierMin,omitempty"`
	Corrupted          string                `json:"corrupted"` // "any", "false", "true"
	FilterMode         string                `json:"filterMode,omitempty"` // "total" (pseudo/overall) or "raw" (individual affixes)
	PropFilters        []PropFilter          `json:"propFilters"`
	StatFilters        []StatFilter          `json:"statFilters"`
}

// BuildInitialSpec analyzes a ParsedItem and creates a smart pre-filled FilterSpec.
// When normalizeQ20 is true, uncorrupted/non-mirrored items below 20% quality have
// their Armour/Evasion/ES and weapon Physical DPS projected to 20% quality to match
// how pathofexile2.com/trade indexes equipment_filters.
func BuildInitialSpec(it *itemparse.ParsedItem, idx *tradedata.Index, league, defaultStatus string, tolerancePct int, normalizeQ20 bool) FilterSpec {
	if defaultStatus == "" {
		defaultStatus = "securable"
	}
	if tolerancePct < 0 || tolerancePct > 60 {
		tolerancePct = 15
	}

	rarity := strings.ToLower(strings.TrimSpace(it.Rarity))
	cat := mapItemClassToTradeCategory(it.ItemClass)
	defaultMode := "total"
	if rarity == "normal" || rarity == "magic" {
		defaultMode = "raw"
	}

	spec := FilterSpec{
		Item:            it,
		League:          league,
		Status:          defaultStatus,
		Category:        cat,
		Corrupted:       "any",
		FilterMode:      defaultMode,
		IlvlMin:         it.ItemLevel,
		SocketsMin:      it.Sockets,
		QualityMin:      it.Quality,
		GemLevelMin:     it.GemLevel,
		WaystoneTierMin: it.WaystoneTier,
	}

	applyRarityDefaults(&spec, it, idx, rarity, cat)
	spec.PropFilters = buildPropFilters(it, rarity, tolerancePct, normalizeQ20)

	pseudoFilters, hasPseudoEleRes := buildPseudoStatFilters(it, idx, rarity, tolerancePct)
	spec.StatFilters = append(spec.StatFilters, pseudoFilters...)
	spec.StatFilters = append(spec.StatFilters, buildModStatFilters(it, idx, tolerancePct, hasPseudoEleRes)...)

	// Smart auto-selection: pre-enable the highest-impact mods without over-constraining.
	autoSelectFilters(&spec, rarity)
	return spec
}

func applyRarityDefaults(spec *FilterSpec, it *itemparse.ParsedItem, idx *tradedata.Index, rarity, cat string) {
	switch {
	case rarity == "unique":
		spec.UseName = it.Name != ""
		spec.UseBaseType = it.BaseType != "" && !strings.EqualFold(it.BaseType, it.Name)
		if it.Corrupted {
			spec.Corrupted = "true"
		}
		if it.Sockets >= 2 {
			spec.SocketsEnabled = true
		}
	case rarity == "currency":
		spec.UseBaseType = true
	case isGem(it):
		spec.UseBaseType = true
		if it.GemLevel >= 18 {
			spec.GemLevelEnabled = true
		}
		if it.Quality >= 15 {
			spec.QualityEnabled = true
		}
		if it.Sockets >= 4 {
			spec.SocketsEnabled = true
		}
	case rarity == "normal" || rarity == "magic":
		baseKnown := true
		if rarity == "magic" && idx != nil {
			if resolved, ok := idx.ResolveMagicBaseType(it.BaseType); ok {
				it.BaseType = resolved
			} else if idx.ItemCount() > 0 {
				// Avoid sending an unresolved magic affix name as "type" (GGG 400).
				baseKnown = false
			}
		}
		if baseKnown {
			spec.UseBaseType = true
		} else if cat != "" {
			spec.UseCategory = true
		}
		spec.RarityFilter = rarity
		if it.ItemLevel >= 80 {
			spec.IlvlEnabled = true
		}
		if it.Sockets >= 2 {
			spec.SocketsEnabled = true
		}
		if it.WaystoneTier > 0 {
			spec.WaystoneTierOn = true
		}
	default: // Rare and everything else
		if it.WaystoneTier > 0 {
			spec.UseCategory = cat != ""
			spec.WaystoneTierOn = true
		} else if cat != "" {
			spec.UseCategory = true
		} else {
			spec.UseBaseType = true
		}
		if it.ItemLevel >= 81 && !strings.Contains(strings.ToLower(it.ItemClass), "waystone") {
			spec.IlvlEnabled = false // available to toggle; don't over-restrict rare searches by default
		}
	}
}

func buildPseudoStatFilters(it *itemparse.ParsedItem, idx *tradedata.Index, rarity string, tolerancePct int) ([]StatFilter, bool) {
	modInputs := make([]tradedata.ModInput, 0, len(it.Mods))
	for _, m := range it.Mods {
		modInputs = append(modInputs, tradedata.ModInput{Text: m.Text, Category: m.Category})
	}
	pseudos := idx.ComputePseudos(modInputs)
	filters := make([]StatFilter, 0, len(pseudos))
	hasPseudoEleRes := false
	for i, ps := range pseudos {
		if ps.Key == "total_ele_res" {
			hasPseudoEleRes = true
		}
		minV := scaleDown(ps.Value, tolerancePct)
		if ps.Key == "tablet_uses_remaining" {
			// Tablet charges are discrete counts; keep exact rolled uses as default min.
			minV = ps.Value
		}
		sf := StatFilter{
			ID:         fmt.Sprintf("pseudo_%d_%s", i, ps.Key),
			StatID:     ps.StatID,
			IsPseudo:   true,
			Components: ps.Components,
			Text:       fmt.Sprintf("%s (%.0f)", ps.Label, ps.Value),
			Category:   "pseudo",
			TierLabel:  "Pseudo",
			Value:      ps.Value,
			HasValue:   true,
			Min:        ptrFloat(minV),
			Importance: scorePseudo(ps),
		}
		if rarity == "rare" && ps.Key == "total_ele_res" && ps.Value >= 30 {
			sf.Enabled = true
		}
		filters = append(filters, sf)
	}
	return filters, hasPseudoEleRes
}

func buildModStatFilters(it *itemparse.ParsedItem, idx *tradedata.Index, tolerancePct int, hasPseudoEleRes bool) []StatFilter {
	var filters []StatFilter
	for i := 0; i < len(it.Mods); {
		m := it.Mods[i]
		match, ok := tradedata.StatMatch{}, false
		span := 1

		// Check adjacent same-category lines (2..4 lines) against GGG multi-line stats
		// (e.g. Tablet implicits "Adds Irradiated to a Map\n10 uses remaining").
		maxSpan := min(4, len(it.Mods)-i)
		for s := maxSpan; s >= 2; s-- {
			if !canCombineModLines(it.Mods[i : i+s]) {
				continue
			}
			joined := joinModLines(it.Mods[i:i+s], "\n")
			if mm, mok := idx.MatchMod(joined, m.Category, it.ItemClass); mok {
				match = mm
				ok = true
				span = s
				break
			}
		}

		displayText := m.Text
		if span > 1 {
			displayText = joinModLines(it.Mods[i:i+span], " · ")
			for _, part := range it.Mods[i : i+span] {
				if m.TierLabel == "" && part.TierLabel != "" {
					m.TierLabel = part.TierLabel
				}
				if m.Tier == 0 && part.Tier > 0 {
					m.Tier = part.Tier
				}
				if !m.HasRollRange && part.HasRollRange {
					m.RollMin = part.RollMin
					m.RollMax = part.RollMax
					m.HasRollRange = true
					m.RollPct = part.RollPct
				}
			}
		} else {
			match, ok = idx.MatchMod(m.Text, m.Category, it.ItemClass)
		}

		sf := StatFilter{
			ID:           fmt.Sprintf("mod_%d", i),
			Text:         displayText,
			Category:     m.Category,
			TierLabel:    m.TierLabel,
			Tier:         m.Tier,
			AffixType:    m.AffixType,
			Value:        m.Value,
			HasValue:     m.HasValue,
			RollMin:      m.RollMin,
			RollMax:      m.RollMax,
			HasRollRange: m.HasRollRange,
			RollPct:      m.RollPct,
			Importance:   scoreMod(m, hasPseudoEleRes),
			RolledInto:   classifyRolledInto(m, it),
		}
		if ok {
			sf.StatID = match.StatID
			sf.OptionID = match.OptionID
			if match.HasValue {
				sf.Value = match.Value
				sf.HasValue = true
				if !match.Inverted && match.Value > 0 {
					if isDiscreteUsesMod(displayText) {
						sf.Min = ptrFloat(match.Value)
					} else {
						sf.Min = ptrFloat(scaleDown(match.Value, tolerancePct))
					}
				}
			}
		} else {
			sf.Unmatched = true
		}
		filters = append(filters, sf)
		i += span
	}
	return filters
}

func buildPropFilters(it *itemparse.ParsedItem, rarity string, tolerancePct int, normalizeQ20 bool) []PropFilter {
	var props []PropFilter
	add := func(key, label string, val float64, q20, autoEnable bool) {
		if val <= 0 {
			return
		}
		props = append(props, PropFilter{
			Key:     key,
			Label:   label,
			Value:   val,
			Q20:     q20,
			Enabled: autoEnable,
			Min:     ptrFloat(scaleDown(val, tolerancePct)),
		})
	}

	// PoE2 quality is multiplicative: Displayed = Base * (1 + Quality/100).
	// GGG's trade site projects uncorrupted, non-mirrored items with <20% quality
	// up to 20% quality for Armour, Evasion, Energy Shield, and Weapon Phys DPS.
	// PoE2 always rounds down (tiny epsilon guards exact float divisions like 330*1.2/1.1).
	canProjectQ20 := normalizeQ20 && !it.Corrupted && !it.Mirrored && it.Quality >= 0 && it.Quality < 20
	qMult := 1.0
	if canProjectQ20 {
		qMult = 1.20 / (1.0 + float64(it.Quality)/100.0)
	}
	floorQ := func(v float64) float64 {
		return math.Floor(v + 1e-9)
	}

	isRare := rarity == "rare"
	pdps := it.PDPS
	totalDPS := it.TotalDPS
	physProjected := canProjectQ20 && pdps > 0
	if physProjected {
		pdps = math.Floor(pdps*qMult*10+1e-9) / 10
		totalDPS = round1(pdps + it.EDPS + it.CDPS)
	}

	// Slot-aware & hybrid-aware auto-selection thresholds for Armour/Evasion/ES
	// so Boots/Gloves/Helmets/Shields and hybrid pieces auto-check their overall
	// defences instead of using Body-Armour-only cutoffs.
	cls := strings.ToLower(strings.TrimSpace(it.ItemClass))
	isBody := strings.Contains(cls, "body armour")
	defCount := 0
	if it.Armour > 0 {
		defCount++
	}
	if it.Evasion > 0 {
		defCount++
	}
	if it.EnergyShield > 0 {
		defCount++
	}
	arThresh, evThresh, esThresh := 180.0, 180.0, 80.0
	if isBody {
		arThresh, evThresh, esThresh = 400.0, 400.0, 180.0
	}
	if defCount >= 2 {
		arThresh *= 0.55
		evThresh *= 0.55
		esThresh *= 0.55
	}

	if totalDPS > 0 {
		add("dps", "Total DPS", totalDPS, physProjected, isRare && totalDPS >= 250)
	}
	if pdps > 0 {
		add("pdps", "Physical DPS", pdps, physProjected, false)
	}
	if it.EDPS > 0 {
		add("edps", "Elemental DPS", it.EDPS, false, false)
	}
	if it.Armour > 0 {
		ar := float64(it.Armour)
		if canProjectQ20 {
			ar = floorQ(ar * qMult)
		}
		add("ar", "Armour", ar, canProjectQ20, isRare && ar >= arThresh)
	}
	if it.Evasion > 0 {
		ev := float64(it.Evasion)
		if canProjectQ20 {
			ev = floorQ(ev * qMult)
		}
		add("ev", "Evasion", ev, canProjectQ20, isRare && ev >= evThresh)
	}
	if it.EnergyShield > 0 {
		es := float64(it.EnergyShield)
		if canProjectQ20 {
			es = floorQ(es * qMult)
		}
		add("es", "Energy Shield", es, canProjectQ20, isRare && es >= esThresh)
	}
	if it.Spirit > 0 {
		add("spirit", "Spirit", float64(it.Spirit), false, isRare && it.Spirit >= 100)
	}
	return props
}

// classifyRolledInto returns "defence" or "dps" when a local affix-slot mod is
// already mathematically incorporated into the item's overall Armour/Evasion/ES
// or weapon DPS property filters, so the UI can fold it into a read-only
// collapsible breakdown under the overall values.
func classifyRolledInto(m itemparse.ParsedMod, it *itemparse.ParsedItem) string {
	if it == nil {
		return ""
	}
	return classifyRolledIntoMod(
		m.Text,
		m.Category,
		it.ItemClass,
		it.Armour > 0 || it.Evasion > 0 || it.EnergyShield > 0,
		it.TotalDPS > 0,
	)
}

func classifyRolledIntoMod(text, category, itemClass string, hasDefence, hasDPS bool) string {
	if modCompareGroup(category) != "affix" {
		return ""
	}
	tpl, _ := tradedata.NormalizeMod(text)
	if tpl == "" {
		return ""
	}
	alt := strings.ReplaceAll(tpl, "+#", "#")
	cls := strings.ToLower(strings.TrimSpace(itemClass))

	if isArmourClassName(cls) && hasDefence {
		switch alt {
		case "# to armour",
			"#% increased armour",
			"# to evasion rating",
			"#% increased evasion rating",
			"# to maximum energy shield",
			"#% increased energy shield",
			"#% increased armour and evasion",
			"#% increased armour and energy shield",
			"#% increased evasion and energy shield",
			"#% increased armour, evasion and energy shield",
			"# to armour and evasion",
			"# to armour and energy shield",
			"# to evasion and energy shield":
			return "defence"
		}
	}

	if isWeaponClassName(cls) && hasDPS {
		switch alt {
		case "#% increased physical damage",
			"adds # to # physical damage",
			"adds # to # fire damage",
			"adds # to # cold damage",
			"adds # to # lightning damage",
			"adds # to # chaos damage",
			"#% increased attack speed":
			return "dps"
		}
	}
	return ""
}

func isArmourClassName(cls string) bool {
	for _, kw := range []string{"armour", "helmet", "glove", "boot", "shield", "buckler", "focus", "foci"} {
		if strings.Contains(cls, kw) {
			return true
		}
	}
	return false
}

func isWeaponClassName(cls string) bool {
	for _, kw := range []string{
		"sword", "axe", "mace", "dagger", "claw", "bow", "crossbow",
		"staff", "staves", "wand", "sceptre", "spear", "flail", "talisman",
	} {
		if strings.Contains(cls, kw) {
			return true
		}
	}
	return false
}

func autoSelectFilters(spec *FilterSpec, rarity string) {
	switch rarity {
	case "unique":
		// Uniques have fixed affixes/implicits that only vary in value; keep
		// roll filters unchecked so the immediate lookup shows the full range.
		return
	case "rare":
		// Overall defence/DPS PropFilters count as 1 budget group (not 1 per defence
		// on hybrid pieces), leaving room for key affixes like Movement Speed + Total Ele Res.
		hasProp := false
		for _, pf := range spec.PropFilters {
			if pf.Enabled {
				hasProp = true
				break
			}
		}
		enabledStats := 0
		for _, sf := range spec.StatFilters {
			if sf.Enabled {
				enabledStats++
			}
		}
		maxAutoStats := 3
		if hasProp {
			maxAutoStats = 2
		}
		if enabledStats >= maxAutoStats {
			return
		}
		// Pick highest-importance unmatched=false non-rune, non-folded affixes.
		type cand struct {
			idx   int
			score int
		}
		var cands []cand
		for i, sf := range spec.StatFilters {
			if sf.Enabled || sf.Unmatched || sf.IsPseudo || sf.RolledInto != "" || sf.Category == "rune" {
				continue
			}
			if sf.Importance >= 45 {
				cands = append(cands, cand{idx: i, score: sf.Importance})
			}
		}
		sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
		for _, c := range cands {
			if enabledStats >= maxAutoStats {
				break
			}
			spec.StatFilters[c.idx].Enabled = true
			enabledStats++
		}
	}
}

func canCombineModLines(mods []itemparse.ParsedMod) bool {
	if len(mods) < 2 {
		return false
	}
	baseCat := mods[0].Category
	baseAffix := mods[0].AffixType
	for _, m := range mods[1:] {
		if m.Category != baseCat {
			return false
		}
		if baseAffix != "" && m.AffixType != "" && m.AffixType != baseAffix {
			return false
		}
	}
	return true
}

func joinModLines(mods []itemparse.ParsedMod, sep string) string {
	parts := make([]string, 0, len(mods))
	for _, m := range mods {
		if t := strings.TrimSpace(m.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, sep)
}

func isDiscreteUsesMod(text string) bool {
	low := strings.ToLower(text)
	return strings.Contains(low, "uses remaining") || strings.Contains(low, "use remaining")
}

func scorePseudo(ps tradedata.PseudoStat) int {
	switch ps.Key {
	case "tablet_uses_remaining":
		return 60
	case "total_ele_res":
		if ps.Value >= 60 {
			return 85
		}
		return 65
	case "total_life":
		if ps.Value >= 100 {
			return 80
		}
		return 55
	case "total_attr":
		if ps.Value >= 60 {
			return 70
		}
		return 45
	default:
		return 50
	}
}

func scoreMod(m itemparse.ParsedMod, hasPseudoEleRes bool) int {
	score := 25
	switch m.Tier {
	case 1:
		score += 45
	case 2:
		score += 30
	case 3:
		score += 15
	}
	if m.Fractured {
		score += 15
	}

	low := strings.ToLower(m.Text)
	// If we already created a pseudo Total Ele Res filter, strongly deprioritize
	// individual elemental res lines so we don't double-select them.
	if hasPseudoEleRes && (strings.Contains(low, "fire resistance") || strings.Contains(low, "cold resistance") || strings.Contains(low, "lightning resistance") || strings.Contains(low, "all elemental resistances")) {
		score -= 55
	}
	if strings.Contains(low, "increased movement speed") {
		score += 35
	}

	highValueKeywords := []string{
		"to level of all",
		"increased movement speed",
		"to spirit",
		"increased attack speed",
		"increased cast speed",
		"critical hit chance",
		"critical damage bonus",
		"to maximum life",
		"to maximum energy shield",
		"rarity of items found",
		"chaos resistance",
		"all elemental resistances",
	}
	for _, kw := range highValueKeywords {
		if strings.Contains(low, kw) {
			score += 30
			break
		}
	}
	return score
}

// RelaxSpec reduces all enabled numeric min bounds by pct (e.g. 10 -> 0.9x).
func isRawFilterMode(spec FilterSpec) bool {
	return strings.EqualFold(strings.TrimSpace(spec.FilterMode), "raw")
}

func RelaxSpec(spec FilterSpec, pct int) FilterSpec {
	if pct <= 0 || pct >= 90 {
		return spec
	}
	rawMode := isRawFilterMode(spec)
	out := spec
	out.PropFilters = append([]PropFilter(nil), spec.PropFilters...)
	if !rawMode {
		for i := range out.PropFilters {
			if out.PropFilters[i].Enabled && out.PropFilters[i].Min != nil && *out.PropFilters[i].Min > 0 {
				v := relaxPositiveMin(*out.PropFilters[i].Min, out.PropFilters[i].Value, pct)
				out.PropFilters[i].Min = &v
			}
		}
	}
	out.StatFilters = append([]StatFilter(nil), spec.StatFilters...)
	for i := range out.StatFilters {
		sf := out.StatFilters[i]
		if !sf.Enabled || sf.Min == nil || *sf.Min <= 0 {
			continue
		}
		if rawMode && sf.IsPseudo {
			continue
		}
		if !rawMode && sf.RolledInto != "" {
			continue
		}
		v := relaxPositiveMin(*sf.Min, sf.Value, pct)
		out.StatFilters[i].Min = &v
	}
	return out
}

// DropWeakestMod disables the lowest-importance currently enabled StatFilter.
func DropWeakestMod(spec FilterSpec) (FilterSpec, bool) {
	rawMode := isRawFilterMode(spec)
	out := spec
	out.StatFilters = append([]StatFilter(nil), spec.StatFilters...)
	weakestIdx := -1
	weakestScore := math.MaxInt
	for i, sf := range out.StatFilters {
		if !sf.Enabled {
			continue
		}
		if rawMode && sf.IsPseudo {
			continue
		}
		if !rawMode && sf.RolledInto != "" {
			continue
		}
		if sf.Importance < weakestScore {
			weakestScore = sf.Importance
			weakestIdx = i
		}
	}
	if weakestIdx < 0 {
		return out, false
	}
	out.StatFilters[weakestIdx].Enabled = false
	return out, true
}

// CleanBaseSpec strips all mod/property filters to check the raw crafting base value
// (exact BaseType + ilvl + sockets + non-unique).
func CleanBaseSpec(spec FilterSpec) FilterSpec {
	out := spec
	out.UseName = false
	out.UseCategory = false
	out.UseBaseType = true
	out.RarityFilter = "nonunique"
	out.IlvlEnabled = out.Item != nil && out.Item.ItemLevel > 0
	out.SocketsEnabled = out.Item != nil && out.Item.Sockets > 0
	out.Corrupted = "false"
	out.PropFilters = append([]PropFilter(nil), spec.PropFilters...)
	for i := range out.PropFilters {
		out.PropFilters[i].Enabled = false
	}
	out.StatFilters = append([]StatFilter(nil), spec.StatFilters...)
	for i := range out.StatFilters {
		out.StatFilters[i].Enabled = false
	}
	return out
}

// BuiltQuery bundles the serialized PoE2 trade query, its cache hash, and the
// browser URL encoded via market.EncodeTradeURL.
type BuiltQuery struct {
	RawJSON  json.RawMessage
	QueryMap map[string]any
	Hash     string
	TradeURL string
}

// BuildTradeQuery compiles a FilterSpec into an official PoE2 1.0 trade query payload.
func BuildTradeQuery(spec FilterSpec) (BuiltQuery, error) {
	if spec.Item == nil {
		return BuiltQuery{}, fmt.Errorf("item is nil")
	}
	status := strings.TrimSpace(spec.Status)
	if status == "" {
		status = "securable"
	}

	q := map[string]any{
		"status": map[string]any{"option": status},
	}

	if spec.UseName && strings.TrimSpace(spec.Item.Name) != "" {
		q["name"] = strings.TrimSpace(spec.Item.Name)
	}
	if spec.UseBaseType && strings.TrimSpace(spec.Item.BaseType) != "" {
		q["type"] = strings.TrimSpace(spec.Item.BaseType)
	}

	rawMode := isRawFilterMode(spec)
	q["stats"] = buildTradeStatGroups(spec, rawMode)
	if filters := buildTradeFilters(spec, rawMode); len(filters) > 0 {
		q["filters"] = filters
	}

	raw, err := json.Marshal(q)
	if err != nil {
		return BuiltQuery{}, fmt.Errorf("marshaling trade query: %w", err)
	}
	sum := sha256.Sum256(append([]byte(spec.League+"|"), raw...))
	tradeURL := ""
	if strings.TrimSpace(spec.League) != "" {
		tradeURL, _ = market.EncodeTradeURL(spec.League, q)
	}

	return BuiltQuery{
		RawJSON:  json.RawMessage(raw),
		QueryMap: q,
		Hash:     hex.EncodeToString(sum[:12]),
		TradeURL: tradeURL,
	}, nil
}

// buildTradeStatGroups compiles enabled stat filters into GGG's "and" + weighted
// fallback pseudo groups.
func buildTradeStatGroups(spec FilterSpec, rawMode bool) []any {
	var andFilters []any
	var extraGroups []any
	for _, sf := range spec.StatFilters {
		if !sf.Enabled || (rawMode && sf.IsPseudo) || (!rawMode && sf.RolledInto != "") {
			continue
		}
		if sf.IsPseudo && sf.StatID == "" && len(sf.Components) > 0 {
			wFilters := make([]any, 0, len(sf.Components))
			for _, comp := range sf.Components {
				wFilters = append(wFilters, map[string]any{
					"id":    comp.StatID,
					"value": map[string]any{"weight": comp.Weight},
				})
			}
			val := map[string]any{}
			if sf.Min != nil {
				val["min"] = clampPositiveBound(*sf.Min, sf.Value)
			}
			if sf.Max != nil {
				val["max"] = clampPositiveBound(*sf.Max, sf.Value)
			}
			extraGroups = append(extraGroups, map[string]any{
				"type":    "weight",
				"value":   val,
				"filters": wFilters,
			})
			continue
		}
		if sf.StatID == "" {
			continue
		}
		entry := map[string]any{"id": sf.StatID}
		val := map[string]any{}
		if sf.OptionID > 0 {
			val["option"] = sf.OptionID
		} else {
			if sf.Min != nil {
				val["min"] = clampPositiveBound(*sf.Min, sf.Value)
			}
			if sf.Max != nil {
				val["max"] = clampPositiveBound(*sf.Max, sf.Value)
			}
		}
		if len(val) > 0 {
			entry["value"] = val
		}
		andFilters = append(andFilters, entry)
	}
	if andFilters == nil {
		andFilters = []any{}
	}
	statGroups := []any{
		map[string]any{"type": "and", "filters": andFilters},
	}
	return append(statGroups, extraGroups...)
}

// buildTradeFilters builds type_filters, equipment_filters, misc_filters, and map_filters.
func buildTradeFilters(spec FilterSpec, rawMode bool) map[string]any {
	filters := map[string]any{}

	typeFilters := map[string]any{}
	if spec.UseCategory && spec.Category != "" {
		typeFilters["category"] = map[string]any{"option": spec.Category}
	}
	if spec.RarityFilter != "" {
		typeFilters["rarity"] = map[string]any{"option": spec.RarityFilter}
	}
	if spec.IlvlEnabled && spec.IlvlMin > 0 {
		typeFilters["ilvl"] = map[string]any{"min": spec.IlvlMin}
	}
	if len(typeFilters) > 0 {
		filters["type_filters"] = map[string]any{"disabled": false, "filters": typeFilters}
	}

	gemItem := isGem(spec.Item)
	equipFilters := map[string]any{}
	if !rawMode {
		for _, pf := range spec.PropFilters {
			if !pf.Enabled {
				continue
			}
			v := map[string]any{}
			if pf.Min != nil {
				v["min"] = clampPositiveBound(*pf.Min, pf.Value)
			}
			if pf.Max != nil {
				v["max"] = clampPositiveBound(*pf.Max, pf.Value)
			}
			if len(v) > 0 {
				equipFilters[pf.Key] = v
			}
		}
	}
	if !gemItem && spec.SocketsEnabled && spec.SocketsMin > 0 {
		equipFilters["rune_sockets"] = map[string]any{"min": spec.SocketsMin}
	}
	if len(equipFilters) > 0 {
		filters["equipment_filters"] = map[string]any{"disabled": false, "filters": equipFilters}
	}

	miscFilters := map[string]any{}
	switch spec.Corrupted {
	case "true":
		miscFilters["corrupted"] = map[string]any{"option": "true"}
	case "false":
		miscFilters["corrupted"] = map[string]any{"option": "false"}
	}
	if spec.QualityEnabled && spec.QualityMin > 0 {
		miscFilters["quality"] = map[string]any{"min": spec.QualityMin}
	}
	if spec.GemLevelEnabled && spec.GemLevelMin > 0 {
		miscFilters["gem_level"] = map[string]any{"min": spec.GemLevelMin}
	}
	if gemItem && spec.SocketsEnabled && spec.SocketsMin > 0 {
		miscFilters["gem_sockets"] = map[string]any{"min": spec.SocketsMin}
	}
	if len(miscFilters) > 0 {
		filters["misc_filters"] = map[string]any{"disabled": false, "filters": miscFilters}
	}

	if spec.WaystoneTierOn && spec.WaystoneTierMin > 0 {
		filters["map_filters"] = map[string]any{
			"disabled": false,
			"filters": map[string]any{
				"map_tier": map[string]any{"min": spec.WaystoneTierMin},
			},
		}
	}

	return filters
}

func mapItemClassToTradeCategory(itemClass string) string {
	switch strings.ToLower(strings.TrimSpace(itemClass)) {
	case "bows":
		return "weapon.bow"
	case "crossbows":
		return "weapon.crossbow"
	case "quarterstaves":
		return "weapon.warstaff"
	case "staves":
		return "weapon.staff"
	case "wands":
		return "weapon.wand"
	case "sceptres":
		return "weapon.sceptre"
	case "daggers":
		return "weapon.dagger"
	case "claws":
		return "weapon.claw"
	case "spears":
		return "weapon.spear"
	case "flails":
		return "weapon.flail"
	case "one hand swords":
		return "weapon.onesword"
	case "two hand swords":
		return "weapon.twosword"
	case "one hand axes":
		return "weapon.oneaxe"
	case "two hand axes":
		return "weapon.twoaxe"
	case "one hand maces":
		return "weapon.onemace"
	case "two hand maces":
		return "weapon.twomace"
	case "body armours":
		return "armour.chest"
	case "helmets":
		return "armour.helmet"
	case "gloves":
		return "armour.gloves"
	case "boots":
		return "armour.boots"
	case "shields":
		return "armour.shield"
	case "bucklers":
		return "armour.buckler"
	case "foci":
		return "armour.focus"
	case "quivers":
		return "armour.quiver"
	case "rings":
		return "accessory.ring"
	case "amulets":
		return "accessory.amulet"
	case "belts":
		return "accessory.belt"
	case "jewels":
		return "jewel"
	case "waystones":
		return "map.waystone"
	case "tablet", "tablets", "precursor tablets":
		return "map.tablet"
	case "life flasks", "mana flasks":
		return "flask"
	case "charms":
		return "charm"
	case "skill gems":
		return "gem.active"
	case "support gems":
		return "gem.support"
	case "spirit gems":
		return "gem.spirit"
	default:
		return ""
	}
}

func isGem(it *itemparse.ParsedItem) bool {
	if it == nil {
		return false
	}
	if strings.EqualFold(it.Rarity, "Gem") {
		return true
	}
	return strings.Contains(strings.ToLower(it.ItemClass), "gem")
}

func isWholeNumber(v float64) bool {
	return math.Abs(v-math.Round(v)) < 1e-6
}

func minPositiveFor(base float64) float64 {
	if base > 0 && !isWholeNumber(base) {
		return 0.1
	}
	return 1
}

func clampPositiveBound(v, base float64) float64 {
	if base > 0 && v <= 0 {
		return minPositiveFor(base)
	}
	return v
}

func relaxPositiveMin(orig, base float64, pct int) float64 {
	factor := float64(100-pct) / 100.0
	isWhole := isWholeNumber(orig) && (base <= 0 || isWholeNumber(base))
	scaled := orig * factor
	if isWhole {
		res := math.Floor(scaled)
		if res < 1 {
			return 1
		}
		return res
	}
	res := roundClean(scaled)
	if res < 0.1 {
		return 0.1
	}
	return res
}

func scaleDown(v float64, pct int) float64 {
	if v <= 0 {
		return v
	}
	scaled := v * float64(100-pct) / 100.0
	if isWholeNumber(v) {
		res := math.Floor(scaled)
		if res < 1 {
			return 1
		}
		return res
	}
	res := roundClean(scaled)
	if res < 0.1 {
		return 0.1
	}
	return res
}

func roundClean(v float64) float64 {
	if math.Abs(v) >= 10 {
		return math.Floor(v)
	}
	return math.Floor(v*10) / 10
}

func ptrFloat(v float64) *float64 {
	return &v
}
